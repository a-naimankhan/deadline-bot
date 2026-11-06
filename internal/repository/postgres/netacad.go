package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"deadline-bot/internal/domain"
)

const netGoalColumns = `total_modules, start_date, end_date, created_at, updated_at`

// dateOnly — календарная дата (DATE) как полночь UTC того же дня.
// Не .UTC(): у полуночи по Алматы .UTC() дал бы предыдущий день.
func dateOnly(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// scanGoal читает цель; даты (DATE) — полночь UTC того же дня, времена — в UTC.
func scanGoal(row pgx.Row) (domain.NetGoal, error) {
	var g domain.NetGoal
	err := row.Scan(&g.TotalModules, &g.StartDate, &g.EndDate, &g.CreatedAt, &g.UpdatedAt)
	if err != nil {
		return domain.NetGoal{}, err
	}
	g.StartDate = dateOnly(g.StartDate)
	g.EndDate = dateOnly(g.EndDate)
	g.CreatedAt = g.CreatedAt.UTC()
	g.UpdatedAt = g.UpdatedAt.UTC()
	return g, nil
}

func scanModule(row pgx.CollectableRow) (domain.Module, error) {
	var m domain.Module
	var status string
	if err := row.Scan(&m.Num, &status, &m.DoneAt, &m.UpdatedAt); err != nil {
		return domain.Module{}, err
	}
	m.Status = domain.ModuleStatus(status)
	m.UpdatedAt = m.UpdatedAt.UTC()
	if m.DoneAt != nil {
		u := m.DoneAt.UTC()
		m.DoneAt = &u
	}
	return m, nil
}

func scanLab(row pgx.Row) (domain.Lab, error) {
	var l domain.Lab
	if err := row.Scan(&l.ID, &l.Name, &l.CreatedAt, &l.DoneAt); err != nil {
		return domain.Lab{}, err
	}
	l.CreatedAt = l.CreatedAt.UTC()
	if l.DoneAt != nil {
		u := l.DoneAt.UTC()
		l.DoneAt = &u
	}
	return l, nil
}

// GetNetGoal возвращает цель или domain.ErrNotFound, если её нет.
func (r *Repo) GetNetGoal(ctx context.Context) (domain.NetGoal, error) {
	g, err := scanGoal(r.db.QueryRow(ctx,
		`SELECT `+netGoalColumns+` FROM net_goal WHERE id = 1`))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.NetGoal{}, fmt.Errorf("netacad goal: %w", domain.ErrNotFound)
	}
	if err != nil {
		return domain.NetGoal{}, fmt.Errorf("get netacad goal: %w", err)
	}
	return g, nil
}

// UpsertNetGoal создаёт цель или обновляет total и end; start_date у существующей цели не меняется.
// StartDate/EndDate — календарные даты (service.LocalDate, полночь UTC): pgx пишет DATE по их году-месяцу-дню.
func (r *Repo) UpsertNetGoal(ctx context.Context, g domain.NetGoal, at time.Time) (domain.NetGoal, error) {
	res, err := scanGoal(r.db.QueryRow(ctx, `
		INSERT INTO net_goal (id, total_modules, start_date, end_date, created_at, updated_at)
		VALUES (1, $1, $2, $3, $4, $4)
		ON CONFLICT (id) DO UPDATE SET
			total_modules = EXCLUDED.total_modules,
			end_date = EXCLUDED.end_date,
			updated_at = EXCLUDED.updated_at
		RETURNING `+netGoalColumns,
		g.TotalModules, g.StartDate, g.EndDate, at.UTC()))
	if err != nil {
		return domain.NetGoal{}, fmt.Errorf("upsert netacad goal: %w", err)
	}
	return res, nil
}

// ListModules возвращает все отметки модулей, по номеру.
func (r *Repo) ListModules(ctx context.Context) ([]domain.Module, error) {
	rows, err := r.db.Query(ctx,
		`SELECT num, status, done_at, updated_at FROM net_modules ORDER BY num`)
	if err != nil {
		return nil, fmt.Errorf("list modules: %w", err)
	}
	mods, err := pgx.CollectRows(rows, scanModule)
	if err != nil {
		return nil, fmt.Errorf("scan modules: %w", err)
	}
	return mods, nil
}

// SetModules ставит статус модулям from..to. done_at: у засчитываемого статуса сохраняется прежний
// (апгрейд прочёл→закрыл не двигает дату), у «прошёлся» — NULL.
func (r *Repo) SetModules(ctx context.Context, from, to int, st domain.ModuleStatus, at time.Time) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO net_modules (num, status, done_at, updated_at)
		SELECT n, $3, CASE WHEN $4::boolean THEN $5::timestamptz END, $5
		FROM generate_series($1::int, $2::int) AS n
		ON CONFLICT (num) DO UPDATE SET
			status = EXCLUDED.status,
			done_at = CASE WHEN $4::boolean THEN COALESCE(net_modules.done_at, EXCLUDED.done_at) END,
			updated_at = EXCLUDED.updated_at`,
		from, to, string(st), st.Counts(), at.UTC())
	if err != nil {
		return fmt.Errorf("set modules %d-%d: %w", from, to, err)
	}
	return nil
}

// AddLab добавляет лабу. Имя в текст ошибки не попадает.
func (r *Repo) AddLab(ctx context.Context, name string, at time.Time) (domain.Lab, error) {
	l, err := scanLab(r.db.QueryRow(ctx, `
		INSERT INTO net_labs (name, created_at) VALUES ($1, $2)
		RETURNING id, name, created_at, done_at`, name, at.UTC()))
	if err != nil {
		return domain.Lab{}, fmt.Errorf("add lab: %w", err)
	}
	return l, nil
}

// ListLabs возвращает все лабы, по id.
func (r *Repo) ListLabs(ctx context.Context) ([]domain.Lab, error) {
	rows, err := r.db.Query(ctx,
		`SELECT id, name, created_at, done_at FROM net_labs ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("list labs: %w", err)
	}
	labs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Lab, error) {
		return scanLab(row)
	})
	if err != nil {
		return nil, fmt.Errorf("scan labs: %w", err)
	}
	return labs, nil
}

// MarkLabDone ставит done_at. Если лабы нет или она уже сделана, возвращает domain.ErrNotFound.
func (r *Repo) MarkLabDone(ctx context.Context, id int64, at time.Time) error {
	tag, err := r.db.Exec(ctx,
		`UPDATE net_labs SET done_at = $2 WHERE id = $1 AND done_at IS NULL`, id, at.UTC())
	if err != nil {
		return fmt.Errorf("mark lab %d done: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("lab %d: %w", id, domain.ErrNotFound)
	}
	return nil
}

// ResetNet стирает лабы, модули и цель в одной транзакции. net_checkins не трогает.
func (r *Repo) ResetNet(ctx context.Context) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // после Commit это no-op

	if _, err := tx.Exec(ctx, `DELETE FROM net_labs`); err != nil {
		return fmt.Errorf("reset labs: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM net_modules`); err != nil {
		return fmt.Errorf("reset modules: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM net_goal`); err != nil {
		return fmt.Errorf("reset goal: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}
