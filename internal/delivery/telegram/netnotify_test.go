package telegram

import (
	"context"
	"errors"
	"testing"
	"time"

	"deadline-bot/internal/domain"
)

func netCheckin(p domain.NetProgress) domain.NetCheckin {
	return domain.NetCheckin{
		Slot:     domain.CheckinSlot{Date: utcDay(2026, time.November, 6), Kind: domain.CheckinEvening},
		Progress: p,
	}
}

func TestSendCheckin(t *testing.T) {
	loc := almaty(t)
	now := netNow(t)
	ctx := context.Background()

	t.Run("buttons for next module", func(t *testing.T) {
		api := &fakeSender{}
		n := newNotifier(api, ownerID, loc, func() time.Time { return now })
		p := netProgressMid()
		p.NextModule = 13
		if err := n.SendCheckin(ctx, netCheckin(p)); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(api.sent) != 1 || api.sent[0].ChatID != ownerID {
			t.Fatalf("sent = %+v", api.sent)
		}
		if data := buttonData(t, api.sent[0].ReplyMarkup); data != "net:13:closed net:13:read net:13:skim net:13:none" {
			t.Errorf("buttons = %q", data)
		}
	})

	t.Run("no buttons without next module", func(t *testing.T) {
		api := &fakeSender{}
		n := newNotifier(api, ownerID, loc, func() time.Time { return now })
		p := netProgressMid()
		p.NextModule = 0
		if err := n.SendCheckin(ctx, netCheckin(p)); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(api.sent) != 1 || api.sent[0].ReplyMarkup != nil {
			t.Errorf("markup = %T, want nil", api.sent[0].ReplyMarkup)
		}
	})

	t.Run("send error is returned", func(t *testing.T) {
		boom := errors.New("boom")
		n := newNotifier(&fakeSender{sendErr: boom}, ownerID, loc, func() time.Time { return now })
		if err := n.SendCheckin(ctx, netCheckin(netProgressMid())); !errors.Is(err, boom) {
			t.Errorf("err = %v, want boom", err)
		}
	})

	t.Run("cancelled ctx sends nothing", func(t *testing.T) {
		api := &fakeSender{}
		n := newNotifier(api, ownerID, loc, func() time.Time { return now })
		// Первый вызов тратит единственный токен лимитера.
		if err := n.SendCheckin(ctx, netCheckin(netProgressMid())); err != nil {
			t.Fatalf("first send: %v", err)
		}
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		if err := n.SendCheckin(cctx, netCheckin(netProgressMid())); err == nil {
			t.Error("err = nil, want error for cancelled ctx")
		}
		if len(api.sent) != 1 {
			t.Errorf("sent = %d, want 1", len(api.sent))
		}
	})
}
