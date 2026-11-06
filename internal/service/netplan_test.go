package service

import (
	"math"
	"testing"
	"time"

	"deadline-bot/internal/domain"
)

// netField — поле NetProgress по имени, чтобы таблица проверяла только нужные поля.
func netField(p domain.NetProgress, name string) (int, bool) {
	b2i := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	switch name {
	case "Total":
		return p.Total, true
	case "PlanDays":
		return p.PlanDays, true
	case "DayIndex":
		return p.DayIndex, true
	case "DaysLeft":
		return p.DaysLeft, true
	case "Overdue":
		return b2i(p.Overdue), true
	case "Base":
		return p.Base, true
	case "Done":
		return p.Done, true
	case "Closed":
		return p.Closed, true
	case "Read":
		return p.Read, true
	case "Skimmed":
		return p.Skimmed, true
	case "NotStarted":
		return p.NotStarted, true
	case "DoneToday":
		return p.DoneToday, true
	case "TargetToday":
		return p.TargetToday, true
	case "TargetYesterday":
		return p.TargetYesterday, true
	case "Debt":
		return p.Debt, true
	case "LeftToday":
		return p.LeftToday, true
	case "Remaining":
		return p.Remaining, true
	case "NextModule":
		return p.NextModule, true
	case "LabsTotal":
		return p.LabsTotal, true
	case "LabsOpen":
		return p.LabsOpen, true
	case "LabsDoneToday":
		return p.LabsDoneToday, true
	case "AllDone":
		return b2i(p.AllDone), true
	}
	return 0, false
}

func assertNetFields(t *testing.T, p domain.NetProgress, want map[string]int) {
	t.Helper()
	for name, w := range want {
		got, ok := netField(p, name)
		if !ok {
			t.Fatalf("неизвестное поле %q в таблице теста", name)
		}
		if got != w {
			t.Errorf("%s = %d, want %d", name, got, w)
		}
	}
}

