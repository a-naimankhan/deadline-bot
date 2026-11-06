package scheduler

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"deadline-bot/internal/domain"
)

type fakeCheckinStore struct {
	mu        sync.Mutex
	claimRes  bool
	claimErr  error
	markErr   error
	claimed   []domain.CheckinSlot
	marked    []domain.CheckinSlot
	markCtxOK []bool // был ли ctx MarkCheckinSent жив в момент вызова
}

func (f *fakeCheckinStore) ClaimCheckin(_ context.Context, slot domain.CheckinSlot, _ time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.claimed = append(f.claimed, slot)
	return f.claimRes, f.claimErr
}

func (f *fakeCheckinStore) MarkCheckinSent(ctx context.Context, slot domain.CheckinSlot, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.marked = append(f.marked, slot)
	f.markCtxOK = append(f.markCtxOK, ctx.Err() == nil)
	return f.markErr
}

func (f *fakeCheckinStore) counts() (claims, marks int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.claimed), len(f.marked)
}

type fakeCheckinService struct {
	mu    sync.Mutex
	ok    bool
	err   error
	calls []domain.CheckinSlot
}

func (f *fakeCheckinService) BuildCheckin(_ context.Context, slot domain.CheckinSlot) (domain.NetCheckin, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, slot)
	if f.err != nil {
		return domain.NetCheckin{}, false, f.err
	}
	return domain.NetCheckin{Slot: slot, Progress: domain.NetProgress{NextModule: 13}}, f.ok, nil
}

func (f *fakeCheckinService) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

type fakeCheckinNotifier struct {
	mu       sync.Mutex
	err      error
	attempts int
	sent     []domain.NetCheckin
	onSend   func() // вызывается при каждой отправке (например, чтобы отменить ctx)
}

func (f *fakeCheckinNotifier) SendCheckin(_ context.Context, c domain.NetCheckin) error {
	if f.onSend != nil {
		f.onSend()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.attempts++
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, c)
	return nil
}

func (f *fakeCheckinNotifier) sentCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sent)
}

func checkinLoc(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	return loc
}

// newTestCheckins строит Checkins с фиксированными часами now, сводки 12:00 и 21:00 по Алматы.
func newTestCheckins(t *testing.T, st CheckinStore, svc CheckinService, n CheckinNotifier, now time.Time) *Checkins {
	t.Helper()
	return NewCheckins(st, svc, n, checkinLoc(t), 12, 21, 10*time.Millisecond, func() time.Time { return now })
}

// eveningSlot — вечерняя сводка на 06.11.2026 (полночь UTC, как в DATE).
var eveningSlot = domain.CheckinSlot{Date: time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC), Kind: domain.CheckinEvening}

func sameSlot(a, b domain.CheckinSlot) bool {
	return a.Date.Equal(b.Date) && a.Kind == b.Kind
}

