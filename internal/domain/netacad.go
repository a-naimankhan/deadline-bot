package domain

import (
	"fmt"
	"time"
)

// Лимиты NetAcad. Проверяются в сервисе и парсере; в БД только базовые CHECK.
const (
	MaxModules = 200
	MaxLabName = 200 // в рунах
)

// ModuleStatus — насколько честно пройден модуль. Нет строки в БД — не начат.
type ModuleStatus string

const (
	ModuleSkimmed ModuleStatus = "skimmed" // «прошёлся»: прокликал, чтобы позеленело
	ModuleRead    ModuleStatus = "read"    // «прочёл»
	ModuleClosed  ModuleStatus = "closed"  // «закрыл»: прочёл и разобрался
)

func (s ModuleStatus) Valid() bool {
	switch s {
	case ModuleSkimmed, ModuleRead, ModuleClosed:
		return true
	}
	return false
}

// Counts — идёт ли модуль в план и долг. «Прошёлся» не идёт.
func (s ModuleStatus) Counts() bool { return s == ModuleRead || s == ModuleClosed }

// NetGoal — единственная активная цель. Даты — календарные дни по Алматы,
// представлены полночью UTC (так их отдаёт DATE); In(loc) к ним не применять.
type NetGoal struct {
	TotalModules int
	StartDate    time.Time // день первой /netgoal; при обновлении не меняется
	EndDate      time.Time // последний день плана, включительно
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

type Module struct {
	Num       int
	Status    ModuleStatus
	DoneAt    *time.Time // когда впервые стал read/closed; nil у skimmed
	UpdatedAt time.Time
}

type Lab struct {
	ID        int64
	Name      string
	CreatedAt time.Time
	DoneAt    *time.Time
}

func (l Lab) IsDone() bool { return l.DoneAt != nil }

type CheckinKind string

const (
	CheckinNoon    CheckinKind = "noon"
	CheckinEvening CheckinKind = "evening"
)

// CheckinSlot — одна ежедневная сводка: локальная дата (полночь UTC) и слот.
type CheckinSlot struct {
	Date time.Time
	Kind CheckinKind
}

// ModuleRangeError — номер модуля за пределами цели. Для errors.Is это ErrInvalidInput.
type ModuleRangeError struct{ Total int }

func (e ModuleRangeError) Error() string { return fmt.Sprintf("module out of range 1..%d", e.Total) }
func (e ModuleRangeError) Unwrap() error { return ErrInvalidInput }

// NetProgress — всё, что известно о прогрессе на момент расчёта. Считается, не хранится.
type NetProgress struct {
	Total      int
	Today      time.Time // локальная дата, полночь UTC
	StartDate  time.Time
	EndDate    time.Time
	PlanDays   int     // D = End − Start
	DayIndex   int     // k: сколько дней плана началось (с сегодняшним), 0..D
	DaysLeft   int     // End − Today + 1, 0 если просрочено
	Overdue    bool    // Today > End
	PerDay     float64 // (Total − Base) / D, только для показа
	Base       int     // засчитано в день старта и раньше
	Done       int     // прочёл + закрыл среди 1..Total
	Closed     int
	Read       int
	Skimmed    int
	NotStarted int
	DoneToday  int

	TargetToday     int // накопленная цель к концу сегодня
	TargetYesterday int // накопленная цель к концу вчера
	Debt            int // max(0, TargetYesterday − Done)
	LeftToday       int // max(0, TargetToday − Done) — «план на сегодня»
	Remaining       int // Total − Done
	NextModule      int // первый не прочёл/закрыл; 0 — все

	LabsTotal     int
	LabsOpen      int
	LabsDoneToday int
	OpenLabs      []Lab // по id
	AllDone       bool  // Remaining == 0 && LabsOpen == 0
}

// NetCheckin — сводка для слота: что отправить.
type NetCheckin struct {
	Slot     CheckinSlot
	Progress NetProgress
}
