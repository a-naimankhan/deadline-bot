package telegram

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"deadline-bot/internal/domain"
)

// labNotFoundError — «лабы нет» с её id; для errors.Is это domain.ErrNotFound.
type labNotFoundError struct{ id int64 }

func (e labNotFoundError) Error() string { return fmt.Sprintf("lab %d not found", e.id) }
func (e labNotFoundError) Unwrap() error { return domain.ErrNotFound }

// resetTTL — сколько живёт кнопка «Да, стереть». Без состояния: старая кнопка
// не сможет стереть цель, поставленную позже.
const resetTTL = 10 * time.Minute

var errResetExpired = invalid("кнопка устарела — набери /netreset ещё раз")

// maxListedLabs — сколько открытых лаб показываем в сводке.
const maxListedLabs = 5

func (b *Bot) cmdNetGoal(ctx context.Context, args string) (string, int64, error) {
	total, end, err := ParseNetGoal(args, b.clock(), b.loc)
	if err != nil {
		return "", 0, err
	}
	p, created, err := b.net.SetGoal(ctx, total, end)
	if err != nil {
		return "", int64(total), err
	}
	if !created {
		return fmt.Sprintf("🎯 Цель обновлена: %d %s до %s. Отметки модулей и лабы на месте.\n\n%s",
			p.Total, plural(p.Total, "модуль", "модуля", "модулей"), fmtDate(p.EndDate), netSummaryText(p)), int64(total), nil
	}
	return fmt.Sprintf("🎯 Цель NetAcad: %d %s до %s — %d дн., ≈%s модуля в день.\n"+
		"Засчитываются только «прочёл» и «закрыл».\n"+
		"Уже пройденные модули отметь сегодня, например /mod 1-5 закрыл — это стартовая точка, план считается с завтра.\n"+
		"Лабы добавляй по мере появления: /lab <название>.",
		p.Total, plural(p.Total, "модуль", "модуля", "модулей"), fmtDate(p.EndDate), p.PlanDays, fmtPerDay(p.PerDay)), int64(total), nil
}

func (b *Bot) cmdMod(ctx context.Context, args string) (string, int64, error) {
	from, to, st, err := ParseMod(args)
	if err != nil {
		return "", 0, err
	}
	p, err := b.net.SetModules(ctx, from, to, st)
	if err != nil {
		return "", int64(from), err
	}
	return modStatusLine(from, to, st) + "\n" + shortProgress(p), int64(from), nil
}

func (b *Bot) cmdLab(ctx context.Context, args string) (string, int64, error) {
	name, err := ParseLabName(args)
	if err != nil {
		return "", 0, err
	}
	lab, p, err := b.net.AddLab(ctx, name)
	if err != nil {
		return "", 0, err
	}
	return fmt.Sprintf("🧪 Лаба #%d добавлена. Открытых лаб: %d. Сделал — /labdone %d", lab.ID, p.LabsOpen, lab.ID), lab.ID, nil
}

func (b *Bot) cmdLabDone(ctx context.Context, args string) (string, int64, error) {
	id, err := ParseLabID(args)
	if err != nil {
		return "", 0, err
	}
	p, err := b.net.LabDone(ctx, id)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			err = labNotFoundError{id: id}
		}
		return "", id, err
	}
	reply := fmt.Sprintf("✅ Лаба #%d сделана. Осталось лаб: %d.", id, p.LabsOpen)
	if p.AllDone {
		reply += "\nВсё по NetAcad закрыто 🎉"
	}
	return reply, id, nil
}

func (b *Bot) cmdNet(ctx context.Context) (string, models.ReplyMarkup, error) {
	p, err := b.net.Progress(ctx)
	if err != nil {
		return "", nil, err
	}
	reply := "📚 NetAcad\n" + netSummaryText(p) + netQuestion(p)
	if p.NextModule == 0 {
		return reply, nil, nil
	}
	return reply, netKeyboard(p.NextModule, false), nil
}

