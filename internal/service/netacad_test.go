package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"deadline-bot/internal/domain"
)

// netFakeRepo — фейк NetRepo: цель, модули и лабы в памяти, плюс запись вызовов.
// Ошибки задаются по методам; nil goal — цели нет (GetNetGoal → ErrNotFound).
type netFakeRepo struct {
	goal *domain.NetGoal
	mods []domain.Module
	labs []domain.Lab

	getErr, upsertErr, modsErr, setErr, addErr, labsErr, markErr, resetErr error

	upserted   []domain.NetGoal
	upsertAt   []time.Time
	setCalls   []netSetCall
	addedNames []string
	markCalls  int
	resets     int
}

type netSetCall struct {
	from, to int
	st       domain.ModuleStatus
	at       time.Time
}

func (f *netFakeRepo) GetNetGoal(context.Context) (domain.NetGoal, error) {
	if f.getErr != nil {
		return domain.NetGoal{}, f.getErr
	}
	if f.goal == nil {
		return domain.NetGoal{}, domain.ErrNotFound
	}
	return *f.goal, nil
}

func (f *netFakeRepo) UpsertNetGoal(_ context.Context, g domain.NetGoal, at time.Time) (domain.NetGoal, error) {
	if f.upsertErr != nil {
		return domain.NetGoal{}, f.upsertErr
	}
	f.upserted = append(f.upserted, g)
	f.upsertAt = append(f.upsertAt, at)
	f.goal = &g
	return g, nil
}

func (f *netFakeRepo) ListModules(context.Context) ([]domain.Module, error) {
	return f.mods, f.modsErr
}

// SetModules применяет статус к модулям from..to так же, как репозиторий: done_at ставится
// при первом засчитывающем статусе и сбрасывается для «прошёлся».
func (f *netFakeRepo) SetModules(_ context.Context, from, to int, st domain.ModuleStatus, at time.Time) error {
	if f.setErr != nil {
		return f.setErr
	}
	f.setCalls = append(f.setCalls, netSetCall{from: from, to: to, st: st, at: at})
	for n := from; n <= to; n++ {
		idx := -1
		for i := range f.mods {
			if f.mods[i].Num == n {
				idx = i
			}
		}
		if idx < 0 {
			f.mods = append(f.mods, domain.Module{Num: n})
			idx = len(f.mods) - 1
		}
		m := &f.mods[idx]
		m.Status = st
		m.UpdatedAt = at
		switch {
		case !st.Counts():
			m.DoneAt = nil
		case m.DoneAt == nil:
			a := at
			m.DoneAt = &a
		}
	}
	return nil
}

func (f *netFakeRepo) AddLab(_ context.Context, name string, at time.Time) (domain.Lab, error) {
	if f.addErr != nil {
		return domain.Lab{}, f.addErr
	}
	f.addedNames = append(f.addedNames, name)
	lab := domain.Lab{ID: int64(len(f.labs) + 1), Name: name, CreatedAt: at}
	f.labs = append(f.labs, lab)
	return lab, nil
}

func (f *netFakeRepo) ListLabs(context.Context) ([]domain.Lab, error) {
	return f.labs, f.labsErr
}

// MarkLabDone — как в репозитории: нет лабы или она уже сделана → ErrNotFound.
func (f *netFakeRepo) MarkLabDone(_ context.Context, id int64, at time.Time) error {
	f.markCalls++
	if f.markErr != nil {
		return f.markErr
	}
	for i := range f.labs {
		if f.labs[i].ID == id && f.labs[i].DoneAt == nil {
			a := at
			f.labs[i].DoneAt = &a
			return nil
		}
	}
	return domain.ErrNotFound
}

func (f *netFakeRepo) ResetNet(context.Context) error {
	f.resets++
	return f.resetErr
}

// netTestNow — 06.11.2026 10:00 по Алматы.
func netTestNow(t *testing.T) time.Time {
	t.Helper()
	return time.Date(2026, time.November, 6, 10, 0, 0, 0, almaty(t))
}

func newNetTest(t *testing.T, repo *netFakeRepo, now time.Time) *Net {
	t.Helper()
	return NewNet(repo, almaty(t), func() time.Time { return now })
}

