package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v5"

	"deadline-bot/internal/domain"
)

func TestGetNetGoal(t *testing.T) {
	ctx := context.Background()

	t.Run("no row returns ErrNotFound", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatal(err)
		}
		defer mock.Close()

		repo := New(mock)
		mock.ExpectQuery("FROM net_goal").WillReturnError(pgx.ErrNoRows)

		_, err = repo.GetNetGoal(ctx)
		if !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("expected ErrNotFound, got %v", err)
		}

		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet expectations: %v", err)
		}
	})

	t.Run("db error is not ErrNotFound", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatal(err)
		}
		defer mock.Close()

		repo := New(mock)
		mock.ExpectQuery("FROM net_goal").WillReturnError(errors.New("boom"))

		_, err = repo.GetNetGoal(ctx)
		if err == nil {
			t.Fatal("expected error")
		}
		if errors.Is(err, domain.ErrNotFound) {
			t.Error("generic error should not be ErrNotFound")
		}

		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet expectations: %v", err)
		}
	})

	t.Run("ok normalises fields to UTC", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatal(err)
		}
		defer mock.Close()

		repo := New(mock)
		// Не UTC: сервер мог бы отдать время в любой зоне; времена — тем же моментом в UTC, даты — тем же днём.
		almaty := time.FixedZone("UTC+5", 5*60*60)
		start := time.Date(2026, 11, 6, 0, 0, 0, 0, almaty)
		end := time.Date(2026, 12, 15, 0, 0, 0, 0, almaty)
		created := time.Date(2026, 11, 6, 9, 30, 0, 0, almaty)
		updated := time.Date(2026, 11, 7, 10, 15, 0, 0, almaty)

		mock.ExpectQuery("FROM net_goal").WillReturnRows(
			pgxmock.NewRows([]string{"total_modules", "start_date", "end_date", "created_at", "updated_at"}).
				AddRow(28, start, end, created, updated),
		)

		g, err := repo.GetNetGoal(ctx)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if g.TotalModules != 28 {
			t.Errorf("TotalModules = %d, want 28", g.TotalModules)
		}
		checks := []struct {
			name string
			got  time.Time
			want time.Time
		}{
			// DATE — календарный день: тот же день в полночь UTC, а не тот же момент.
			{"StartDate", g.StartDate, time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)},
			{"EndDate", g.EndDate, time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)},
			{"CreatedAt", g.CreatedAt, created},
			{"UpdatedAt", g.UpdatedAt, updated},
		}
		for _, c := range checks {
			if !c.got.Equal(c.want) {
				t.Errorf("%s = %v, want instant %v", c.name, c.got, c.want)
			}
			if c.got.Location() != time.UTC {
				t.Errorf("%s location = %v, want UTC", c.name, c.got.Location())
			}
		}

		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet expectations: %v", err)
		}
	})
}

func TestSetModules(t *testing.T) {
	ctx := context.Background()

	t.Run("counting status passes counts=true", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatal(err)
		}
		defer mock.Close()

		repo := New(mock)
		at := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)

		mock.ExpectExec("INSERT INTO net_modules").
			WithArgs(1, 5, "closed", true, at.UTC()).
			WillReturnResult(pgxmock.NewResult("INSERT", 5))

		if err := repo.SetModules(ctx, 1, 5, domain.ModuleClosed, at); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet expectations: %v", err)
		}
	})

	t.Run("skimmed passes counts=false", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatal(err)
		}
		defer mock.Close()

		repo := New(mock)
		at := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)

		mock.ExpectExec("INSERT INTO net_modules").
			WithArgs(7, 7, "skimmed", false, at.UTC()).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))

		if err := repo.SetModules(ctx, 7, 7, domain.ModuleSkimmed, at); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet expectations: %v", err)
		}
	})
}