func (b *Bot) cmdNetReset() (string, models.ReplyMarkup) {
	ts := strconv.FormatInt(b.clock().Unix(), 10)
	return "⚠️ Стереть всё по NetAcad — цель, отметки модулей и лабы? Это не отменить.",
		&models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{
			{Text: "Да, стереть", CallbackData: cbNetReset + ":" + ts},
			{Text: "Отмена", CallbackData: cbNetResetCancel + ":" + ts},
		}}}
}

// runNetCallback выполняет кнопки NetAcad. Для модулей id — номер модуля, для стирания — unix-время вопроса.
func (b *Bot) runNetCallback(ctx context.Context, action string, id int64) (short, status string, err error) {
	switch action {
	case actionNetClosed, actionNetRead, actionNetSkim:
		st := map[string]domain.ModuleStatus{
			actionNetClosed: domain.ModuleClosed,
			actionNetRead:   domain.ModuleRead,
			actionNetSkim:   domain.ModuleSkimmed,
		}[action]
		p, err := b.net.SetModules(ctx, int(id), int(id), st)
		if err != nil {
			return "", "", err
		}
		return "Записал ✅", modStatusLine(int(id), int(id), st) + "\n" + shortProgress(p), nil
	case actionNetNone:
		p, err := b.net.Progress(ctx)
		if err != nil {
			return "", "", err
		}
		return "Записал", nothingStatus(p), nil
	case actionNetReset:
		age := b.clock().Unix() - id
		if age < -60 || age > int64(resetTTL/time.Second) {
			return "", "", errResetExpired
		}
		if err := b.net.Reset(ctx); err != nil {
			return "", "", err
		}
		return "Стёрто", "🗑 NetAcad стёрт: цель, модули и лабы. Новая цель: /netgoal 28 ДД.ММ", nil
	default: // actionNetResetCancel
		return "Отменено", "✖️ Отменено", nil
	}
}

// netSummaryText — общая часть /net, обновлённой цели и ежедневных сводок.
func netSummaryText(p domain.NetProgress) string {
	var lines []string
	modules := plural(p.Total, "модуль", "модуля", "модулей")
	if p.Overdue {
		lines = append(lines, fmt.Sprintf("Цель: %d %s, срок был %s — просрочено на %d дн.",
			p.Total, modules, fmtDate(p.EndDate), daysBetween(p.EndDate, p.Today)))
	} else {
		lines = append(lines, fmt.Sprintf("Цель: %d %s до %s — осталось %d дн.", p.Total, modules, fmtDate(p.EndDate), p.DaysLeft))
	}

	done := fmt.Sprintf("Готово: %d из %d", p.Done, p.Total)
	var got []string
	if p.Closed > 0 {
		got = append(got, fmt.Sprintf("закрыл %d", p.Closed))
	}
	if p.Read > 0 {
		got = append(got, fmt.Sprintf("прочёл %d", p.Read))
	}
	if len(got) > 0 {
		done += " — " + strings.Join(got, " · ")
	}
	lines = append(lines, done)

	var rest []string
	if p.Skimmed > 0 {
		rest = append(rest, fmt.Sprintf("прошёлся %d", p.Skimmed))
	}
	if p.NotStarted > 0 {
		rest = append(rest, fmt.Sprintf("не начато %d", p.NotStarted))
	}
	if len(rest) > 0 {
		lines = append(lines, "Ещё: "+strings.Join(rest, " · "))
	}

	if !p.Overdue {
		switch {
		case p.DayIndex == 0:
			lines = append(lines, fmt.Sprintf("План стартует завтра: ≈%s модуля в день.", fmtPerDay(p.PerDay)))
		case p.LeftToday > 0:
			lines = append(lines, fmt.Sprintf("План на сегодня: дойти до %d — ещё %d", p.TargetToday, p.LeftToday))
		default:
			lines = append(lines, "План на сегодня выполнен ✅")
		}
		if p.Debt > 0 {
			lines = append(lines, fmt.Sprintf("Долг: %d %s ⚠️", p.Debt, plural(p.Debt, "модуль", "модуля", "модулей")))
		} else {
			lines = append(lines, "Долг: нет")
		}
	}

	switch {
	case p.LabsTotal == 0:
		lines = append(lines, "Лабы: пока не добавлены (/lab <название>)")
	case p.LabsOpen == 0:
		lines = append(lines, fmt.Sprintf("Лабы: все %d сделаны ✅", p.LabsTotal))
	default:
		l := fmt.Sprintf("Лабы: осталось %d из %d", p.LabsOpen, p.LabsTotal)
		if pace := labPace(p.LabsOpen, p.DaysLeft); !p.Overdue && pace != "" {
			l += " (" + pace + ")"
		}
		lines = append(lines, l)
	}
	for i, lab := range p.OpenLabs {
		if i == maxListedLabs {
			lines = append(lines, fmt.Sprintf("  …и ещё %d", len(p.OpenLabs)-maxListedLabs))
			break
		}
		lines = append(lines, fmt.Sprintf("  #%d %s", lab.ID, lab.Name))
	}
	return strings.Join(lines, "\n")
}