// netUTC — календарная дата 2026 года в виде полночи UTC (как в NetGoal).
func netUTC(month time.Month, d int) time.Time {
	return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC)
}

// netClosed — модули from..to закрыты в момент doneAt.
func netClosed(from, to int, doneAt time.Time) []domain.Module {
	var out []domain.Module
	for n := from; n <= to; n++ {
		d := doneAt
		out = append(out, domain.Module{Num: n, Status: domain.ModuleClosed, DoneAt: &d})
	}
	return out
}

// netDefaultGoal — 28 модулей, 06.11 → 15.12.
func netDefaultGoal() *domain.NetGoal {
	return &domain.NetGoal{TotalModules: 28, StartDate: netUTC(time.November, 6), EndDate: netUTC(time.December, 15)}
}

func TestNetSetGoal(t *testing.T) {
	now := netTestNow(t)

	t.Run("create: start is today, time of day in end is ignored", func(t *testing.T) {
		repo := &netFakeRepo{}
		s := newNetTest(t, repo, now)
		// 23:00 по Алматы — календарная дата 15.12 и только она.
		end := time.Date(2026, time.December, 15, 23, 0, 0, 0, almaty(t))
		p, created, err := s.SetGoal(context.Background(), 28, end)
		if err != nil {
			t.Fatalf("SetGoal: %v", err)
		}
		if !created {
			t.Error("created = false, want true")
		}
		if len(repo.upserted) != 1 {
			t.Fatalf("upserts = %d, want 1", len(repo.upserted))
		}
		g := repo.upserted[0]
		if g.TotalModules != 28 || !g.StartDate.Equal(netUTC(time.November, 6)) || !g.EndDate.Equal(netUTC(time.December, 15)) {
			t.Errorf("upserted goal = %+v, want total 28, 06.11 → 15.12", g)
		}
		if !repo.upsertAt[0].Equal(now.UTC()) {
			t.Errorf("upsert at = %s, want %s", repo.upsertAt[0], now.UTC())
		}
		if p.Total != 28 {
			t.Errorf("progress Total = %d, want 28", p.Total)
		}
	})

	t.Run("update: keeps start date, replaces total and end", func(t *testing.T) {
		repo := &netFakeRepo{goal: &domain.NetGoal{
			TotalModules: 20, StartDate: netUTC(time.November, 1), EndDate: netUTC(time.November, 30),
		}}
		s := newNetTest(t, repo, now)
		_, created, err := s.SetGoal(context.Background(), 28, time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC))
		if err != nil {
			t.Fatalf("SetGoal: %v", err)
		}
		if created {
			t.Error("created = true, want false")
		}
		if len(repo.upserted) != 1 {
			t.Fatalf("upserts = %d, want 1", len(repo.upserted))
		}
		g := repo.upserted[0]
		if !g.StartDate.Equal(netUTC(time.November, 1)) {
			t.Errorf("StartDate = %s, want 01.11 (kept)", g.StartDate)
		}
		if g.TotalModules != 28 || !g.EndDate.Equal(netUTC(time.December, 15)) {
			t.Errorf("upserted goal = %+v, want total 28, end 15.12", g)
		}
	})

	t.Run("end exactly MaxGoalAheadDays ahead and MaxModules are accepted", func(t *testing.T) {
		repo := &netFakeRepo{}
		s := newNetTest(t, repo, now)
		end := netUTC(time.November, 6).AddDate(0, 0, MaxGoalAheadDays)
		if _, _, err := s.SetGoal(context.Background(), domain.MaxModules, end); err != nil {
			t.Fatalf("SetGoal: %v", err)
		}
		if len(repo.upserted) != 1 {
			t.Errorf("upserts = %d, want 1", len(repo.upserted))
		}
	})

	invalid := []struct {
		name  string
		total int
		end   time.Time
	}{
		{name: "total zero", total: 0, end: netUTC(time.December, 15)},
		{name: "total above MaxModules", total: domain.MaxModules + 1, end: netUTC(time.December, 15)},
		{name: "end is today", total: 28, end: netUTC(time.November, 6)},
		{name: "end is yesterday", total: 28, end: netUTC(time.November, 5)},
		{name: "end more than MaxGoalAheadDays ahead", total: 28, end: netUTC(time.November, 6).AddDate(0, 0, MaxGoalAheadDays+1)},
	}
	for _, tt := range invalid {
		t.Run("invalid: "+tt.name, func(t *testing.T) {
			repo := &netFakeRepo{}
			s := newNetTest(t, repo, now)
			_, _, err := s.SetGoal(context.Background(), tt.total, tt.end)
			if !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("err = %v, want ErrInvalidInput", err)
			}
			if len(repo.upserted) != 0 {
				t.Errorf("upserts = %d, want 0", len(repo.upserted))
			}
		})
	}

	t.Run("repo get error is returned and goal is not written", func(t *testing.T) {
		errDB := errors.New("db down")
		repo := &netFakeRepo{getErr: errDB}
		s := newNetTest(t, repo, now)
		_, _, err := s.SetGoal(context.Background(), 28, netUTC(time.December, 15))
		if !errors.Is(err, errDB) {
			t.Fatalf("err = %v, want wrapped db error", err)
		}
		if len(repo.upserted) != 0 {
			t.Errorf("upserts = %d, want 0", len(repo.upserted))
		}
	})
}