func TestDueSlots(t *testing.T) {
	loc := checkinLoc(t)
	wantDate := time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)
	local := func(day, hour, min int) time.Time {
		return time.Date(2026, 11, day, hour, min, 0, 0, loc)
	}

	tests := []struct {
		name string
		now  time.Time
		want []domain.CheckinKind
	}{
		{"06.11 00:00 none", local(6, 0, 0), nil},
		{"06.11 11:59 none", local(6, 11, 59), nil},
		{"06.11 12:00 noon", local(6, 12, 0), []domain.CheckinKind{domain.CheckinNoon}},
		{"06.11 14:59 noon", local(6, 14, 59), []domain.CheckinKind{domain.CheckinNoon}},
		{"06.11 15:00 none", local(6, 15, 0), nil},
		{"06.11 20:59 none", local(6, 20, 59), nil},
		{"06.11 21:00 evening", local(6, 21, 0), []domain.CheckinKind{domain.CheckinEvening}},
		{"06.11 23:59 evening", local(6, 23, 59), []domain.CheckinKind{domain.CheckinEvening}},
		{"07.11 00:00 none (new day)", local(7, 0, 0), nil},
		{"06.11 16:30 UTC = 21:30 local evening", time.Date(2026, 11, 6, 16, 30, 0, 0, time.UTC),
			[]domain.CheckinKind{domain.CheckinEvening}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []domain.CheckinKind
			for _, s := range dueSlots(tt.now, loc, 12, 21) {
				got = append(got, s.Kind)
				if !s.Date.Equal(wantDate) {
					t.Errorf("slot date = %s, want %s", s.Date, wantDate)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("slots = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRunOnce(t *testing.T) {
	loc := checkinLoc(t)
	at := func(hour, min int) time.Time { return time.Date(2026, 11, 6, hour, min, 0, 0, loc) }

	tests := []struct {
		name  string
		now   time.Time
		setup func(st *fakeCheckinStore, svc *fakeCheckinService, n *fakeCheckinNotifier)
		check func(t *testing.T, st *fakeCheckinStore, svc *fakeCheckinService, n *fakeCheckinNotifier)
	}{
		{
			name: "happy path",
			now:  at(21, 30),
			check: func(t *testing.T, st *fakeCheckinStore, _ *fakeCheckinService, n *fakeCheckinNotifier) {
				if n.attempts != 1 || n.sentCount() != 1 {
					t.Fatalf("send attempts = %d, sent = %d; want 1, 1", n.attempts, n.sentCount())
				}
				if got := n.sent[0]; !sameSlot(got.Slot, eveningSlot) || got.Progress.NextModule != 13 {
					t.Errorf("sent = %+v, want the built checkin for %+v", got, eveningSlot)
				}
				if claims, marks := st.counts(); claims != 1 || marks != 1 {
					t.Fatalf("claims = %d, marks = %d; want 1, 1", claims, marks)
				}
				if !sameSlot(st.marked[0], eveningSlot) {
					t.Errorf("marked slot = %+v, want %+v", st.marked[0], eveningSlot)
				}
			},
		},
		{
			name: "nothing to say: no claim, no send",
			now:  at(21, 30),
			setup: func(_ *fakeCheckinStore, svc *fakeCheckinService, _ *fakeCheckinNotifier) {
				svc.ok = false
			},
			check: func(t *testing.T, st *fakeCheckinStore, svc *fakeCheckinService, n *fakeCheckinNotifier) {
				if svc.callCount() != 1 {
					t.Errorf("BuildCheckin calls = %d, want 1", svc.callCount())
				}
				if claims, marks := st.counts(); claims != 0 || marks != 0 {
					t.Errorf("claims = %d, marks = %d; want 0, 0", claims, marks)
				}
				if n.attempts != 0 {
					t.Errorf("send attempts = %d, want 0", n.attempts)
				}
			},
		},
		{
			name: "build error: no claim, no send",
			now:  at(21, 30),
			setup: func(_ *fakeCheckinStore, svc *fakeCheckinService, _ *fakeCheckinNotifier) {
				svc.err = errors.New("db down")
			},
			check: func(t *testing.T, st *fakeCheckinStore, _ *fakeCheckinService, n *fakeCheckinNotifier) {
				if claims, marks := st.counts(); claims != 0 || marks != 0 {
					t.Errorf("claims = %d, marks = %d; want 0, 0", claims, marks)
				}
				if n.attempts != 0 {
					t.Errorf("send attempts = %d, want 0", n.attempts)
				}
			},
		},
		{
			name: "already claimed or sent: no send, no mark",
			now:  at(21, 30),
			setup: func(st *fakeCheckinStore, _ *fakeCheckinService, _ *fakeCheckinNotifier) {
				st.claimRes = false
			},
			check: func(t *testing.T, st *fakeCheckinStore, _ *fakeCheckinService, n *fakeCheckinNotifier) {
				if claims, _ := st.counts(); claims != 1 {
					t.Errorf("claims = %d, want 1", claims)
				}
				if n.attempts != 0 {
					t.Errorf("send attempts = %d, want 0", n.attempts)
				}
				if _, marks := st.counts(); marks != 0 {
					t.Errorf("marks = %d, want 0", marks)
				}
			},
		},
		{
			name: "claim error: no send",
			now:  at(21, 30),
			setup: func(st *fakeCheckinStore, _ *fakeCheckinService, _ *fakeCheckinNotifier) {
				st.claimErr = errors.New("db hiccup")
			},
			check: func(t *testing.T, st *fakeCheckinStore, _ *fakeCheckinService, n *fakeCheckinNotifier) {
				if n.attempts != 0 {
					t.Errorf("send attempts = %d, want 0", n.attempts)
				}
				if _, marks := st.counts(); marks != 0 {
					t.Errorf("marks = %d, want 0", marks)
				}
			},
		},
		{
			name: "send error: MarkCheckinSent not called",
			now:  at(21, 30),
			setup: func(_ *fakeCheckinStore, _ *fakeCheckinService, n *fakeCheckinNotifier) {
				n.err = errors.New("telegram is down")
			},
			check: func(t *testing.T, st *fakeCheckinStore, _ *fakeCheckinService, n *fakeCheckinNotifier) {
				if n.attempts != 1 {
					t.Errorf("send attempts = %d, want 1", n.attempts)
				}
				if _, marks := st.counts(); marks != 0 {
					t.Errorf("marks = %d, want 0 (failed send must not be marked)", marks)
				}
			},
		},
		{
			name: "mark error: no panic, message was sent once",
			now:  at(21, 30),
			setup: func(st *fakeCheckinStore, _ *fakeCheckinService, _ *fakeCheckinNotifier) {
				st.markErr = errors.New("db hiccup")
			},
			check: func(t *testing.T, st *fakeCheckinStore, _ *fakeCheckinService, n *fakeCheckinNotifier) {
				if n.sentCount() != 1 {
					t.Errorf("sent = %d, want 1", n.sentCount())
				}
				if _, marks := st.counts(); marks != 1 {
					t.Errorf("mark attempts = %d, want 1", marks)
				}
			},
		},
		{
			name: "outside window: BuildCheckin not called",
			now:  at(20, 0),
			check: func(t *testing.T, st *fakeCheckinStore, svc *fakeCheckinService, n *fakeCheckinNotifier) {
				if svc.callCount() != 0 {
					t.Errorf("BuildCheckin calls = %d, want 0", svc.callCount())
				}
				if claims, _ := st.counts(); claims != 0 {
					t.Errorf("claims = %d, want 0", claims)
				}
			},
		},
		{
			name: "noon after 12:00 asks the service for a noon slot",
			now:  at(12, 30),
			check: func(t *testing.T, _ *fakeCheckinStore, svc *fakeCheckinService, _ *fakeCheckinNotifier) {
				if svc.callCount() != 1 {
					t.Fatalf("BuildCheckin calls = %d, want 1", svc.callCount())
				}
				if got := svc.calls[0].Kind; got != domain.CheckinNoon {
					t.Errorf("BuildCheckin kind = %q, want %q", got, domain.CheckinNoon)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := &fakeCheckinStore{claimRes: true}
			svc := &fakeCheckinService{ok: true}
			n := &fakeCheckinNotifier{}
			if tt.setup != nil {
				tt.setup(st, svc, n)
			}
			c := newTestCheckins(t, st, svc, n, tt.now)
			c.runOnce(context.Background())
			tt.check(t, st, svc, n)
		})
	}
}

// Shutdown приходит во время отправки сводки: пометка должна пройти с живым ctx.
func TestRunOnceMarkSurvivesShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	st := &fakeCheckinStore{claimRes: true}
	svc := &fakeCheckinService{ok: true}
	n := &fakeCheckinNotifier{onSend: cancel}
	c := newTestCheckins(t, st, svc, n, time.Date(2026, 11, 6, 21, 30, 0, 0, checkinLoc(t)))

	c.runOnce(ctx)

	if ctx.Err() == nil {
		t.Fatal("test precondition: ctx should be cancelled by the send")
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.marked) != 1 {
		t.Fatalf("marks = %d, want 1", len(st.marked))
	}
	if !st.markCtxOK[0] {
		t.Error("MarkCheckinSent got a cancelled ctx; it must outlive shutdown")
	}
}

func TestCheckinsRunStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	svc := &fakeCheckinService{ok: false} // ничего не отправляем, только крутим цикл
	st := &fakeCheckinStore{}
	n := &fakeCheckinNotifier{}
	c := newTestCheckins(t, st, svc, n, time.Date(2026, 11, 6, 21, 30, 0, 0, checkinLoc(t)))

	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()

	// Первый проход сразу, второй — по тику.
	deadline := time.After(2 * time.Second)
	for svc.callCount() < 2 {
		select {
		case <-deadline:
			cancel()
			t.Fatal("BuildCheckin was not called on two passes in time")
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run returned %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop after cancel")
	}
}
