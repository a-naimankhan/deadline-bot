package telegram

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"deadline-bot/internal/domain"
	"deadline-bot/internal/service"
)

const (
	netGoalUsage = "формат: /netgoal <число модулей> ДД.ММ, например /netgoal 28 15.12"
	modUsage     = "формат: /mod 5 закрыл или /mod 1-5 прочёл (статусы: закрыл, прочёл, прошёлся)"
	labUsage     = "формат: /lab <название>, например /lab Packet Tracer 4.2.1"
)

// daysBetween — сколько календарных дней от a до b (обе — полночь UTC).
func daysBetween(a, b time.Time) int { return int(b.Sub(a) / (24 * time.Hour)) }

// ParseNetGoal разбирает «<число модулей> <ДД.ММ[.ГГГГ]>». Дата — без времени, не раньше завтра
// и не дальше года. Дату возвращает как полночь UTC (service.LocalDate).
func ParseNetGoal(args string, now time.Time, loc *time.Location) (int, time.Time, error) {
	f := strings.Fields(args)
	if len(f) != 2 {
		return 0, time.Time{}, invalid(netGoalUsage)
	}
	total, err := strconv.Atoi(f[0])
	if err != nil || total < 1 || total > domain.MaxModules {
		return 0, time.Time{}, invalid(fmt.Sprintf("число модулей — от 1 до %d, а не %q", domain.MaxModules, f[0]))
	}
	if strings.Contains(f[1], ":") {
		return 0, time.Time{}, invalid("только дата, без времени; " + netGoalUsage)
	}
	t, err := parseDateTime(f[1], now, loc, netGoalUsage)
	if err != nil {
		return 0, time.Time{}, err
	}
	end := service.LocalDate(t, loc)
	days := daysBetween(service.LocalDate(now, loc), end)
	if days < 1 {
		return 0, time.Time{}, invalid("срок — не раньше завтра")
	}
	if days > service.MaxGoalAheadDays {
		return 0, time.Time{}, invalid(fmt.Sprintf("дата %s дальше чем через год — проверь год", end.Format("02.01.2006")))
	}
	return total, end, nil
}

// Ключи — в нижнем регистре, «ё» заменена на «е».
var moduleStatusWords = map[string]domain.ModuleStatus{
	"закрыл": domain.ModuleClosed, "закрыт": domain.ModuleClosed, "closed": domain.ModuleClosed,
	"прочел": domain.ModuleRead, "прочитал": domain.ModuleRead, "read": domain.ModuleRead,
	"прошелся": domain.ModuleSkimmed, "прошел": domain.ModuleSkimmed, "skim": domain.ModuleSkimmed, "skimmed": domain.ModuleSkimmed,
}

var dashReplacer = strings.NewReplacer("–", "-", "—", "-")

// ParseMod разбирает «<n|a-b> <статус>».
func ParseMod(args string) (from, to int, st domain.ModuleStatus, err error) {
	f := strings.Fields(args)
	if len(f) != 2 {
		return 0, 0, "", invalid(modUsage)
	}
	a, b, isRange := strings.Cut(dashReplacer.Replace(f[0]), "-")
	badNum := invalid(fmt.Sprintf("не понял номер модуля %q; %s", f[0], modUsage))
	if from, err = strconv.Atoi(a); err != nil {
		return 0, 0, "", badNum
	}
	to = from
	if isRange {
		if to, err = strconv.Atoi(b); err != nil {
			return 0, 0, "", badNum
		}
	}
	if from < 1 {
		return 0, 0, "", invalid("модули считаются с 1")
	}
	if to < from {
		return 0, 0, "", invalid("начало диапазона больше конца")
	}
	if to > domain.MaxModules {
		return 0, 0, "", invalid(fmt.Sprintf("модулей не бывает больше %d", domain.MaxModules))
	}
	word := strings.ReplaceAll(strings.ToLower(f[1]), "ё", "е")
	st, ok := moduleStatusWords[word]
	if !ok {
		return 0, 0, "", invalid(fmt.Sprintf("не понял статус %q; %s", f[1], modUsage))
	}
	return from, to, st, nil
}

// ParseLabName схлопывает пробелы; пусто или длиннее MaxLabName рун — ошибка.
func ParseLabName(args string) (string, error) {
	name := strings.Join(strings.Fields(args), " ")
	if name == "" {
		return "", invalid(labUsage)
	}
	if utf8.RuneCountInString(name) > domain.MaxLabName {
		return "", invalid(fmt.Sprintf("название лабы длиннее %d символов", domain.MaxLabName))
	}
	return name, nil
}

// ParseLabID разбирает id лабы для /labdone.
func ParseLabID(s string) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || id <= 0 {
		return 0, invalid(fmt.Sprintf("id лабы — положительное число, а не %q; формат: /labdone <id>", s))
	}
	return id, nil
}