func TestNetSetModules(t *testing.T) {
	ctx := context.Background()
	now := netTestNow(t)

	t.Run("no goal", func(t *testing.T) {
		repo := &netFakeRepo{}
		s := newNetTest(t, repo, now)
		_, err := s.SetModules(ctx, 1, 5, domain.ModuleClosed)
		if !errors.Is(err, domain.ErrNoGoal) {
			t.Fatalf("err = %v, want ErrNoGoal", err)
		}
		if len(repo.setCalls) != 0 {
			t.Errorf("SetModules calls = %d, want 0", len(repo.setCalls))
		}
	})

	t.Run("out of range: ModuleRangeError with goal total, invalid input", func(t *testing.T) {
		repo := &netFakeRepo{goal: netDefaultGoal()}
		s := newNetTest(t, repo, now)
		_, err := s.SetModules(ctx, 27, 29, domain.ModuleClosed)
		var rng domain.ModuleRangeError
		if !errors.As(err, &rng) || rng.Total != 28 {
			t.Fatalf("err = %v, want ModuleRangeError{Total: 28}", err)
		}
		if !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("err = %v, want Is ErrInvalidInput", err)
		}
		if len(repo.setCalls) != 0 {
			t.Errorf("SetModules calls = %d, want 0", len(repo.setCalls))
		}
	})

	invalid := []struct {
		name     string
		from, to int
		st       domain.ModuleStatus
	}{
		{name: "from zero", from: 0, to: 1, st: domain.ModuleClosed},
		{name: "to before from", from: 5, to: 4, st: domain.ModuleClosed},
		{name: "unknown status", from: 1, to: 1, st: "bogus"},
	}
	for _, tt := range invalid {
		t.Run("invalid: "+tt.name, func(t *testing.T) {
			repo := &netFakeRepo{goal: netDefaultGoal()}
			s := newNetTest(t, repo, now)
			_, err := s.SetModules(ctx, tt.from, tt.to, tt.st)
			if !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("err = %v, want ErrInvalidInput", err)
			}
			if len(repo.setCalls) != 0 {
				t.Errorf("SetModules calls = %d, want 0", len(repo.setCalls))
			}
		})
	}

	t.Run("ok: passes range and clock to repo, returns progress", func(t *testing.T) {
		repo := &netFakeRepo{goal: netDefaultGoal()}
		s := newNetTest(t, repo, now)
		p, err := s.SetModules(ctx, 1, 5, domain.ModuleClosed)
		if err != nil {
			t.Fatalf("SetModules: %v", err)
		}
		if len(repo.setCalls) != 1 {
			t.Fatalf("SetModules calls = %d, want 1", len(repo.setCalls))
		}
		c := repo.setCalls[0]
		if c.from != 1 || c.to != 5 || c.st != domain.ModuleClosed || !c.at.Equal(now.UTC()) {
			t.Errorf("SetModules call = %+v, want 1..5 closed at %s", c, now.UTC())
		}
		if p.Done != 5 || p.Total != 28 {
			t.Errorf("progress Done=%d Total=%d, want 5 and 28", p.Done, p.Total)
		}
	})
}

