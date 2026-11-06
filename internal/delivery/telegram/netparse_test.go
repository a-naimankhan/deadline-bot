package telegram

import (
	"errors"
	"strings"
	"testing"
	"time"

	"deadline-bot/internal/domain"
)

// netNow — «сейчас» для разбора: 6 ноября 2026, 10:00 по Алматы.
func netNow(t *testing.T) time.Time {
	t.Helper()
	return time.Date(2026, time.November, 6, 10, 0, 0, 0, almaty(t))
}

func utcDay(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func TestParseNetGoal(t *testing.T) {
	loc := almaty(t)
	now := netNow(t)

	tests := []struct {
		name    string
		args    string
		total   int
		end     time.Time
		wantErr string // непусто — ожидаем ошибку, содержащую эту подстроку
	}{
		{name: "normal", args: "28 15.12", total: 28, end: utcDay(2026, time.December, 15)},
		{name: "with year", args: "28 15.12.2026", total: 28, end: utcDay(2026, time.December, 15)},
		{name: "extra spaces", args: "  28   15.12 ", total: 28, end: utcDay(2026, time.December, 15)},
		{name: "tomorrow is ok", args: "28 07.11", total: 28, end: utcDay(2026, time.November, 7)},
		{name: "today is too early", args: "28 06.11", wantErr: "не раньше завтра"},
		{name: "past date", args: "28 05.11", wantErr: "уже прошла"},
		{name: "time is rejected", args: "28 23:59", wantErr: "без времени"},
		{name: "date and time as 3 fields", args: "28 15.12 23:59", wantErr: "/netgoal"},
		{name: "zero modules", args: "0 15.12", wantErr: "от 1 до 200"},
		{name: "too many modules", args: "201 15.12", wantErr: "от 1 до 200"},
		{name: "not a number", args: "abc 15.12", wantErr: "от 1 до 200"},
		{name: "negative modules", args: "-3 15.12", wantErr: "от 1 до 200"},
		{name: "only one field", args: "28", wantErr: "/netgoal"},
		{name: "empty", args: "", wantErr: "/netgoal"},
		{name: "extra field", args: "28 15.12 x", wantErr: "/netgoal"},
		// Как у /add: 31.02 не парсится вовсе, а «такой даты нет» — только для 29.02 в невисокосный год.
		{name: "impossible day", args: "28 31.02", wantErr: "не понял дату"},
		{name: "no such date", args: "28 29.02", wantErr: "такой даты нет"},
		{name: "more than a year ahead", args: "28 15.12.2027", wantErr: "дальше чем через год"},
		{name: "360 days ahead is ok", args: "28 01.11.2027", total: 28, end: utcDay(2027, time.November, 1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			total, end, err := ParseNetGoal(tt.args, now, loc)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("ParseNetGoal(%q) = %d, %v; want error containing %q", tt.args, total, end, tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("error = %q, want it to contain %q", err.Error(), tt.wantErr)
				}
				if !errors.Is(err, domain.ErrInvalidInput) {
					t.Errorf("error %v must wrap domain.ErrInvalidInput", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseNetGoal(%q) error: %v", tt.args, err)
			}
			if total != tt.total || !end.Equal(tt.end) {
				t.Errorf("ParseNetGoal(%q) = %d, %v; want %d, %v", tt.args, total, end, tt.total, tt.end)
			}
		})
	}
}

func TestParseMod(t *testing.T) {
	tests := []struct {
		name    string
		args    string
		from    int
		to      int
		st      domain.ModuleStatus
		wantErr string
	}{
		{name: "single closed", args: "5 закрыл", from: 5, to: 5, st: domain.ModuleClosed},
		{name: "range read", args: "1-5 прочёл", from: 1, to: 5, st: domain.ModuleRead},
		{name: "en dash and ё", args: "1–5 прочел", from: 1, to: 5, st: domain.ModuleRead},
		{name: "em dash, upper case", args: "1—5 ПРОЧИТАЛ", from: 1, to: 5, st: domain.ModuleRead},
		{name: "skimmed with ё", args: "3 Прошёлся", from: 3, to: 3, st: domain.ModuleSkimmed},
		{name: "skimmed without ё", args: "3 прошелся", from: 3, to: 3, st: domain.ModuleSkimmed},
		{name: "skimmed short", args: "3 прошёл", from: 3, to: 3, st: domain.ModuleSkimmed},
		{name: "skimmed latin", args: "3 skim", from: 3, to: 3, st: domain.ModuleSkimmed},
		{name: "closed latin", args: "2 closed", from: 2, to: 2, st: domain.ModuleClosed},
		{name: "read latin", args: "2 read", from: 2, to: 2, st: domain.ModuleRead},
		{name: "reversed range", args: "5-1 закрыл", wantErr: "начало диапазона больше конца"},
		{name: "zero", args: "0 закрыл", wantErr: "с 1"},
		{name: "zero range start", args: "0-3 закрыл", wantErr: "с 1"},
		{name: "above max", args: "1-201 закрыл", wantErr: "больше 200"},
		{name: "letters", args: "x закрыл", wantErr: "не понял номер модуля"},
		{name: "two dashes", args: "1-2-3 закрыл", wantErr: "не понял номер модуля"},
		{name: "negative", args: "-3 закрыл", wantErr: "не понял номер модуля"},
		{name: "unknown status", args: "5 сделал", wantErr: "не понял статус"},
		{name: "only number", args: "5", wantErr: "/mod"},
		{name: "empty", args: "", wantErr: "/mod"},
		{name: "extra word", args: "5 закрыл лишнее", wantErr: "/mod"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			from, to, st, err := ParseMod(tt.args)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("ParseMod(%q) = %d, %d, %q; want error containing %q", tt.args, from, to, st, tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("error = %q, want it to contain %q", err.Error(), tt.wantErr)
				}
				if !errors.Is(err, domain.ErrInvalidInput) {
					t.Errorf("error %v must wrap domain.ErrInvalidInput", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseMod(%q) error: %v", tt.args, err)
			}
			if from != tt.from || to != tt.to || st != tt.st {
				t.Errorf("ParseMod(%q) = %d, %d, %q; want %d, %d, %q", tt.args, from, to, st, tt.from, tt.to, tt.st)
			}
		})
	}
}

func TestParseLabName(t *testing.T) {
	t.Run("empty is usage error", func(t *testing.T) {
		for _, in := range []string{"", "   "} {
			_, err := ParseLabName(in)
			if err == nil || !strings.Contains(err.Error(), "формат: /lab") {
				t.Errorf("ParseLabName(%q) error = %v, want usage", in, err)
			}
			if !errors.Is(err, domain.ErrInvalidInput) {
				t.Errorf("error %v must wrap domain.ErrInvalidInput", err)
			}
		}
	})

	t.Run("collapses spaces", func(t *testing.T) {
		got, err := ParseLabName("Packet  Tracer\n4.2.1")
		if err != nil || got != "Packet Tracer 4.2.1" {
			t.Errorf("ParseLabName = %q, %v; want %q", got, err, "Packet Tracer 4.2.1")
		}
	})

	t.Run("200 runes ok", func(t *testing.T) {
		name := strings.Repeat("я", domain.MaxLabName)
		got, err := ParseLabName(name)
		if err != nil || got != name {
			t.Errorf("ParseLabName(200 runes) error = %v", err)
		}
	})

	t.Run("201 runes is an error", func(t *testing.T) {
		_, err := ParseLabName(strings.Repeat("я", domain.MaxLabName+1))
		if err == nil || !strings.Contains(err.Error(), "длиннее 200") {
			t.Errorf("error = %v, want length error", err)
		}
		if !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("error %v must wrap domain.ErrInvalidInput", err)
		}
	})
}

func TestParseLabID(t *testing.T) {
	if id, err := ParseLabID("3"); err != nil || id != 3 {
		t.Errorf("ParseLabID(\"3\") = %d, %v; want 3", id, err)
	}
	for _, in := range []string{"0", "-1", "x", ""} {
		_, err := ParseLabID(in)
		if err == nil || !strings.Contains(err.Error(), "id лабы") {
			t.Errorf("ParseLabID(%q) error = %v, want id error", in, err)
			continue
		}
		if !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("error %v must wrap domain.ErrInvalidInput", err)
		}
	}
}