func TestMarkLabDone(t *testing.T) {
	ctx := context.Background()

	t.Run("zero rows returns ErrNotFound", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatal(err)
		}
		defer mock.Close()

		repo := New(mock)
		at := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)

		mock.ExpectExec("UPDATE net_labs SET done_at").
			WithArgs(int64(3), at.UTC()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))

		err = repo.MarkLabDone(ctx, 3, at)
		if !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("expected ErrNotFound, got %v", err)
		}

		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet expectations: %v", err)
		}
	})

	t.Run("db error is not ErrNotFound", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatal(err)
		}
		defer mock.Close()

		repo := New(mock)
		at := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)

		mock.ExpectExec("UPDATE net_labs SET done_at").
			WithArgs(int64(3), at.UTC()).
			WillReturnError(errors.New("boom"))

		err = repo.MarkLabDone(ctx, 3, at)
		if err == nil {
			t.Fatal("expected error")
		}
		if errors.Is(err, domain.ErrNotFound) {
			t.Error("generic error should not be ErrNotFound")
		}

		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet expectations: %v", err)
		}
	})
}

func TestResetNet(t *testing.T) {
	ctx := context.Background()

	t.Run("ok deletes labs, modules, goal in one tx", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatal(err)
		}
		defer mock.Close()

		repo := New(mock)

		mock.ExpectBegin()
		mock.ExpectExec("DELETE FROM net_labs").WillReturnResult(pgxmock.NewResult("DELETE", 2))
		mock.ExpectExec("DELETE FROM net_modules").WillReturnResult(pgxmock.NewResult("DELETE", 5))
		mock.ExpectExec("DELETE FROM net_goal").WillReturnResult(pgxmock.NewResult("DELETE", 1))
		mock.ExpectCommit()

		if err := repo.ResetNet(ctx); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet expectations: %v", err)
		}
	})

	t.Run("exec error rolls back", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatal(err)
		}
		defer mock.Close()

		repo := New(mock)

		mock.ExpectBegin()
		mock.ExpectExec("DELETE FROM net_labs").WillReturnError(errors.New("boom"))
		mock.ExpectRollback()

		if err := repo.ResetNet(ctx); err == nil {
			t.Fatal("expected error")
		}

		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet expectations: %v", err)
		}
	})
}

func TestClaimCheckin(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 6, 21, 0, 0, 0, time.UTC)
	slot := domain.CheckinSlot{Date: time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC), Kind: domain.CheckinEvening}

	t.Run("no row means not claimed", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatal(err)
		}
		defer mock.Close()

		repo := New(mock)
		mock.ExpectQuery("INSERT INTO net_checkins").
			WithArgs(slot.Date, "evening", now.UTC(), now.Add(-5*time.Minute).UTC()).
			WillReturnError(pgx.ErrNoRows)

		ok, err := repo.ClaimCheckin(ctx, slot, now)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if ok {
			t.Error("expected ok=false")
		}

		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet expectations: %v", err)
		}
	})

	t.Run("db error returns false and error", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatal(err)
		}
		defer mock.Close()

		repo := New(mock)
		mock.ExpectQuery("INSERT INTO net_checkins").
			WithArgs(slot.Date, "evening", now.UTC(), now.Add(-5*time.Minute).UTC()).
			WillReturnError(errors.New("boom"))

		ok, err := repo.ClaimCheckin(ctx, slot, now)
		if err == nil {
			t.Fatal("expected error")
		}
		if ok {
			t.Error("expected ok=false on error")
		}

		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet expectations: %v", err)
		}
	})

	t.Run("row returned means claimed", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatal(err)
		}
		defer mock.Close()

		repo := New(mock)
		mock.ExpectQuery("INSERT INTO net_checkins").
			WithArgs(slot.Date, "evening", now.UTC(), now.Add(-5*time.Minute).UTC()).
			WillReturnRows(pgxmock.NewRows([]string{"local_date"}).AddRow(slot.Date))

		ok, err := repo.ClaimCheckin(ctx, slot, now)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !ok {
			t.Error("expected ok=true")
		}

		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet expectations: %v", err)
		}
	})
}

func TestMarkCheckinSent(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 11, 6, 21, 0, 0, 0, time.UTC)
	slot := domain.CheckinSlot{Date: time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC), Kind: domain.CheckinEvening}

	t.Run("zero rows returns ErrNotFound", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatal(err)
		}
		defer mock.Close()

		repo := New(mock)
		mock.ExpectExec("UPDATE net_checkins SET sent_at").
			WithArgs(slot.Date, "evening", at.UTC()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))

		err = repo.MarkCheckinSent(ctx, slot, at)
		if !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("expected ErrNotFound, got %v", err)
		}

		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet expectations: %v", err)
		}
	})
}