func TestNetAddLab(t *testing.T) {
	ctx := context.Background()
	now := netTestNow(t)

	ok := []struct {
		name     string
		in       string
		wantName string
	}{
		{name: "whitespace is normalized", in: "  Lab   4.2 ", wantName: "Lab 4.2"},
		{name: "exactly MaxLabName runes", in: strings.Repeat("я", domain.MaxLabName), wantName: strings.Repeat("я", domain.MaxLabName)},
	}
	for _, tt := range ok {
		t.Run(tt.name, func(t *testing.T) {
			repo := &netFakeRepo{goal: netDefaultGoal()}
			s := newNetTest(t, repo, now)
			lab, p, err := s.AddLab(ctx, tt.in)
			if err != nil {
				t.Fatalf("AddLab: %v", err)
			}
			if len(repo.addedNames) != 1 || repo.addedNames[0] != tt.wantName {
				t.Errorf("stored name = %q, want %q", repo.addedNames, tt.wantName)
			}
			if lab.Name != tt.wantName || lab.ID != 1 {
				t.Errorf("returned lab = %+v, want ID 1 and name %q", lab, tt.wantName)
			}
			if p.LabsTotal != 1 || p.LabsOpen != 1 {
				t.Errorf("progress LabsTotal=%d LabsOpen=%d, want 1 and 1", p.LabsTotal, p.LabsOpen)
			}
		})
	}

	invalid := []struct {
		name string
		in   string
	}{
		{name: "empty", in: ""},
		{name: "only spaces", in: "   "},
		{name: "MaxLabName+1 runes", in: strings.Repeat("я", domain.MaxLabName+1)},
	}
	for _, tt := range invalid {
		t.Run("invalid: "+tt.name, func(t *testing.T) {
			repo := &netFakeRepo{goal: netDefaultGoal()}
			s := newNetTest(t, repo, now)
			_, _, err := s.AddLab(ctx, tt.in)
			if !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("err = %v, want ErrInvalidInput", err)
			}
			if len(repo.addedNames) != 0 {
				t.Errorf("AddLab calls = %d, want 0", len(repo.addedNames))
			}
		})
	}

	t.Run("no goal", func(t *testing.T) {
		repo := &netFakeRepo{}
		s := newNetTest(t, repo, now)
		_, _, err := s.AddLab(ctx, "Lab 1")
		if !errors.Is(err, domain.ErrNoGoal) {
			t.Fatalf("err = %v, want ErrNoGoal", err)
		}
		if len(repo.addedNames) != 0 {
			t.Errorf("AddLab calls = %d, want 0", len(repo.addedNames))
		}
	})
}

func TestNetLabDone(t *testing.T) {
	ctx := context.Background()
	now := netTestNow(t)

	t.Run("id must be positive", func(t *testing.T) {
		repo := &netFakeRepo{goal: netDefaultGoal()}
		s := newNetTest(t, repo, now)
		_, err := s.LabDone(ctx, 0)
		if !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("err = %v, want ErrInvalidInput", err)
		}
		if repo.markCalls != 0 {
			t.Errorf("MarkLabDone calls = %d, want 0", repo.markCalls)
		}
	})

	t.Run("unknown lab is ErrNotFound", func(t *testing.T) {
		repo := &netFakeRepo{goal: netDefaultGoal()}
		s := newNetTest(t, repo, now)
		_, err := s.LabDone(ctx, 99)
		if !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	})

	t.Run("already done lab is ErrNotFound on second call", func(t *testing.T) {
		repo := &netFakeRepo{goal: netDefaultGoal(), labs: []domain.Lab{{ID: 1, Name: "Lab 1"}}}
		s := newNetTest(t, repo, now)
		if _, err := s.LabDone(ctx, 1); err != nil {
			t.Fatalf("first LabDone: %v", err)
		}
		_, err := s.LabDone(ctx, 1)
		if !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("second LabDone err = %v, want ErrNotFound", err)
		}
	})

	t.Run("ok: returns progress with lab done today", func(t *testing.T) {
		repo := &netFakeRepo{goal: netDefaultGoal(), labs: []domain.Lab{{ID: 1, Name: "Lab 1"}}}
		s := newNetTest(t, repo, now)
		p, err := s.LabDone(ctx, 1)
		if err != nil {
			t.Fatalf("LabDone: %v", err)
		}
		if p.LabsDoneToday != 1 || p.LabsOpen != 0 {
			t.Errorf("progress LabsDoneToday=%d LabsOpen=%d, want 1 and 0", p.LabsDoneToday, p.LabsOpen)
		}
	})
}

