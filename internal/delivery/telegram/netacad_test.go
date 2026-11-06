package telegram

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"deadline-bot/internal/domain"
)

type goalCall struct {
	total int
	end   time.Time
}

type modCall struct {
	from, to int
	st       domain.ModuleStatus
}

// fakeNet — фейк NetService. prog и created отдаются как есть; err — ошибка каждого вызова.
type fakeNet struct {
	prog          domain.NetProgress
	created       bool
	lab           domain.Lab
	goalCalls     []goalCall
	modCalls      []modCall
	labNames      []string
	labDoneIDs    []int64
	progressCalls int
	resetCalls    int
	err           error
}

func (f *fakeNet) SetGoal(_ context.Context, total int, end time.Time) (domain.NetProgress, bool, error) {
	if f.err != nil {
		return domain.NetProgress{}, false, f.err
	}
	f.goalCalls = append(f.goalCalls, goalCall{total, end})
	return f.prog, f.created, nil
}

func (f *fakeNet) SetModules(_ context.Context, from, to int, st domain.ModuleStatus) (domain.NetProgress, error) {
	if f.err != nil {
		return domain.NetProgress{}, f.err
	}
	f.modCalls = append(f.modCalls, modCall{from, to, st})
	return f.prog, nil
}

func (f *fakeNet) AddLab(_ context.Context, name string) (domain.Lab, domain.NetProgress, error) {
	if f.err != nil {
		return domain.Lab{}, domain.NetProgress{}, f.err
	}
	f.labNames = append(f.labNames, name)
	return f.lab, f.prog, nil
}

func (f *fakeNet) LabDone(_ context.Context, id int64) (domain.NetProgress, error) {
	if f.err != nil {
		return domain.NetProgress{}, f.err
	}
	f.labDoneIDs = append(f.labDoneIDs, id)
	return f.prog, nil
}

func (f *fakeNet) Progress(context.Context) (domain.NetProgress, error) {
	if f.err != nil {
		return domain.NetProgress{}, f.err
	}
	f.progressCalls++
	return f.prog, nil
}

func (f *fakeNet) Reset(context.Context) error {
	if f.err != nil {
		return f.err
	}
	f.resetCalls++
	return nil
}

// newNetBot — бот с фейком NetService; сервис задач не нужен.
func newNetBot(t *testing.T, net *fakeNet, now time.Time) (*Bot, *fakeSender) {
	t.Helper()
	b, api := newTestBot(t, &fakeService{}, now)
	b.net = net
	return b, api
}

// newNetLoggedBot — как newNetBot, но лог пишется в буфер.
func newNetLoggedBot(t *testing.T, net *fakeNet, now time.Time) (*Bot, *bytes.Buffer) {
	t.Helper()
	b, _ := newNetBot(t, net, now)
	var buf bytes.Buffer
	b.log = slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	return b, &buf
}

// buttonData — данные всех кнопок разметки через пробел.
func buttonData(t *testing.T, m models.ReplyMarkup) string {
	t.Helper()
	kb, ok := m.(*models.InlineKeyboardMarkup)
	if !ok {
		t.Fatalf("reply markup = %T, want *models.InlineKeyboardMarkup", m)
	}
	var data []string
	for _, row := range kb.InlineKeyboard {
		for _, btn := range row {
			data = append(data, btn.CallbackData)
		}
	}
	return strings.Join(data, " ")
}

func lastMarkup(t *testing.T, api *fakeSender) models.ReplyMarkup {
	t.Helper()
	if len(api.sent) == 0 {
		t.Fatal("no message sent")
	}
	return api.sent[len(api.sent)-1].ReplyMarkup
}

// netProgressMid — типичный прогресс на 7-й день плана: 28 модулей, 8 готово, 1 долг.
func netProgressMid() domain.NetProgress {
	today := utcDay(2026, time.November, 6)
	return domain.NetProgress{
		Total:           28,
		Today:           today,
		StartDate:       utcDay(2026, time.November, 1),
		EndDate:         utcDay(2026, time.December, 15),
		PlanDays:        44,
		DayIndex:        5,
		DaysLeft:        40,
		PerDay:          0.6,
		Base:            0,
		Done:            8,
		Closed:          3,
		Read:            5,
		Skimmed:         1,
		NotStarted:      19,
		DoneToday:       1,
		TargetToday:     9,
		TargetYesterday: 8,
		Debt:            0,
		LeftToday:       1,
		Remaining:       20,
		NextModule:      9,
		LabsTotal:       0,
	}
}

