package telegram

import (
	"strings"
	"testing"

	"deadline-bot/internal/domain"
)

// Тексты, которые не должны врать владельцу: база дня старта — не прогресс, «долг» — только при долге.
func TestNetWording(t *testing.T) {
	t.Run("nothing on setup day", func(t *testing.T) {
		got := nothingStatus(domain.NetProgress{DayIndex: 0, DoneToday: 5, Total: 28})
		if got != "Записал. План стартует завтра." {
			t.Errorf("nothingStatus = %q", got)
		}
	})

	t.Run("nothing when overdue does not promise 12:00", func(t *testing.T) {
		got := nothingStatus(domain.NetProgress{Overdue: true, Remaining: 3, Total: 28})
		if strings.Contains(got, "12:00") || !strings.Contains(got, "следующей сводке") {
			t.Errorf("nothingStatus = %q", got)
		}
	})

	tests := []struct {
		name    string
		debt    int
		want    string
		notWant string
	}{
		{"zero day without debt", 0, "завтра это долг", "Долг сам себя не закроет"},
		{"zero day with debt", 2, "Долг сам себя не закроет", "завтра это долг"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := netProgressMid()
			p.DoneToday, p.LabsDoneToday, p.Overdue = 0, 0, false
			p.Debt = tt.debt
			got := checkinText(domain.NetCheckin{Slot: domain.CheckinSlot{Kind: domain.CheckinEvening}, Progress: p})
			if !strings.Contains(got, tt.want) || strings.Contains(got, tt.notWant) {
				t.Errorf("checkinText =\n%s\nwant %q, not %q", got, tt.want, tt.notWant)
			}
		})
	}
}