func TestNetProgress(t *testing.T) {
	ctx := context.Background()
	now := netTestNow(t)
	boom := errors.New("boom")

	t.Run("no goal", func(t *testing.T) {
		s := newNetTest(t, &netFakeRepo{}, now)
		_, err := s.Progress(ctx)
		if !errors.Is(err, domain.ErrNoGoal) {
			t.Fatalf("err = %v, want ErrNoGoal", err)
		}
	})

	t.Run("list modules error is wrapped and is not ErrNoGoal", func(t *testing.T) {
		s := newNetTest(t, &netFakeRepo{goal: netDefaultGoal(), modsErr: boom}, now)
		_, err := s.Progress(ctx)
		if !errors.Is(err, boom) || errors.Is(err, domain.ErrNoGoal) {
			t.Fatalf("err = %v, want boom and not ErrNoGoal", err)
		}
	})

	t.Run("list labs error is wrapped and is not ErrNoGoal", func(t *testing.T) {
		s := newNetTest(t, &netFakeRepo{goal: netDefaultGoal(), labsErr: boom}, now)
		_, err := s.Progress(ctx)
		if !errors.Is(err, boom) || errors.Is(err, domain.ErrNoGoal) {
			t.Fatalf("err = %v, want boom and not ErrNoGoal", err)
		}
	})

	t.Run("ok", func(t *testing.T) {
		repo := &netFakeRepo{goal: netDefaultGoal(), mods: netClosed(1, 5, now)}
		s := newNetTest(t, repo, now)
		p, err := s.Progress(ctx)
		if err != nil {
			t.Fatalf("Progress: %v", err)
		}
		if p.Done != 5 || p.Total != 28 {
			t.Errorf("progress Done=%d Total=%d, want 5 and 28", p.Done, p.Total)
		}
	})
}

func TestNetReset(t *testing.T) {
	ctx := context.Background()
	now := netTestNow(t)

	t.Run("ok: calls repo once", func(t *testing.T) {
		repo := &netFakeRepo{}
		s := newNetTest(t, repo, now)
		if err := s.Reset(ctx); err != nil {
			t.Fatalf("Reset: %v", err)
		}
		if repo.resets != 1 {
			t.Errorf("ResetNet calls = %d, want 1", repo.resets)
		}
	})

	t.Run("repo error is propagated", func(t *testing.T) {
		boom := errors.New("boom")
		repo := &netFakeRepo{resetErr: boom}
		s := newNetTest(t, repo, now)
		if err := s.Reset(ctx); !errors.Is(err, boom) {
			t.Fatalf("err = %v, want boom", err)
		}
	})
}