func TestNetCommands(t *testing.T) {
	now := netNow(t)
	ctx := context.Background()

	t.Run("netgoal created", func(t *testing.T) {
		net := &fakeNet{created: true, prog: netProgressMid()}
		b, api := newNetBot(t, net, now)
		b.handle(ctx, message(ownerID, "/netgoal 28 15.12"))

		if len(net.goalCalls) != 1 || net.goalCalls[0].total != 28 || !net.goalCalls[0].end.Equal(utcDay(2026, time.December, 15)) {
			t.Fatalf("SetGoal calls = %+v", net.goalCalls)
		}
		got := lastText(t, api)
		for _, want := range []string{"28 модулей", "15.12", "/mod 1-5 закрыл"} {
			if !strings.Contains(got, want) {
				t.Errorf("reply = %q, want it to contain %q", got, want)
			}
		}
	})

	t.Run("netgoal update", func(t *testing.T) {
		net := &fakeNet{created: false, prog: netProgressMid()}
		b, api := newNetBot(t, net, now)
		b.handle(ctx, message(ownerID, "/netgoal 28 15.12"))

		if len(net.goalCalls) != 1 {
			t.Fatalf("SetGoal calls = %+v", net.goalCalls)
		}
		if got := lastText(t, api); !strings.Contains(got, "обновлена") {
			t.Errorf("reply = %q", got)
		}
	})

	t.Run("netgoal in the past is rejected before service", func(t *testing.T) {
		net := &fakeNet{prog: netProgressMid()}
		b, api := newNetBot(t, net, now)
		b.handle(ctx, message(ownerID, "/netgoal 28 05.11"))

		if len(net.goalCalls) != 0 {
			t.Errorf("service must not be called, got %+v", net.goalCalls)
		}
		if got := lastText(t, api); !strings.HasPrefix(got, "❌") {
			t.Errorf("reply = %q, want it to start with ❌", got)
		}
	})

	t.Run("mod range", func(t *testing.T) {
		net := &fakeNet{prog: netProgressMid()}
		b, api := newNetBot(t, net, now)
		b.handle(ctx, message(ownerID, "/mod 1-5 закрыл"))

		if len(net.modCalls) != 1 || net.modCalls[0] != (modCall{1, 5, domain.ModuleClosed}) {
			t.Fatalf("SetModules calls = %+v", net.modCalls)
		}
		got := lastText(t, api)
		if !strings.Contains(got, "Модули 1–5: закрыл") || !strings.Contains(got, "Готово") {
			t.Errorf("reply = %q", got)
		}
	})

	t.Run("mod skimmed says it does not count", func(t *testing.T) {
		net := &fakeNet{prog: netProgressMid()}
		b, api := newNetBot(t, net, now)
		b.handle(ctx, message(ownerID, "/mod 7 прошёлся"))

		if got := lastText(t, api); !strings.Contains(got, "в план не идёт") {
			t.Errorf("reply = %q", got)
		}
	})

	t.Run("mod out of goal range", func(t *testing.T) {
		net := &fakeNet{err: domain.ModuleRangeError{Total: 28}}
		b, api := newNetBot(t, net, now)
		b.handle(ctx, message(ownerID, "/mod 29 закрыл"))

		if got := lastText(t, api); !strings.Contains(got, "1–28") {
			t.Errorf("reply = %q, want goal range 1–28", got)
		}
	})

	t.Run("mod without goal", func(t *testing.T) {
		net := &fakeNet{err: fmt.Errorf("x: %w", domain.ErrNoGoal)}
		b, api := newNetBot(t, net, now)
		b.handle(ctx, message(ownerID, "/mod 1 закрыл"))

		if got := lastText(t, api); !strings.Contains(got, "/netgoal") {
			t.Errorf("reply = %q, want hint about /netgoal", got)
		}
	})

	t.Run("lab added", func(t *testing.T) {
		net := &fakeNet{lab: domain.Lab{ID: 3, Name: "Packet Tracer"}, prog: netProgressMid()}
		b, api := newNetBot(t, net, now)
		b.handle(ctx, message(ownerID, "/lab Packet Tracer"))

		if len(net.labNames) != 1 || net.labNames[0] != "Packet Tracer" {
			t.Fatalf("AddLab names = %v", net.labNames)
		}
		if got := lastText(t, api); !strings.Contains(got, "#3") || !strings.Contains(got, "/labdone 3") {
			t.Errorf("reply = %q", got)
		}
	})

	t.Run("labdone ok", func(t *testing.T) {
		net := &fakeNet{prog: netProgressMid()}
		b, api := newNetBot(t, net, now)
		b.handle(ctx, message(ownerID, "/labdone 3"))

		if len(net.labDoneIDs) != 1 || net.labDoneIDs[0] != 3 {
			t.Fatalf("LabDone ids = %v", net.labDoneIDs)
		}
		if got := lastText(t, api); !strings.Contains(got, "сделана") {
			t.Errorf("reply = %q", got)
		}
	})

	t.Run("labdone not found", func(t *testing.T) {
		net := &fakeNet{err: domain.ErrNotFound}
		b, api := newNetBot(t, net, now)
		b.handle(ctx, message(ownerID, "/labdone 3"))

		if got := lastText(t, api); !strings.Contains(got, "Лабы #3 нет") {
			t.Errorf("reply = %q", got)
		}
	})

	t.Run("net shows summary and module buttons", func(t *testing.T) {
		p := netProgressMid()
		p.NextModule = 13
		net := &fakeNet{prog: p}
		b, api := newNetBot(t, net, now)
		b.handle(ctx, message(ownerID, "/net"))

		got := lastText(t, api)
		if !strings.Contains(got, "NetAcad") || !strings.Contains(got, "Модуль 13") {
			t.Errorf("reply = %q", got)
		}
		if data := buttonData(t, lastMarkup(t, api)); data != "net:13:closed net:13:read net:13:skim" {
			t.Errorf("buttons = %q", data)
		}
	})

	t.Run("net with no modules left has no buttons", func(t *testing.T) {
		p := netProgressMid()
		p.NextModule = 0
		p.Remaining = 0
		net := &fakeNet{prog: p}
		b, api := newNetBot(t, net, now)
		b.handle(ctx, message(ownerID, "/net"))

		if lastMarkup(t, api) != nil {
			t.Errorf("markup = %T, want nil", lastMarkup(t, api))
		}
	})

	t.Run("net without goal", func(t *testing.T) {
		net := &fakeNet{err: domain.ErrNoGoal}
		b, api := newNetBot(t, net, now)
		b.handle(ctx, message(ownerID, "/net"))

		if got := lastText(t, api); !strings.Contains(got, "Цели NetAcad нет") {
			t.Errorf("reply = %q", got)
		}
	})

	t.Run("netreset asks with two buttons and does not reset", func(t *testing.T) {
		net := &fakeNet{}
		b, api := newNetBot(t, net, now)
		b.handle(ctx, message(ownerID, "/netreset"))

		if net.resetCalls != 0 {
			t.Errorf("Reset called %d times before confirmation", net.resetCalls)
		}
		ts := now.Unix()
		want := fmt.Sprintf("nrst:%d nrstx:%d", ts, ts)
		if data := buttonData(t, lastMarkup(t, api)); data != want {
			t.Errorf("buttons = %q, want %q", data, want)
		}
	})
}