func TestLocalDate(t *testing.T) {
	loc := almaty(t)
	utcMidnight := func(d int) time.Time { return time.Date(2026, time.November, d, 0, 0, 0, 0, time.UTC) }

	tests := []struct {
		name string
		t    time.Time
		want time.Time
	}{
		{
			// 23:30 по Алматы — ещё тот же календарный день
			name: "late evening local keeps local date",
			t:    time.Date(2026, time.November, 6, 23, 30, 0, 0, loc),
			want: utcMidnight(6),
		},
		{
			// 20:00 UTC — в Алматы уже следующий день (UTC+5)
			name: "UTC instant after local midnight moves to next local date",
			t:    time.Date(2026, time.November, 6, 20, 0, 0, 0, time.UTC),
			want: utcMidnight(7),
		},
		{
			// 00:30 UTC — в Алматы 05:30 того же дня
			name: "early UTC instant maps to same local date",
			t:    time.Date(2026, time.November, 6, 0, 30, 0, 0, time.UTC),
			want: utcMidnight(6),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := LocalDate(tt.t, loc)
			if !got.Equal(tt.want) {
				t.Errorf("LocalDate = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestComputeNet(t *testing.T) {
	loc := almaty(t)
	at := func(month time.Month, d, h, mi int) time.Time {
		return time.Date(2026, month, d, h, mi, 0, 0, loc)
	}
	nov := func(d, h, mi int) time.Time { return at(time.November, d, h, mi) }
	dec := func(d, h, mi int) time.Time { return at(time.December, d, h, mi) }
	utc := func(month time.Month, d int) time.Time {
		return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC)
	}
	ptr := func(t time.Time) *time.Time { return &t }
	// g — цель со стартом 06.11 и заданным числом модулей; срок берём календарной датой end.
	g := func(total int, end time.Time) domain.NetGoal {
		return domain.NetGoal{
			TotalModules: total,
			StartDate:    utc(time.November, 6),
			EndDate:      time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, time.UTC),
		}
	}
	mod := func(num int, st domain.ModuleStatus, doneAt *time.Time) domain.Module {
		return domain.Module{Num: num, Status: st, DoneAt: doneAt}
	}
	// closed15 — модули 1..5 закрыты 06.11 10:00 (стартовая точка).
	closed15 := func() []domain.Module {
		var out []domain.Module
		for n := 1; n <= 5; n++ {
			out = append(out, mod(n, domain.ModuleClosed, ptr(nov(6, 10, 0))))
		}
		return out
	}
	// withM6 — плюс модуль 6 прочитан 07.11 20:00.
	withM6 := append(closed15(), mod(6, domain.ModuleRead, ptr(nov(7, 20, 0))))

	// Цель по умолчанию: 28 модулей, 06.11 → 15.12 (D = 39).
	defGoal := g(28, dec(15, 0, 0))

	tests := []struct {
		name string
		goal domain.NetGoal
		mods []domain.Module
		labs []domain.Lab
		now  time.Time
		want map[string]int
	}{
		{
			name: "setup day: 1-5 closed on start day",
			goal: defGoal,
			mods: closed15(),
			now:  nov(6, 21, 0),
			want: map[string]int{
				"DayIndex": 0, "PlanDays": 39, "Base": 5, "Done": 5,
				"TargetToday": 5, "TargetYesterday": 5, "Debt": 0, "LeftToday": 0,
				"DoneToday": 5, "NextModule": 6, "DaysLeft": 40, "Overdue": 0,
			},
		},
		{
			name: "day 1: module 6 read today",
			goal: defGoal,
			mods: withM6,
			now:  nov(7, 21, 0),
			want: map[string]int{
				"DayIndex": 1, "TargetToday": 6, "TargetYesterday": 5, "Done": 6,
				"Debt": 0, "LeftToday": 0, "DoneToday": 1, "NextModule": 7,
			},
		},
		{
			name: "day 1: nothing new today, quota of 1 left",
			goal: defGoal,
			mods: closed15(),
			now:  nov(7, 21, 0),
			want: map[string]int{"Done": 5, "LeftToday": 1, "Debt": 0, "DoneToday": 0},
		},
		{
			name: "day 2: yesterday met, today's quota 1 left",
			goal: defGoal,
			mods: withM6,
			now:  nov(8, 21, 0),
			want: map[string]int{"TargetToday": 7, "TargetYesterday": 6, "Debt": 0, "LeftToday": 1},
		},
		{
			name: "day 3: yesterday missed, debt 1",
			goal: defGoal,
			mods: withM6,
			now:  nov(9, 21, 0),
			want: map[string]int{"TargetToday": 7, "TargetYesterday": 7, "Debt": 1, "LeftToday": 1, "DaysLeft": 37},
		},
		{
			name: "day 14: long silence builds debt",
			goal: defGoal,
			mods: withM6,
			now:  nov(20, 21, 0),
			want: map[string]int{
				"DayIndex": 14, "TargetToday": 14, "TargetYesterday": 13,
				"Debt": 7, "LeftToday": 8, "DaysLeft": 26,
			},
		},
		{
			name: "goal extended to 31.12: debt softened, not erased",
			goal: g(28, dec(31, 0, 0)),
			mods: withM6,
			now:  nov(20, 21, 0),
			want: map[string]int{
				"PlanDays": 55, "TargetToday": 11, "TargetYesterday": 11,
				"Debt": 5, "LeftToday": 5,
			},
		},
		{
			name: "last plan day: all remaining is due",
			goal: defGoal,
			mods: withM6,
			now:  dec(15, 21, 0),
			want: map[string]int{
				"DayIndex": 39, "TargetToday": 28, "TargetYesterday": 28,
				"Debt": 22, "LeftToday": 22, "DaysLeft": 1, "Overdue": 0,
			},
		},
		{
			name: "overdue: deadline passed, remaining is debt",
			goal: defGoal,
			mods: withM6,
			now:  dec(17, 21, 0),
			want: map[string]int{
				"Overdue": 1, "DaysLeft": 0, "Debt": 22, "LeftToday": 22, "Remaining": 22,
			},
		},
		{
			name: "quality breakdown: out-of-range module is ignored",
			goal: defGoal,
			mods: []domain.Module{
				mod(1, domain.ModuleClosed, ptr(nov(6, 10, 0))),
				mod(2, domain.ModuleClosed, ptr(nov(6, 10, 0))),
				mod(3, domain.ModuleClosed, ptr(nov(6, 10, 0))),
				mod(4, domain.ModuleClosed, ptr(nov(6, 10, 0))),
				mod(5, domain.ModuleClosed, ptr(nov(6, 10, 0))),
				mod(6, domain.ModuleRead, ptr(nov(7, 20, 0))),
				mod(7, domain.ModuleSkimmed, nil),
				mod(8, domain.ModuleSkimmed, nil),
				mod(9, domain.ModuleSkimmed, nil),
				mod(30, domain.ModuleClosed, ptr(nov(7, 20, 0))), // номер > 28
			},
			now: nov(9, 21, 0),
			want: map[string]int{
				"Closed": 5, "Read": 1, "Skimmed": 3, "NotStarted": 19,
				"Done": 6, "NextModule": 7,
			},
		},
		{
			name: "total reduced to 4: modules above total are ignored",
			goal: g(4, dec(15, 0, 0)),
			mods: func() []domain.Module {
				var out []domain.Module
				for n := 1; n <= 6; n++ {
					out = append(out, mod(n, domain.ModuleClosed, ptr(nov(6, 10, 0))))
				}
				return out
			}(),
			now: nov(6, 21, 0),
			want: map[string]int{
				"Closed": 4, "Done": 4, "Remaining": 0, "NextModule": 0,
				"Base": 4, "Debt": 0, "AllDone": 1,
			},
		},
		{
			name: "read module without done_at counts as done but not as base",
			goal: defGoal,
			mods: []domain.Module{mod(3, domain.ModuleRead, nil)},
			now:  nov(7, 21, 0),
			want: map[string]int{"Done": 1, "Base": 0, "DoneToday": 0, "NextModule": 1},
		},
		{
			name: "midnight boundary: only 08.11 00:01 counts as today",
			goal: defGoal,
			mods: []domain.Module{
				mod(1, domain.ModuleClosed, ptr(nov(7, 23, 59))),
				mod(2, domain.ModuleClosed, ptr(nov(8, 0, 1))),
			},
			now:  nov(8, 1, 0),
			want: map[string]int{"DoneToday": 1, "Done": 2, "Base": 0},
		},
		{
			name: "module closed yesterday is not counted as done today",
			goal: defGoal,
			mods: withM6,
			now:  nov(8, 21, 0),
			want: map[string]int{"DoneToday": 0, "Done": 6},
		},
		{
			name: "clock before start date: no panic, nothing due",
			goal: defGoal,
			mods: closed15(),
			now:  nov(5, 10, 0),
			want: map[string]int{"DayIndex": 0, "Debt": 0, "LeftToday": 0, "DaysLeft": 41},
		},
		{
			name: "total 5, all closed: nothing remaining",
			goal: g(5, dec(15, 0, 0)),
			mods: closed15(),
			now:  nov(6, 21, 0),
			want: map[string]int{"Remaining": 0, "AllDone": 1},
		},
		{
			name: "modules remaining: not all done",
			goal: defGoal,
			mods: closed15(),
			now:  nov(6, 21, 0),
			want: map[string]int{"Remaining": 23, "AllDone": 0},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := ComputeNet(tt.goal, tt.mods, tt.labs, tt.now, loc)
			assertNetFields(t, p, tt.want)
		})
	}
}

func TestComputeNetLabs(t *testing.T) {
	loc := almaty(t)
	nov := func(d, h, mi int) time.Time {
		return time.Date(2026, time.November, d, h, mi, 0, 0, loc)
	}
	ptr := func(t time.Time) *time.Time { return &t }
	goal := domain.NetGoal{
		TotalModules: 28,
		StartDate:    time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC),
		EndDate:      time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC),
	}
	// closedAll — модули 1..28 закрыты 06.11.
	closedAll := func() []domain.Module {
		var out []domain.Module
		for n := 1; n <= 28; n++ {
			out = append(out, domain.Module{Num: n, Status: domain.ModuleClosed, DoneAt: ptr(nov(6, 10, 0))})
		}
		return out
	}
	// closed15 — модули 1..5 закрыты 06.11.
	closed15 := func() []domain.Module { return closedAll()[:5] }

	tests := []struct {
		name     string
		mods     []domain.Module
		labs     []domain.Lab
		want     map[string]int
		wantOpen []int64
	}{
		{
			name: "two open labs, one done today",
			mods: closed15(),
			labs: []domain.Lab{
				{ID: 1, Name: "a", DoneAt: ptr(nov(20, 12, 0))},
				{ID: 2, Name: "b"},
				{ID: 3, Name: "c"},
				{ID: 4, Name: "d", DoneAt: ptr(nov(10, 12, 0))},
			},
			want:     map[string]int{"LabsTotal": 4, "LabsOpen": 2, "LabsDoneToday": 1, "AllDone": 0},
			wantOpen: []int64{2, 3},
		},
		{
			name: "all modules and labs done: all done",
			mods: closedAll(),
			labs: []domain.Lab{{ID: 1, Name: "a", DoneAt: ptr(nov(10, 12, 0))}},
			want: map[string]int{"LabsTotal": 1, "LabsOpen": 0, "AllDone": 1},
		},
		{
			name:     "all modules done, one lab open: not all done",
			mods:     closedAll(),
			labs:     []domain.Lab{{ID: 1, Name: "a"}},
			want:     map[string]int{"LabsTotal": 1, "LabsOpen": 1, "AllDone": 0},
			wantOpen: []int64{1},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := ComputeNet(goal, tt.mods, tt.labs, nov(20, 21, 0), loc)
			assertNetFields(t, p, tt.want)
			if len(p.OpenLabs) != len(tt.wantOpen) {
				t.Fatalf("OpenLabs len = %d, want %d", len(p.OpenLabs), len(tt.wantOpen))
			}
			for i, id := range tt.wantOpen {
				if p.OpenLabs[i].ID != id {
					t.Errorf("OpenLabs[%d].ID = %d, want %d", i, p.OpenLabs[i].ID, id)
				}
			}
		})
	}
}

func TestComputeNetPerDay(t *testing.T) {
	loc := almaty(t)
	goal := domain.NetGoal{
		TotalModules: 28,
		StartDate:    time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC),
		EndDate:      time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC),
	}
	doneAt := time.Date(2026, time.November, 6, 10, 0, 0, 0, loc)
	var mods []domain.Module
	for n := 1; n <= 5; n++ {
		mods = append(mods, domain.Module{Num: n, Status: domain.ModuleClosed, DoneAt: &doneAt})
	}
	now := time.Date(2026, time.November, 6, 21, 0, 0, 0, loc)

	p := ComputeNet(goal, mods, nil, now, loc)
	// (28 − 5) / 39 — 5 засчитано в день старта, 39 дней плана
	if want := 23.0 / 39.0; math.Abs(p.PerDay-want) > 1e-9 {
		t.Errorf("PerDay = %v, want %v", p.PerDay, want)
	}
}