// netQuestion — вопрос в конце сводки; "" — спрашивать нечего.
func netQuestion(p domain.NetProgress) string {
	switch {
	case p.NextModule > 0:
		return fmt.Sprintf("\n\nМодуль %d — что с ним?", p.NextModule)
	case p.LabsOpen > 0:
		return "\n\nМодули добиты 💪 Остались лабы: /labdone <id>"
	}
	return ""
}

// checkinText — текст ежедневной сводки; выбор по приоритету: просрочено, день старта, «ноль», обычный.
func checkinText(c domain.NetCheckin) string {
	p := c.Progress
	body := netSummaryText(p)
	q := netQuestion(p)

	switch {
	case p.Overdue:
		var left []string
		if p.Remaining > 0 {
			left = append(left, fmt.Sprintf("%d %s", p.Remaining, plural(p.Remaining, "модуль", "модуля", "модулей")))
		}
		if p.LabsOpen > 0 {
			left = append(left, fmt.Sprintf("%d %s", p.LabsOpen, plural(p.LabsOpen, "лаба", "лабы", "лаб")))
		}
		head := fmt.Sprintf("⛔ СРОК NetAcad ПРОШЁЛ (%s)!", p.EndDate.Format("02.01"))
		if len(left) > 0 {
			head += " Осталось " + strings.Join(left, " и ") + "."
		}
		return head + "\n" + body +
			fmt.Sprintf("\nДобивай по модулю, пока не закончишь. Или честно поставь новый срок: /netgoal %d ДД.ММ", p.Total) + q
	case p.DayIndex == 0:
		return fmt.Sprintf("📚 NetAcad — день старта, %s. План считается с завтра.\n%s%s", fmtDate(p.Today), body, q)
	case p.DoneToday == 0 && p.LabsDoneToday == 0:
		warn := "Не добьёшь сегодня — завтра это долг."
		if p.Debt > 0 {
			warn = "Долг сам себя не закроет."
		}
		s := fmt.Sprintf("😤 NetAcad, %s: за сегодня ноль.\n"+
			"Ни одного модуля «прочёл» или «закрыл». %s\n%s", fmtDate(p.Today), warn, body)
		if p.NextModule > 0 {
			s += fmt.Sprintf("\nЕщё не поздно: открой модуль %d прямо сейчас.", p.NextModule)
		}
		return s + q
	}

	var today string
	switch {
	case p.DoneToday == 0:
		today = fmt.Sprintf("Сегодня: лаб сделано %d ✅", p.LabsDoneToday)
	case p.LabsDoneToday > 0:
		today = fmt.Sprintf("Сегодня засчитано: %d %s ✅ (и лаб: %d)",
			p.DoneToday, plural(p.DoneToday, "модуль", "модуля", "модулей"), p.LabsDoneToday)
	default:
		today = fmt.Sprintf("Сегодня засчитано: %d %s ✅", p.DoneToday, plural(p.DoneToday, "модуль", "модуля", "модулей"))
	}
	verdict := "Так держать. Завтра — следующий."
	if p.LeftToday > 0 {
		verdict = fmt.Sprintf("До плана не хватает %d — добей сегодня, иначе завтра это долг.", p.LeftToday)
	}
	return fmt.Sprintf("📚 NetAcad — итог дня, %s\n%s\n%s\n%s%s", fmtDate(p.Today), today, body, verdict, q)
}

