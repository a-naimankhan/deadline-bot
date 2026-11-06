package domain

import "time"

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