func TestNetBuildCheckin(t *testing.T) {
	loc := almaty(t)
	ctx := context.Background()
	boom := errors.New("boom")
	doneAt := time.Date(2026, time.November, 6, 10, 0, 0, 0, loc)
	at := func(month time.Month, d, h int) time.Time { return time.Date(2026, month, d, h, 0, 0, 0, loc) }

	tests := []struct {
		name     string
		goal     *domain.NetGoal
		mods     []domain.Module
		labs     []domain.Lab
		labsErr  error
		getErr   error
		now      time.Time
		slot     domain.CheckinSlot
		wantOK   bool
		wantFail bool
	}{
		{
			name: "no goal: nothing to say",
			goal: nil,
			now:  at(time.November, 9, 21),
			slot: domain.CheckinSlot{Date: netUTC(time.November, 9), Kind: domain.CheckinEvening},
		},
		{
			name:   "evening with something to say",
			goal:   netDefaultGoal(),
			mods:   netClosed(1, 5, doneAt),
			now:    at(time.November, 9, 21),
			slot:   domain.CheckinSlot{Date: netUTC(time.November, 9), Kind: domain.CheckinEvening},
			wantOK: true,
		},
		{
			name: "noon, not overdue: skipped",
			goal: netDefaultGoal(),
			mods: netClosed(1, 5, doneAt),
			now:  at(time.November, 9, 12),
			slot: domain.CheckinSlot{Date: netUTC(time.November, 9), Kind: domain.CheckinNoon},
		},
		{
			name:   "noon, overdue: sent",
			goal:   netDefaultGoal(),
			mods:   netClosed(1, 5, doneAt),
			now:    at(time.December, 16, 12),
			slot:   domain.CheckinSlot{Date: netUTC(time.December, 16), Kind: domain.CheckinNoon},
			wantOK: true,
		},
		{
			name:   "evening, overdue: sent",
			goal:   netDefaultGoal(),
			mods:   netClosed(1, 5, doneAt),
			now:    at(time.December, 16, 21),
			slot:   domain.CheckinSlot{Date: netUTC(time.December, 16), Kind: domain.CheckinEvening},
			wantOK: true,
		},
		{
			name: "all modules done: evening skipped",
			goal: netDefaultGoal(),
			mods: netClosed(1, 28, doneAt),
			now:  at(time.November, 9, 21),
			slot: domain.CheckinSlot{Date: netUTC(time.November, 9), Kind: domain.CheckinEvening},
		},
		{
			name: "all modules done, overdue: noon skipped",
			goal: netDefaultGoal(),
			mods: netClosed(1, 28, doneAt),
			now:  at(time.December, 16, 12),
			slot: domain.CheckinSlot{Date: netUTC(time.December, 16), Kind: domain.CheckinNoon},
		},
		{
			name:   "all modules done but a lab is open: still sent",
			goal:   netDefaultGoal(),
			mods:   netClosed(1, 28, doneAt),
			labs:   []domain.Lab{{ID: 1, Name: "Lab 1"}},
			now:    at(time.November, 9, 21),
			slot:   domain.CheckinSlot{Date: netUTC(time.November, 9), Kind: domain.CheckinEvening},
			wantOK: true,
		},
		{
			name: "slot date is not today: skipped",
			goal: netDefaultGoal(),
			mods: netClosed(1, 5, doneAt),
			now:  at(time.November, 9, 21),
			slot: domain.CheckinSlot{Date: netUTC(time.November, 8), Kind: domain.CheckinEvening},
		},
		{
			name:     "labs error is returned",
			goal:     netDefaultGoal(),
			mods:     netClosed(1, 5, doneAt),
			labsErr:  boom,
			now:      at(time.November, 9, 21),
			slot:     domain.CheckinSlot{Date: netUTC(time.November, 9), Kind: domain.CheckinEvening},
			wantFail: true,
		},
		{
			name:     "goal read error is returned",
			goal:     netDefaultGoal(),
			getErr:   boom,
			now:      at(time.November, 9, 21),
			slot:     domain.CheckinSlot{Date: netUTC(time.November, 9), Kind: domain.CheckinEvening},
			wantFail: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &netFakeRepo{goal: tt.goal, mods: tt.mods, labs: tt.labs, labsErr: tt.labsErr, getErr: tt.getErr}
			s := newNetTest(t, repo, tt.now)
			got, ok, err := s.BuildCheckin(ctx, tt.slot)
			if tt.wantFail {
				if !errors.Is(err, boom) {
					t.Fatalf("err = %v, want boom", err)
				}
				if ok {
					t.Error("ok = true on error, want false")
				}
				return
			}
			if err != nil {
				t.Fatalf("BuildCheckin: %v", err)
			}
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if !ok {
				return
			}
			if !got.Slot.Date.Equal(tt.slot.Date) || got.Slot.Kind != tt.slot.Kind {
				t.Errorf("Slot = %+v, want %+v", got.Slot, tt.slot)
			}
			if !got.Progress.Today.Equal(tt.slot.Date) {
				t.Errorf("Progress.Today = %s, want %s", got.Progress.Today, tt.slot.Date)
			}
		})
	}
}