func TestNetCallbacks(t *testing.T) {
	now := netNow(t)
	ctx := context.Background()

	t.Run("module status buttons", func(t *testing.T) {
		for _, tt := range []struct {
			code string
			st   domain.ModuleStatus
			want string
		}{
			{"closed", domain.ModuleClosed, "закрыл"},
			{"read", domain.ModuleRead, "прочёл"},
			{"skim", domain.ModuleSkimmed, "прошёлся"},
		} {
			t.Run(tt.code, func(t *testing.T) {
				net := &fakeNet{prog: netProgressMid()}
				b, api := newNetBot(t, net, now)
				b.handle(ctx, callback(ownerID, "net:6:"+tt.code))

				if len(net.modCalls) != 1 || net.modCalls[0] != (modCall{6, 6, tt.st}) {
					t.Fatalf("SetModules calls = %+v", net.modCalls)
				}
				if len(api.answered) != 1 || api.answered[0].Text != "Записал ✅" {
					t.Errorf("answered = %+v", api.answered)
				}
				if len(api.edited) != 1 {
					t.Fatalf("edited = %d, want 1", len(api.edited))
				}
				e := api.edited[0]
				if !strings.Contains(e.Text, "Модуль 6:") || !strings.Contains(e.Text, tt.want) || e.ReplyMarkup != nil {
					t.Errorf("edit = %+v", e)
				}
			})
		}
	})

	t.Run("nothing today with zero done", func(t *testing.T) {
		p := netProgressMid()
		p.DoneToday = 0
		net := &fakeNet{prog: p}
		b, api := newNetBot(t, net, now)
		b.handle(ctx, callback(ownerID, "net:6:none"))

		if net.progressCalls != 1 || len(net.modCalls) != 0 {
			t.Errorf("progress=%d modCalls=%+v", net.progressCalls, net.modCalls)
		}
		if len(api.edited) != 1 || !strings.Contains(api.edited[0].Text, "ноль") {
			t.Errorf("edited = %+v", api.edited)
		}
	})

	t.Run("nothing today when already counted", func(t *testing.T) {
		p := netProgressMid()
		p.DoneToday = 2
		net := &fakeNet{prog: p}
		b, api := newNetBot(t, net, now)
		b.handle(ctx, callback(ownerID, "net:6:none"))

		if len(api.edited) != 1 || !strings.Contains(api.edited[0].Text, "уже засчитано") {
			t.Errorf("edited = %+v", api.edited)
		}
	})

	t.Run("nothing today when overdue", func(t *testing.T) {
		p := netProgressMid()
		p.Overdue = true
		net := &fakeNet{prog: p}
		b, api := newNetBot(t, net, now)
		b.handle(ctx, callback(ownerID, "net:6:none"))

		if len(api.edited) != 1 || !strings.Contains(api.edited[0].Text, "Срок прошёл") {
			t.Errorf("edited = %+v", api.edited)
		}
	})

	for _, data := range []string{"net:6:bogus", "net:x:closed", "net:6", "nrst"} {
		t.Run("bad data "+data, func(t *testing.T) {
			net := &fakeNet{prog: netProgressMid()}
			b, api := newNetBot(t, net, now)
			b.handle(ctx, callback(ownerID, data))

			if len(api.answered) != 1 || len(api.edited) != 0 {
				t.Errorf("answered=%d edited=%d", len(api.answered), len(api.edited))
			}
			if len(net.modCalls)+len(net.goalCalls)+len(net.labDoneIDs)+net.progressCalls+net.resetCalls != 0 {
				t.Errorf("service was called: %+v", net)
			}
		})
	}

	t.Run("reset confirmed", func(t *testing.T) {
		net := &fakeNet{}
		b, api := newNetBot(t, net, now)
		b.handle(ctx, callback(ownerID, fmt.Sprintf("nrst:%d", now.Unix())))

		if net.resetCalls != 1 {
			t.Fatalf("resetCalls = %d, want 1", net.resetCalls)
		}
		if len(api.edited) != 1 || !strings.Contains(api.edited[0].Text, "стёрт") || api.edited[0].ReplyMarkup != nil {
			t.Errorf("edited = %+v", api.edited)
		}
	})

	t.Run("reset expired", func(t *testing.T) {
		net := &fakeNet{}
		b, api := newNetBot(t, net, now)
		b.handle(ctx, callback(ownerID, fmt.Sprintf("nrst:%d", now.Unix()-601)))

		if net.resetCalls != 0 {
			t.Errorf("resetCalls = %d, want 0", net.resetCalls)
		}
		if len(api.answered) != 1 || !strings.Contains(api.answered[0].Text, "устарела") {
			t.Errorf("answered = %+v", api.answered)
		}
		if len(api.edited) != 0 {
			t.Error("message must not be edited")
		}
	})

	t.Run("reset cancelled", func(t *testing.T) {
		net := &fakeNet{}
		b, api := newNetBot(t, net, now)
		b.handle(ctx, callback(ownerID, fmt.Sprintf("nrstx:%d", now.Unix())))

		if net.resetCalls != 0 {
			t.Errorf("resetCalls = %d, want 0", net.resetCalls)
		}
		if len(api.edited) != 1 || !strings.Contains(api.edited[0].Text, "Отменено") {
			t.Errorf("edited = %+v", api.edited)
		}
	})

	t.Run("stranger cannot change module", func(t *testing.T) {
		net := &fakeNet{prog: netProgressMid()}
		b, api := newNetBot(t, net, now)
		b.handle(ctx, callback(999, "net:6:closed"))

		if len(net.modCalls) != 0 || len(api.answered) != 0 {
			t.Errorf("stranger got a reaction: mods=%+v answered=%d", net.modCalls, len(api.answered))
		}
	})

	t.Run("stranger cannot reset", func(t *testing.T) {
		net := &fakeNet{}
		b, api := newNetBot(t, net, now)
		b.handle(ctx, callback(999, fmt.Sprintf("nrst:%d", now.Unix())))

		if net.resetCalls != 0 || len(api.answered) != 0 {
			t.Errorf("stranger got a reaction: resets=%d answered=%d", net.resetCalls, len(api.answered))
		}
	})
}

