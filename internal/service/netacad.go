package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"deadline-bot/internal/domain"
)

// MaxGoalAheadDays — дальше этого срок цели не ставим (опечатка в годе).
const MaxGoalAheadDays = 366

// NetRepo — то, что NetAcad-трекеру нужно от хранилища.
type NetRepo interface {
	GetNetGoal(ctx context.Context) (domain.NetGoal, error)
	UpsertNetGoal(ctx context.Context, g domain.NetGoal, at time.Time) (domain.NetGoal, error)
	ListModules(ctx context.Context) ([]domain.Module, error)
	SetModules(ctx context.Context, from, to int, st domain.ModuleStatus, at time.Time) error
	AddLab(ctx context.Context, name string, at time.Time) (domain.Lab, error)
	ListLabs(ctx context.Context) ([]domain.Lab, error)
	MarkLabDone(ctx context.Context, id int64, at time.Time) error
	ResetNet(ctx context.Context) error
}

// Net — use cases NetAcad-трекера.
type Net struct {
	repo  NetRepo
	loc   *time.Location
	clock func() time.Time
}

func NewNet(repo NetRepo, loc *time.Location, clock func() time.Time) *Net {
	return &Net{repo: repo, loc: loc, clock: clock}
}

// SetGoal создаёт цель (created=true, старт — сегодня) или обновляет число модулей и срок,
// сохраняя дату старта, отметки и лабы. end — календарная дата, время суток игнорируется.
func (s *Net) SetGoal(ctx context.Context, total int, end time.Time) (domain.NetProgress, bool, error) {
	now := s.clock()
	today := LocalDate(now, s.loc)
	end = time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, time.UTC)
	if total < 1 || total > domain.MaxModules {
		return domain.NetProgress{}, false, fmt.Errorf("total modules %d: %w", total, domain.ErrInvalidInput)
	}
	if !end.After(today) {
		return domain.NetProgress{}, false, fmt.Errorf("goal end is not after today: %w", domain.ErrInvalidInput)
	}
	if daysBetween(today, end) > MaxGoalAheadDays {
		return domain.NetProgress{}, false, fmt.Errorf("goal end is more than %d days ahead: %w", MaxGoalAheadDays, domain.ErrInvalidInput)
	}

	start := today
	created := true
	existing, err := s.repo.GetNetGoal(ctx)
	switch {
	case err == nil:
		start = existing.StartDate
		created = false
	case errors.Is(err, domain.ErrNotFound):
		// первой цели нет: старт — сегодня
	default:
		return domain.NetProgress{}, false, fmt.Errorf("get goal: %w", err)
	}

	g, err := s.repo.UpsertNetGoal(ctx, domain.NetGoal{TotalModules: total, StartDate: start, EndDate: end}, now.UTC())
	if err != nil {
		return domain.NetProgress{}, false, fmt.Errorf("upsert goal: %w", err)
	}
	p, err := s.progressFor(ctx, g)
	if err != nil {
		return domain.NetProgress{}, false, err
	}
	return p, created, nil
}

// SetModules ставит статус модулям from..to (включительно); модули за пределами цели — ModuleRangeError.
func (s *Net) SetModules(ctx context.Context, from, to int, st domain.ModuleStatus) (domain.NetProgress, error) {
	if from < 1 || to < from || !st.Valid() {
		return domain.NetProgress{}, fmt.Errorf("modules %d-%d status %q: %w", from, to, st, domain.ErrInvalidInput)
	}
	g, err := s.goal(ctx)
	if err != nil {
		return domain.NetProgress{}, err
	}
	if to > g.TotalModules {
		return domain.NetProgress{}, domain.ModuleRangeError{Total: g.TotalModules}
	}
	if err := s.repo.SetModules(ctx, from, to, st, s.clock().UTC()); err != nil {
		return domain.NetProgress{}, fmt.Errorf("set modules: %w", err)
	}
	return s.progressFor(ctx, g)
}

