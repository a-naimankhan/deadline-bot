package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"deadline-bot/internal/domain"
)

const claimCheckinSQL = `
INSERT INTO net_checkins (local_date, slot, claimed_at)
VALUES ($1, $2, $3)
ON CONFLICT (local_date, slot) DO UPDATE SET claimed_at = EXCLUDED.claimed_at
WHERE net_checkins.sent_at IS NULL AND net_checkins.claimed_at < $4
RETURNING local_date`

// ClaimCheckin атомарно берёт слот в работу. false — слот уже отправлен или его держит другой воркер
// (аренда claimLease, как у напоминаний). slot.Date — календарная дата (полночь UTC), без .UTC().
func (r *Repo) ClaimCheckin(ctx context.Context, slot domain.CheckinSlot, now time.Time) (bool, error) {
	var d time.Time
	err := r.db.QueryRow(ctx, claimCheckinSQL,
		slot.Date, string(slot.Kind), now.UTC(), now.Add(-claimLease).UTC(),
	).Scan(&d)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("claim checkin: %w", err)
	}
	return true, nil
}

// MarkCheckinSent помечает слот отправленным. Если слота нет или он уже отмечен, возвращает domain.ErrNotFound.
func (r *Repo) MarkCheckinSent(ctx context.Context, slot domain.CheckinSlot, at time.Time) error {
	tag, err := r.db.Exec(ctx,
		`UPDATE net_checkins SET sent_at = $3 WHERE local_date = $1 AND slot = $2 AND sent_at IS NULL`,
		slot.Date, string(slot.Kind), at.UTC())
	if err != nil {
		return fmt.Errorf("mark checkin %s %s sent: %w", slot.Date.Format("2006-01-02"), slot.Kind, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("checkin %s %s: %w", slot.Date.Format("2006-01-02"), slot.Kind, domain.ErrNotFound)
	}
	return nil
}