func TestNetStrangerCommands(t *testing.T) {
	now := netNow(t)
	ctx := context.Background()
	for _, text := range []string{"/netgoal 28 15.12", "/mod 1-5 закрыл", "/lab X", "/labdone 1", "/net", "/netreset"} {
		t.Run(text, func(t *testing.T) {
			net := &fakeNet{prog: netProgressMid()}
			b, api := newNetBot(t, net, now)
			b.handle(ctx, message(999, text))

			if len(api.sent) != 0 || len(net.goalCalls)+len(net.modCalls)+len(net.labNames)+len(net.labDoneIDs)+net.progressCalls != 0 {
				t.Errorf("stranger got a reaction: sent=%d", len(api.sent))
			}
		})
	}
}

func TestNetLogging(t *testing.T) {
	now := netNow(t)
	ctx := context.Background()

	tests := []struct {
		name    string
		net     *fakeNet
		update  *models.Update
		want    []string
		notWant []string
	}{
		{
			name:    "lab name never logged, lab id is",
			net:     &fakeNet{lab: domain.Lab{ID: 3, Name: "Секретная лаба"}, prog: netProgressMid()},
			update:  message(ownerID, "/lab Секретная лаба"),
			want:    []string{`"cmd":"/lab"`, `"lab_id":3`, `"result":"ok"`},
			notWant: []string{"Секретная"},
		},
		{
			name:    "labdone logs lab id only",
			net:     &fakeNet{prog: netProgressMid()},
			update:  message(ownerID, "/labdone 3"),
			want:    []string{`"cmd":"/labdone"`, `"lab_id":3`, `"result":"ok"`},
			notWant: []string{"Секретная"},
		},
		{
			name:   "mod logs module",
			net:    &fakeNet{prog: netProgressMid()},
			update: message(ownerID, "/mod 1-5 закрыл"),
			want:   []string{`"module":1`, `"result":"ok"`},
		},
		{
			name:   "netgoal logs total",
			net:    &fakeNet{created: true, prog: netProgressMid()},
			update: message(ownerID, "/netgoal 28 15.12"),
			want:   []string{`"cmd":"/netgoal"`, `"total":28`},
		},
		{
			name:   "net without goal is info",
			net:    &fakeNet{err: domain.ErrNoGoal},
			update: message(ownerID, "/net"),
			want:   []string{`"result":"no_goal"`, `"level":"INFO"`},
		},
		{
			name:    "module callback logs action and module",
			net:     &fakeNet{prog: netProgressMid()},
			update:  callback(ownerID, "net:6:closed"),
			want:    []string{`"action":"net_closed"`, `"module":6`, `"result":"ok"`},
			notWant: []string{"Секретная"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, buf := newNetLoggedBot(t, tt.net, now)
			b.handle(ctx, tt.update)
			out := buf.String()
			for _, w := range tt.want {
				if !strings.Contains(out, w) {
					t.Errorf("log %s\nmissing %s", out, w)
				}
			}
			for _, nw := range tt.notWant {
				if strings.Contains(out, nw) {
					t.Errorf("log %s\nmust not contain %q", out, nw)
				}
			}
		})
	}
}