// AddLab добавляет лабу. Имя в тексты ошибок не попадает.
func (s *Net) AddLab(ctx context.Context, name string) (domain.Lab, domain.NetProgress, error) {
	name = strings.Join(strings.Fields(name), " ")
	if n := utf8.RuneCountInString(name); n == 0 || n > domain.MaxLabName {
		return domain.Lab{}, domain.NetProgress{}, fmt.Errorf("lab name length %d: %w", n, domain.ErrInvalidInput)
	}
	g, err := s.goal(ctx)
	if err != nil {
		return domain.Lab{}, domain.NetProgress{}, err
	}
	lab, err := s.repo.AddLab(ctx, name, s.clock().UTC())
	if err != nil {
		return domain.Lab{}, domain.NetProgress{}, fmt.Errorf("add lab: %w", err)
	}
	p, err := s.progressFor(ctx, g)
	if err != nil {
		return domain.Lab{}, domain.NetProgress{}, err
	}
	return lab, p, nil
}

// LabDone отмечает лабу сделанной. Нет лабы или она уже сделана — domain.ErrNotFound.
func (s *Net) LabDone(ctx context.Context, id int64) (domain.NetProgress, error) {
	if id <= 0 {
		return domain.NetProgress{}, fmt.Errorf("lab id %d: %w", id, domain.ErrInvalidInput)
	}
	if err := s.repo.MarkLabDone(ctx, id, s.clock().UTC()); err != nil {
		return domain.NetProgress{}, fmt.Errorf("mark lab done: %w", err)
	}
	return s.Progress(ctx)
}

// Progress считает текущий прогресс; без цели — domain.ErrNoGoal.
func (s *Net) Progress(ctx context.Context) (domain.NetProgress, error) {
	g, err := s.goal(ctx)
	if err != nil {
		return domain.NetProgress{}, err
	}
	return s.progressFor(ctx, g)
}

// Reset стирает цель, отметки модулей и лабы.
func (s *Net) Reset(ctx context.Context) error {
	if err := s.repo.ResetNet(ctx); err != nil {
		return fmt.Errorf("reset netacad: %w", err)
	}
	return nil
}

// BuildCheckin решает, есть ли что сказать в слоте. false — слать нечего: нет цели, всё сделано,
// полуденный слот без просрочки или дата слота не сегодняшняя.
func (s *Net) BuildCheckin(ctx context.Context, slot domain.CheckinSlot) (domain.NetCheckin, bool, error) {
	p, err := s.Progress(ctx)
	if err != nil {
		if errors.Is(err, domain.ErrNoGoal) {
			return domain.NetCheckin{}, false, nil
		}
		return domain.NetCheckin{}, false, err
	}
	if !p.Today.Equal(slot.Date) || p.AllDone || (slot.Kind == domain.CheckinNoon && !p.Overdue) {
		return domain.NetCheckin{}, false, nil
	}
	return domain.NetCheckin{Slot: slot, Progress: p}, true, nil
}

func (s *Net) goal(ctx context.Context) (domain.NetGoal, error) {
	g, err := s.repo.GetNetGoal(ctx)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.NetGoal{}, fmt.Errorf("get goal: %w", domain.ErrNoGoal)
		}
		return domain.NetGoal{}, fmt.Errorf("get goal: %w", err)
	}
	return g, nil
}

func (s *Net) progressFor(ctx context.Context, g domain.NetGoal) (domain.NetProgress, error) {
	mods, err := s.repo.ListModules(ctx)
	if err != nil {
		return domain.NetProgress{}, fmt.Errorf("list modules: %w", err)
	}
	labs, err := s.repo.ListLabs(ctx)
	if err != nil {
		return domain.NetProgress{}, fmt.Errorf("list labs: %w", err)
	}
	return ComputeNet(g, mods, labs, s.clock(), s.loc), nil
}
