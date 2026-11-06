//go:build integration

package postgres

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"deadline-bot/internal/domain"
	"deadline-bot/migrations"
)

// netTestRepo поднимает репозиторий на TEST_DATABASE_URL и мигрирует базу.
// Если таблицы NetAcad непусты, тест пропускается: чужие данные не трогаем.
// Cleanup стирает цель, модули, лабы и тестовые check-in строки (дата 2000-01-01).
func netTestRepo(t *testing.T) *Repo {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()

	pool, err := NewPool(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := Migrate(ctx, pool, migrations.FS); err != nil {
		t.Fatal(err)
	}
	repo := New(pool)

	var busy bool
	err = pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM net_goal)
		OR EXISTS(SELECT 1 FROM net_modules) OR EXISTS(SELECT 1 FROM net_labs)`).Scan(&busy)
	if err != nil {
		t.Fatal(err)
	}
	if busy {
		t.Skip("netacad tables are not empty; refusing to touch real data")
	}

	t.Cleanup(func() {
		cctx := context.Background()
		if err := repo.ResetNet(cctx); err != nil {
			t.Errorf("cleanup ResetNet: %v", err)
		}
		if _, err := pool.Exec(cctx, `DELETE FROM net_checkins WHERE local_date < '2001-01-01'`); err != nil {
			t.Errorf("cleanup net_checkins: %v", err)
		}
	})
	return repo
}

func dateUTC(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func TestNetGoalUpsertKeepsStart(t *testing.T) {
	repo := netTestRepo(t)
	ctx := context.Background()

	if _, err := repo.GetNetGoal(ctx); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("GetNetGoal on empty table: expected ErrNotFound, got %v", err)
	}

	first, err := repo.UpsertNetGoal(ctx, domain.NetGoal{
		TotalModules: 28,
		StartDate:    dateUTC(2026, time.November, 6),
		EndDate:      dateUTC(2026, time.December, 15),
	}, time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	if first.TotalModules != 28 || !first.StartDate.Equal(dateUTC(2026, time.November, 6)) {
		t.Fatalf("first upsert result = %+v", first)
	}

	second, err := repo.UpsertNetGoal(ctx, domain.NetGoal{
		TotalModules: 30,
		StartDate:    dateUTC(2026, time.November, 20), // должна быть проигнорирована
		EndDate:      dateUTC(2026, time.December, 31),
	}, time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	if second.TotalModules != 30 {
		t.Errorf("TotalModules = %d, want 30", second.TotalModules)
	}
	if !second.EndDate.Equal(dateUTC(2026, time.December, 31)) {
		t.Errorf("EndDate = %v, want 2026-12-31", second.EndDate)
	}
	if !second.StartDate.Equal(dateUTC(2026, time.November, 6)) {
		t.Errorf("StartDate = %v, want 2026-11-06 (must not change on update)", second.StartDate)
	}

	got, err := repo.GetNetGoal(ctx)
	if err != nil {
		t.Fatalf("GetNetGoal: %v", err)
	}
	if got.TotalModules != 30 || !got.StartDate.Equal(dateUTC(2026, time.November, 6)) ||
		!got.EndDate.Equal(dateUTC(2026, time.December, 31)) {
		t.Errorf("GetNetGoal = %+v", got)
	}
}

func TestNetGoalCheckEndAfterStart(t *testing.T) {
	repo := netTestRepo(t)
	ctx := context.Background()

	day := dateUTC(2026, time.November, 6)
	_, err := repo.UpsertNetGoal(ctx, domain.NetGoal{TotalModules: 5, StartDate: day, EndDate: day},
		time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC))
	if err == nil {
		t.Fatal("expected CHECK violation for end_date == start_date")
	}
}

func TestNetModuleDoneAtSemantics(t *testing.T) {
	repo := netTestRepo(t)
	ctx := context.Background()

	base := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	t1 := base
	t2 := base.Add(1 * time.Hour)
	t3 := base.Add(2 * time.Hour)
	t4 := base.Add(3 * time.Hour)

	steps := []struct {
		from, to int
		st       domain.ModuleStatus
		at       time.Time
	}{
		{1, 3, domain.ModuleRead, t1},
		{2, 2, domain.ModuleClosed, t2},  // апгрейд: done_at остаётся t1
		{3, 3, domain.ModuleSkimmed, t3}, // прошёлся: done_at сбрасывается
		{3, 3, domain.ModuleRead, t4},    // снова засчитан: новый done_at
	}
	for _, s := range steps {
		if err := repo.SetModules(ctx, s.from, s.to, s.st, s.at); err != nil {
			t.Fatalf("SetModules(%d,%d,%s): %v", s.from, s.to, s.st, err)
		}
	}

	mods, err := repo.ListModules(ctx)
	if err != nil {
		t.Fatalf("ListModules: %v", err)
	}
	want := []struct {
		num    int
		status domain.ModuleStatus
		doneAt time.Time
	}{
		{1, domain.ModuleRead, t1},
		{2, domain.ModuleClosed, t1},
		{3, domain.ModuleRead, t4},
	}
	if len(mods) != len(want) {
		t.Fatalf("ListModules len = %d, want %d: %+v", len(mods), len(want), mods)
	}
	for i, w := range want {
		m := mods[i]
		if m.Num != w.num || m.Status != w.status {
			t.Errorf("module[%d] = num %d status %s, want num %d status %s", i, m.Num, m.Status, w.num, w.status)
		}
		if m.DoneAt == nil || !m.DoneAt.Equal(w.doneAt) {
			t.Errorf("module %d DoneAt = %v, want %v", m.Num, m.DoneAt, w.doneAt)
		}
	}
}

func TestNetLabs(t *testing.T) {
	repo := netTestRepo(t)
	ctx := context.Background()

	t1 := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	t3 := t1.Add(2 * time.Hour)

	a, err := repo.AddLab(ctx, "Packet Tracer 4.2.1", t1)
	if err != nil {
		t.Fatalf("AddLab A: %v", err)
	}
	b, err := repo.AddLab(ctx, "Subnetting lab", t2)
	if err != nil {
		t.Fatalf("AddLab B: %v", err)
	}
	if a.ID >= b.ID {
		t.Errorf("ids not ascending: a=%d b=%d", a.ID, b.ID)
	}

	if err := repo.MarkLabDone(ctx, a.ID, t3); err != nil {
		t.Fatalf("MarkLabDone(A): %v", err)
	}
	if err := repo.MarkLabDone(ctx, a.ID, t3); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("MarkLabDone(A) again: expected ErrNotFound, got %v", err)
	}
	if err := repo.MarkLabDone(ctx, 999999, t3); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("MarkLabDone(999999): expected ErrNotFound, got %v", err)
	}

	labs, err := repo.ListLabs(ctx)
	if err != nil {
		t.Fatalf("ListLabs: %v", err)
	}
	if len(labs) != 2 {
		t.Fatalf("ListLabs len = %d, want 2", len(labs))
	}
	if labs[0].ID != a.ID || labs[1].ID != b.ID {
		t.Errorf("ListLabs order = [%d %d], want [%d %d]", labs[0].ID, labs[1].ID, a.ID, b.ID)
	}
	if labs[0].Name != "Packet Tracer 4.2.1" || labs[1].Name != "Subnetting lab" {
		t.Errorf("names = %q, %q", labs[0].Name, labs[1].Name)
	}
	if !labs[0].IsDone() || labs[0].DoneAt == nil || !labs[0].DoneAt.Equal(t3) {
		t.Errorf("lab A DoneAt = %v, want %v", labs[0].DoneAt, t3)
	}
	if labs[1].IsDone() {
		t.Errorf("lab B must be open, DoneAt = %v", labs[1].DoneAt)
	}
}

func TestNetResetWipesEverything(t *testing.T) {
	repo := netTestRepo(t)
	ctx := context.Background()

	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	if _, err := repo.UpsertNetGoal(ctx, domain.NetGoal{
		TotalModules: 28,
		StartDate:    dateUTC(2026, time.November, 6),
		EndDate:      dateUTC(2026, time.December, 15),
	}, now); err != nil {
		t.Fatalf("UpsertNetGoal: %v", err)
	}
	if err := repo.SetModules(ctx, 1, 5, domain.ModuleClosed, now); err != nil {
		t.Fatalf("SetModules: %v", err)
	}
	if _, err := repo.AddLab(ctx, "lab", now); err != nil {
		t.Fatalf("AddLab: %v", err)
	}

	if err := repo.ResetNet(ctx); err != nil {
		t.Fatalf("ResetNet: %v", err)
	}

	if _, err := repo.GetNetGoal(ctx); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("GetNetGoal after reset: expected ErrNotFound, got %v", err)
	}
	mods, err := repo.ListModules(ctx)
	if err != nil {
		t.Fatalf("ListModules: %v", err)
	}
	if len(mods) != 0 {
		t.Errorf("modules after reset = %d, want 0", len(mods))
	}
	labs, err := repo.ListLabs(ctx)
	if err != nil {
		t.Fatalf("ListLabs: %v", err)
	}
	if len(labs) != 0 {
		t.Errorf("labs after reset = %d, want 0", len(labs))
	}
}

func TestNetCheckinClaimLease(t *testing.T) {
	repo := netTestRepo(t)
	ctx := context.Background()

	slot := domain.CheckinSlot{Date: dateUTC(2000, time.January, 1), Kind: domain.CheckinEvening}
	now := time.Date(2000, 1, 1, 21, 0, 0, 0, time.UTC)

	ok, err := repo.ClaimCheckin(ctx, slot, now)
	if err != nil || !ok {
		t.Fatalf("first claim = %v, %v; want true, nil", ok, err)
	}
	ok, err = repo.ClaimCheckin(ctx, slot, now)
	if err != nil || ok {
		t.Errorf("second claim inside lease = %v, %v; want false, nil", ok, err)
	}
	// Аренда (5 мин) истекла, слот не отправлен — берём снова.
	ok, err = repo.ClaimCheckin(ctx, slot, now.Add(6*time.Minute))
	if err != nil || !ok {
		t.Fatalf("claim after lease expiry = %v, %v; want true, nil", ok, err)
	}

	if err := repo.MarkCheckinSent(ctx, slot, now.Add(6*time.Minute)); err != nil {
		t.Fatalf("MarkCheckinSent: %v", err)
	}
	ok, err = repo.ClaimCheckin(ctx, slot, now.Add(20*time.Minute))
	if err != nil || ok {
		t.Errorf("claim after sent = %v, %v; want false, nil", ok, err)
	}
	if err := repo.MarkCheckinSent(ctx, slot, now.Add(20*time.Minute)); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("MarkCheckinSent twice: expected ErrNotFound, got %v", err)
	}
}