// shortProgress — одна строка прогресса после отметки модуля.
func shortProgress(p domain.NetProgress) string {
	if p.Overdue {
		return fmt.Sprintf("Срок прошёл: осталось %d из %d.", p.Remaining, p.Total)
	}
	s := fmt.Sprintf("Готово %d/%d · долг %d", p.Done, p.Total, p.Debt)
	if p.DayIndex > 0 && p.LeftToday > 0 {
		s += fmt.Sprintf(" · сегодня ещё %d", p.LeftToday)
	}
	return s
}

// modStatusLine — «✅ Модули 1–5: прочёл.» и т.п.
func modStatusLine(from, to int, st domain.ModuleStatus) string {
	what := fmt.Sprintf("Модуль %d", from)
	if to != from {
		what = fmt.Sprintf("Модули %d–%d", from, to)
	}
	switch st {
	case domain.ModuleSkimmed:
		return fmt.Sprintf("👀 %s: прошёлся — в план не идёт, дочитай.", what)
	case domain.ModuleRead:
		return fmt.Sprintf("✅ %s: прочёл.", what)
	default:
		return fmt.Sprintf("✅ %s: закрыл.", what)
	}
}

// nothingStatus — строка после кнопки «Сегодня ничего» (в БД ничего не пишется).
func nothingStatus(p domain.NetProgress) string {
	switch {
	case p.Overdue:
		return fmt.Sprintf("😤 Записал. Срок прошёл, осталось %d из %d — спрошу снова в следующей сводке.", p.Remaining, p.Total)
	case p.DayIndex == 0:
		// В день старта отмеченное — это база, а не прогресс.
		return "Записал. План стартует завтра."
	case p.DoneToday > 0:
		return fmt.Sprintf("Записал. Хотя сегодня уже засчитано %d — завтра продолжай.", p.DoneToday)
	case p.LeftToday == 0:
		return "😤 Записал: сегодня ноль. Долга пока нет, но завтра продолжай."
	}
	return fmt.Sprintf("😤 Записал: сегодня ноль. К утру долг будет %d %s.", p.LeftToday, plural(p.LeftToday, "модуль", "модуля", "модулей"))
}

// netKeyboard — кнопки статуса для модуля; «Сегодня ничего» — в сводках (21:00 и 12:00), не в /net.
func netKeyboard(module int, withNothing bool) *models.InlineKeyboardMarkup {
	data := func(code string) string { return fmt.Sprintf("%s:%d:%s", cbNet, module, code) }
	rows := [][]models.InlineKeyboardButton{{
		{Text: "Закрыл", CallbackData: data(cbNetClosed)},
		{Text: "Прочёл", CallbackData: data(cbNetRead)},
		{Text: "Прошёлся", CallbackData: data(cbNetSkim)},
	}}
	if withNothing {
		rows = append(rows, []models.InlineKeyboardButton{{Text: "Сегодня ничего", CallbackData: data(cbNetNone)}})
	}
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

// labPace — темп по лабам: "" если считать нечего.
func labPace(open, daysLeft int) string {
	if open <= 0 || daysLeft <= 0 {
		return ""
	}
	if open >= daysLeft {
		return fmt.Sprintf("≈%d в день", (open+daysLeft-1)/daysLeft)
	}
	return fmt.Sprintf("≈1 раз в %d дн.", daysLeft/open)
}

// plural выбирает форму слова: 1 модуль, 2 модуля, 5 модулей.
func plural(n int, one, few, many string) string {
	if m := n % 100; m >= 11 && m <= 14 {
		return many
	}
	switch n % 10 {
	case 1:
		return one
	case 2, 3, 4:
		return few
	}
	return many
}

// fmtDate: «15.12 (вт)». Дата — полночь UTC, часовой пояс не применяем.
func fmtDate(d time.Time) string {
	return d.Format("02.01") + " (" + weekdays[d.Weekday()] + ")"
}

// fmtPerDay: 0.59 → «0,6».
func fmtPerDay(x float64) string {
	return strings.Replace(fmt.Sprintf("%.1f", x), ".", ",", 1)
}