func TestNetTexts(t *testing.T) {
	t.Run("plural", func(t *testing.T) {
		tests := map[int]string{
			0: "модулей", 1: "модуль", 2: "модуля", 4: "модуля", 5: "модулей",
			11: "модулей", 12: "модулей", 14: "модулей", 21: "модуль", 22: "модуля",
			111: "модулей", 112: "модулей",
		}
		for n, want := range tests {
			if got := plural(n, "модуль", "модуля", "модулей"); got != want {
				t.Errorf("plural(%d) = %q, want %q", n, got, want)
			}
		}
	})

	t.Run("labPace", func(t *testing.T) {
		tests := []struct {
			open, daysLeft int
			want           string
		}{
			{0, 10, ""},
			{3, 0, ""},
			{3, 26, "≈1 раз в 8 дн."},
			{30, 26, "≈2 в день"},
			{5, 5, "≈1 в день"},
			{1, 1, "≈1 в день"},
		}
		for _, tt := range tests {
			if got := labPace(tt.open, tt.daysLeft); got != tt.want {
				t.Errorf("labPace(%d, %d) = %q, want %q", tt.open, tt.daysLeft, got, tt.want)
			}
		}
	})

	t.Run("fmtPerDay", func(t *testing.T) {
		if got := fmtPerDay(23.0 / 39); got != "0,6" {
			t.Errorf("fmtPerDay = %q, want 0,6", got)
		}
	})

	t.Run("checkinText", func(t *testing.T) {
		base := netProgressMid()

		overdue := base
		overdue.Overdue = true
		overdue.DaysLeft = 0
		overdue.Today = utcDay(2026, time.December, 17)
		overdue.Remaining = 3
		overdue.LabsOpen = 2

		noon := base
		noon.DoneToday = 0
		noon.LabsDoneToday = 0
		noon.DayIndex = 0

		zero := base
		zero.DoneToday = 0
		zero.LabsDoneToday = 0

		labOnly := base
		labOnly.DoneToday = 0
		labOnly.LabsDoneToday = 1

		twoDone := base
		twoDone.DoneToday = 2

		noModules := base
		noModules.NextModule = 0
		noModules.LabsOpen = 2
		noModules.DoneToday = 3

		next13 := base
		next13.NextModule = 13
		next13.DoneToday = 1

		tests := []struct {
			name     string
			progress domain.NetProgress
			want     []string
			notWant  []string
		}{
			{"overdue", overdue, []string{"СРОК NetAcad ПРОШЁЛ", "/netgoal"}, nil},
			{"start day", noon, []string{"день старта"}, nil},
			{"zero day", zero, []string{"ноль"}, nil},
			{"two done today", twoDone, []string{"итог дня", "2 модуля"}, []string{"ноль"}},
			{"only labs today is not zero", labOnly, []string{"лаб сделано 1"}, []string{"ноль"}},
			{"no modules left points to labdone", noModules, []string{"/labdone"}, nil},
			{"next module in summary", next13, []string{"Модуль 13"}, nil},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				got := checkinText(domain.NetCheckin{Progress: tt.progress})
				for _, w := range tt.want {
					if !strings.Contains(got, w) {
						t.Errorf("text = %q, want it to contain %q", got, w)
					}
				}
				for _, nw := range tt.notWant {
					if strings.Contains(got, nw) {
						t.Errorf("text = %q, must not contain %q", got, nw)
					}
				}
			})
		}
	})

	t.Run("netSummaryText", func(t *testing.T) {
		p := netProgressMid()

		t.Run("no labs", func(t *testing.T) {
			if got := netSummaryText(p); !strings.Contains(got, "пока не добавлены") {
				t.Errorf("text = %q", got)
			}
		})

		t.Run("seven open labs lists five", func(t *testing.T) {
			q := p
			q.LabsTotal, q.LabsOpen = 7, 7
			for i := 1; i <= 7; i++ {
				q.OpenLabs = append(q.OpenLabs, domain.Lab{ID: int64(i), Name: fmt.Sprintf("Lab%d", i)})
			}
			got := netSummaryText(q)
			if !strings.Contains(got, "…и ещё 2") {
				t.Errorf("text = %q, want «…и ещё 2»", got)
			}
			if n := strings.Count(got, "  #"); n != maxListedLabs {
				t.Errorf("listed labs = %d, want %d", n, maxListedLabs)
			}
		})

		t.Run("debt", func(t *testing.T) {
			q := p
			q.Debt = 3
			if got := netSummaryText(q); !strings.Contains(got, "Долг: 3 модуля") {
				t.Errorf("text = %q", got)
			}
			q.Debt = 0
			if got := netSummaryText(q); !strings.Contains(got, "Долг: нет") {
				t.Errorf("text = %q", got)
			}
		})

		t.Run("overdue has no debt line", func(t *testing.T) {
			q := p
			q.Overdue = true
			q.Debt = 3
			q.Today = q.EndDate.AddDate(0, 0, 2)
			got := netSummaryText(q)
			if !strings.Contains(got, "просрочено на 2 дн.") {
				t.Errorf("text = %q", got)
			}
			if strings.Contains(got, "Долг:") {
				t.Errorf("text = %q, must not contain debt line", got)
			}
		})

		t.Run("done for today", func(t *testing.T) {
			q := p
			q.LeftToday = 0
			if got := netSummaryText(q); !strings.Contains(got, "выполнен") {
				t.Errorf("text = %q", got)
			}
		})
	})
}
