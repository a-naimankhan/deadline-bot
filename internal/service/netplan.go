package service

import (
	"time"

	"deadline-bot/internal/domain"
)

const day = 24 * time.Hour

// LocalDate — календарная дата t по loc как полночь UTC (в таком виде даты лежат в DATE).
func LocalDate(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// daysBetween — сколько календарных дней от a до b (обе — полночь UTC). Может быть отрицательным.
func daysBetween(a, b time.Time) int { return int(b.Sub(a) / day) }

func ceilDiv(a, b int) int { return (a + b - 1) / b } // a >= 0, b > 0

// ComputeNet считает план и долг. Засчитываются только «прочёл» и «закрыл».
// Всё, что засчитано в день старта и раньше, — стартовая точка (Base), план идёт с StartDate+1 по EndDate.
// Накопленная цель к концу j-го дня плана: Base + ceil((Total−Base)·j / D).
// Долг — отставание от цели на конец вчера, «план на сегодня» — от цели на конец сегодня.
func ComputeNet(g domain.NetGoal, mods []domain.Module, labs []domain.Lab, now time.Time, loc *time.Location) domain.NetProgress {
	today := LocalDate(now, loc)
	total := g.TotalModules
	d := max(daysBetween(g.StartDate, g.EndDate), 1) // D ≥ 1 гарантирует CHECK; на всякий случай без деления на 0
	raw := daysBetween(g.StartDate, today)
	p := domain.NetProgress{
		Total: total, Today: today, StartDate: g.StartDate, EndDate: g.EndDate,
		PlanDays: d, DayIndex: min(max(raw, 0), d), Overdue: today.After(g.EndDate),
	}
	if !p.Overdue {
		p.DaysLeft = daysBetween(today, g.EndDate) + 1
	}

	done := make(map[int]bool, len(mods))
	for _, m := range mods {
		if m.Num < 1 || m.Num > total {
			continue
		}
		switch m.Status {
		case domain.ModuleClosed:
			p.Closed++
		case domain.ModuleRead:
			p.Read++
		case domain.ModuleSkimmed:
			p.Skimmed++
		}
		if !m.Status.Counts() {
			continue
		}
		done[m.Num] = true
		if m.DoneAt != nil {
			at := LocalDate(*m.DoneAt, loc)
			if !at.After(g.StartDate) {
				p.Base++
			}
			if at.Equal(today) {
				p.DoneToday++
			}
		}
	}
	p.Done = p.Closed + p.Read
	p.NotStarted = total - p.Done - p.Skimmed
	p.Remaining = total - p.Done

	rest := total - p.Base
	target := func(j int) int { return p.Base + ceilDiv(rest*min(max(j, 0), d), d) }
	p.PerDay = float64(rest) / float64(d)
	p.TargetToday = target(raw)
	p.TargetYesterday = target(raw - 1)
	p.Debt = max(0, p.TargetYesterday-p.Done)
	p.LeftToday = max(0, p.TargetToday-p.Done)

	for n := 1; n <= total; n++ {
		if !done[n] {
			p.NextModule = n
			break
		}
	}

	for _, l := range labs { // repo отдаёт по id
		p.LabsTotal++
		switch {
		case l.DoneAt == nil:
			p.LabsOpen++
			p.OpenLabs = append(p.OpenLabs, l)
		case LocalDate(*l.DoneAt, loc).Equal(today):
			p.LabsDoneToday++
		}
	}
	p.AllDone = p.Remaining == 0 && p.LabsOpen == 0
	return p
}
