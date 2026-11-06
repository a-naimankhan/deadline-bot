package scheduler

import (
	"context"
	"log/slog"
	"time"

	"deadline-bot/internal/domain"
	"deadline-bot/internal/logger"
)

// checkinMaxLate — сколько слот сводки остаётся открытым после своего часа.
// 21:00 → до полуночи, 12:00 → до 15:00. Пропущенный за это время слот не догоняем.
const checkinMaxLate = 3 * time.Hour

type CheckinStore interface {
	ClaimCheckin(ctx context.Context, slot domain.CheckinSlot, now time.Time) (bool, error)
	MarkCheckinSent(ctx context.Context, slot domain.CheckinSlot, at time.Time) error
}

type CheckinService interface {
	BuildCheckin(ctx context.Context, slot domain.CheckinSlot) (domain.NetCheckin, bool, error)
}

type CheckinNotifier interface {
	SendCheckin(ctx context.Context, c domain.NetCheckin) error
}

// Checkins раз в tick отправляет ежедневные сводки NetAcad: вечером всегда, в обед — только после срока.
// Слот берётся в работу в БД (аренда), поэтому рестарт и повторные тики не дают дублей —
// кроме сбоя MarkCheckinSent после отправки (at-least-once, как у напоминаний).
type Checkins struct {
	store       CheckinStore
	svc         CheckinService
	notifier    CheckinNotifier
	loc         *time.Location
	noonHour    int
	eveningHour int
	tick        time.Duration
	clock       func() time.Time
	log         *slog.Logger
}

func NewCheckins(store CheckinStore, svc CheckinService, n CheckinNotifier, loc *time.Location,
	noonHour, eveningHour int, tick time.Duration, clock func() time.Time) *Checkins {
	return &Checkins{
		store:       store,
		svc:         svc,
		notifier:    n,
		loc:         loc,
		noonHour:    noonHour,
		eveningHour: eveningHour,
		tick:        tick,
		clock:       clock,
		log:         logger.Get(),
	}
}

// Run блокируется до отмены ctx и возвращает nil. Первый проход — сразу.
func (c *Checkins) Run(ctx context.Context) error {
	ticker := time.NewTicker(c.tick)
	defer ticker.Stop()
	for {
		c.runOnce(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (c *Checkins) runOnce(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	now := c.clock()
	for _, slot := range dueSlots(now, c.loc, c.noonHour, c.eveningHour) {
		log := c.log.With("date", slot.Date.Format("2006-01-02"), "slot", slot.Kind)
		// Сначала собираем сводку, потом берём слот: цель, заданная в 21:30, всё равно получит вечернюю сводку.
		ci, ok, err := c.svc.BuildCheckin(ctx, slot)
		if err != nil {
			log.Error("build checkin", "err", err)
			continue
		}
		if !ok {
			log.Debug("checkin skipped")
			continue
		}
		claimed, err := c.store.ClaimCheckin(ctx, slot, now)
		if err != nil {
			log.Error("claim checkin", "err", err)
			continue
		}
		if !claimed {
			continue // уже отправлено или отправляется
		}
		if err := c.notifier.SendCheckin(ctx, ci); err != nil {
			log.Error("send checkin", "err", err) // аренда истечёт, следующий тик в окне повторит
			continue
		}
		// Отправленное успеваем пометить и при shutdown, как у напоминаний.
		mctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), markSentTimeout)
		err = c.store.MarkCheckinSent(mctx, slot, c.clock())
		cancel()
		if err != nil {
			// Отправили, но не пометили — возможен дубль после аренды (at-least-once).
			log.Error("mark checkin sent", "err", err)
			continue
		}
		log.Info("checkin sent")
	}
}

// dueSlots — слоты, открытые в момент now: [hour:00, hour:00+checkinMaxLate) по loc, в пределах той же даты.
// Обед раньше вечера. Нужен ли обеденный слот (только после срока), решает сервис.
// Дата — полночь UTC календарного дня (та же формула, что service.LocalDate; scheduler не импортирует service).
func dueSlots(now time.Time, loc *time.Location, noonHour, eveningHour int) []domain.CheckinSlot {
	local := now.In(loc)
	y, m, d := local.Date()
	date := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	var out []domain.CheckinSlot
	for _, s := range []struct {
		kind domain.CheckinKind
		hour int
	}{{domain.CheckinNoon, noonHour}, {domain.CheckinEvening, eveningHour}} {
		at := time.Date(y, m, d, s.hour, 0, 0, 0, loc)
		if !local.Before(at) && local.Before(at.Add(checkinMaxLate)) {
			out = append(out, domain.CheckinSlot{Date: date, Kind: s.kind})
		}
	}
	return out
}
