package telegram

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"deadline-bot/internal/domain"
	"deadline-bot/internal/service"
)

// Импорт задания из PDF. Подпись к файлу — предмет («ФБИС») или «Предмет | Название».
// Текст файла достаёт внешний сервис pdf-parser; срок (и название, если его нет в подписи) ищем в этом тексте.
//
// Как и импорт из Teams, парсер строгий: срок — только после явного слова («Deadline», «Срок сдачи», «Due» …),
// голая дата в тексте сроком не считается. Не уверен — отказ с подсказкой, а не догадка.

const pdfUsage = "пришли PDF с подписью-предметом: «ФБИС» или «ФБИС | Лаба 3»"

const pdfDeadlineHint = "Понимаю строки вида «Deadline: 20.11.2026 23:59», «Срок сдачи: 20 ноября», «Due: 20 November».\n" +
	"Или добавь вручную: /add Предмет | Название | ДД.ММ ЧЧ:ММ"

const (
	// maxTelegramFile — больше getFile ботам не отдаёт.
	maxTelegramFile = 20 << 20
	// downloadTimeout — на скачивание файла из Telegram (сам разбор ограничен таймаутом клиента pdf-parser).
	downloadTimeout = 2 * time.Minute
	// minTitleLetters — строка с меньшим числом букв названием не считается («1», «—», номер страницы).
	minTitleLetters = 3
)

// PDFReader — внешний разбор PDF в текст. nil — импорт задания из PDF выключен.
type PDFReader interface {
	Text(ctx context.Context, pdf io.Reader) (domain.PDFText, error)
}

// fileSource отдаёт содержимое файла Telegram по file_id.
type fileSource interface {
	Open(ctx context.Context, fileID string) (io.ReadCloser, error)
}

// ---- разбор текста ----

// Слово, после которого идёт срок. Перед ним не должно быть буквы («просрок» — не «срок»),
// после — тоже (проверяется в коде: в RE2 нет \b для кириллицы).
var dueWordRe = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(срок\s+заканчивается|срок\s+сдачи|крайний\s+срок|срок|дедлайн|сдать\s+до|сдача\s+до|submission\s+deadline|deadline|due\s+date|due|submit\s+by)`)

// Между словом и датой: двоеточие или тире, служебные слова, день недели.
var dueFillerRe = regexp.MustCompile(`(?i)^[\s:\-–—]*(?:(?:is|on|by|until|till|до|не\s+позднее)\s+)*` +
	`(?:(?:monday|tuesday|wednesday|thursday|friday|saturday|sunday|` +
	`понедельник|вторник|среда|среду|четверг|пятница|пятницу|суббота|субботу|воскресенье)\s*,?\s*)?`)

var (
	isoDateRe = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})`)
	numDateRe = regexp.MustCompile(`^(\d{1,2})[./](\d{1,2})(?:[./](\d{4}|\d{2}))?`)
	ruDateRe  = regexp.MustCompile(`(?i)^(\d{1,2})\s+([а-яё]+)(?:\s+(\d{4}))?(?:\s*г(?:ода|\.)?)?`)
	enDayRe   = regexp.MustCompile(`(?i)^(\d{1,2})(?:st|nd|rd|th)?\s+(?:of\s+)?([a-z]+)\.?,?(?:\s+(\d{4}))?`)
	enMonRe   = regexp.MustCompile(`(?i)^([a-z]+)\.?\s+(\d{1,2})(?:st|nd|rd|th)?(?:,?\s+(\d{4}))?`)
	dueTimeRe = regexp.MustCompile(`(?i)^[\s,]*(?:(?:at|в|до|by)\s+)?(\d{1,2}):(\d{2})(?:\s*([ap])\.?m\b)?`)
)

var monthsEn = map[string]time.Month{
	"january": time.January, "jan": time.January, "february": time.February, "feb": time.February,
	"march": time.March, "mar": time.March, "april": time.April, "apr": time.April, "may": time.May,
	"june": time.June, "jun": time.June, "july": time.July, "jul": time.July,
	"august": time.August, "aug": time.August, "september": time.September, "sep": time.September,
	"sept": time.September, "october": time.October, "oct": time.October,
	"november": time.November, "nov": time.November, "december": time.December, "dec": time.December,
}

// pdfDue — найденный в тексте срок: в какой строке слово и в какой сама дата (обычно в той же).
type pdfDue struct {
	wordLine int
	dateLine int
	at       time.Time
}

// pdfDraft — результат parsePDF: что положить в черновик и о чём предупредить.
type pdfDraft struct {
	in        service.AddTaskInput
	autoTitle bool // название взято из первой строки файла, а не из подписи
	otherDues int  // сколько ещё разных сроков есть в файле
}

// parsePDFCaption: «ФБИС» → предмет; «ФБИС | Лаба 3» → предмет и название.
func parsePDFCaption(caption string) (subject, title string, err error) {
	parts := strings.Split(caption, "|")
	if len(parts) > 2 {
		return "", "", invalid(pdfUsage)
	}
	subject = normalizeSubject(strings.Join(strings.Fields(parts[0]), " "))
	if len(parts) == 2 {
		title = strings.Join(strings.Fields(parts[1]), " ")
		if title == "" {
			return "", "", invalid("после «|» должно быть название; " + pdfUsage)
		}
	}
	switch {
	case subject == "":
		return "", "", invalid("не вижу предмета; " + pdfUsage)
	case utf8.RuneCountInString(subject) > maxSubjectLen:
		return "", "", invalid(fmt.Sprintf("предмет длиннее %d символов; %s", maxSubjectLen, pdfUsage))
	case utf8.RuneCountInString(title) > maxTitleLen:
		return "", "", invalid(fmt.Sprintf("название длиннее %d символов", maxTitleLen))
	}
	return subject, title, nil
}

// parsePDF собирает задачу из текста PDF. subject и title — из подписи (title может быть пустым:
// тогда названием становится первая содержательная строка файла).
func parsePDF(subject, title string, pt domain.PDFText, now time.Time, loc *time.Location) (pdfDraft, error) {
	var lines []string
	for _, l := range strings.Split(pt.Text, "\n") {
		if l = strings.Join(strings.Fields(l), " "); l != "" {
			lines = append(lines, l)
		}
	}
	// scanNote — оговорка для сообщений об ошибке, когда текст мог прочитаться не весь.
	scanNote := ""
	if !pt.Complete {
		scanNote = "\nЧасть страниц в файле — сканы, а распознавание сейчас недоступно."
	}
	if len(lines) == 0 {
		return pdfDraft{}, invalid("в PDF нет текста, который я могу прочитать." + scanNote +
			"\nПришли текст задания из Teams, а файл — следом.")
	}

	dues := scanDeadlines(lines, now, loc)
	if len(dues) == 0 {
		return pdfDraft{}, invalid("не нашёл в PDF срок сдачи." + scanNote + "\n" + pdfDeadlineHint)
	}
	due := dues[0]
	switch {
	case !due.at.After(now):
		return pdfDraft{}, invalid(fmt.Sprintf("срок в PDF — %s — уже прошёл.\n%s", due.at.Format("02.01.2006 15:04"), pdfDeadlineHint))
	case due.at.Sub(now) > maxAhead:
		return pdfDraft{}, invalid(fmt.Sprintf("срок в PDF — %s — дальше чем через год, проверь файл.\n%s", due.at.Format("02.01.2006"), pdfDeadlineHint))
	}
	others := 0
	for _, d := range dues[1:] {
		if !d.at.Equal(due.at) {
			others++
		}
	}

	titleLine, autoTitle := -1, false
	if title == "" {
		for i, l := range lines {
			if i != due.wordLine && i != due.dateLine && countLetters(l) >= minTitleLetters {
				titleLine = i
				break
			}
		}
		if titleLine < 0 {
			return pdfDraft{}, invalid("не нашёл в PDF названия; укажи его в подписи: «ФБИС | Лаба 3»")
		}
		title, autoTitle = truncateRunes(lines[titleLine], maxTitleLen), true
	}

	details := make([]string, 0, len(lines))
	for i, l := range lines {
		if i != titleLine {
			details = append(details, l)
		}
	}
	return pdfDraft{
		in: service.AddTaskInput{
			Subject:  subject,
			Title:    title,
			Details:  truncateRunes(strings.Join(details, "\n"), maxDetailsLen),
			Deadline: due.at.UTC(),
		},
		autoTitle: autoTitle,
		otherDues: others,
	}, nil
}

// scanDeadlines находит все сроки в тексте по порядку. Несуществующие даты (31.02) пропускаются.
func scanDeadlines(lines []string, now time.Time, loc *time.Location) []pdfDue {
	year := now.In(loc).Year()
	var out []pdfDue
	for i, line := range lines {
		for _, m := range dueWordRe.FindAllStringSubmatchIndex(line, -1) {
			rest := line[m[3]:] // m[2]:m[3] — само слово
			if r, _ := utf8.DecodeRuneInString(rest); unicode.IsLetter(r) {
				continue // «сроки», «deadlines», «duet»
			}
			dateLine := i
			rest = rest[len(dueFillerRe.FindString(rest)):]
			if rest == "" && i+1 < len(lines) {
				// Таблица: слово в одной ячейке, дата — в следующей строке.
				dateLine = i + 1
				rest = lines[dateLine][len(dueFillerRe.FindString(lines[dateLine])):]
			}
			if at, ok := parseDueDate(rest, year, loc); ok {
				out = append(out, pdfDue{wordLine: i, dateLine: dateLine, at: at})
			}
		}
	}
	return out
}

// parseDueDate разбирает дату в начале s: «20.11.2026 23:59», «2026-11-20», «20 ноября 2026 г., 23:59»,
// «20 November», «November 20, 2026 at 11:59 PM». Без года — defaultYear, без времени — 23:59.
func parseDueDate(s string, defaultYear int, loc *time.Location) (time.Time, bool) {
	var (
		day, year int
		month     time.Month
		rest      string
	)
	atoi := func(v string) int { n, _ := strconv.Atoi(v); return n }
	switch {
	case isoDateRe.MatchString(s):
		m := isoDateRe.FindStringSubmatch(s)
		year, month, day, rest = atoi(m[1]), time.Month(atoi(m[2])), atoi(m[3]), s[len(m[0]):]
	case numDateRe.MatchString(s):
		m := numDateRe.FindStringSubmatch(s)
		day, month, rest = atoi(m[1]), time.Month(atoi(m[2])), s[len(m[0]):]
		if year = atoi(m[3]); len(m[3]) == 2 {
			year += 2000
		}
		// «1.2.3.4» — номер раздела, а не дата: после даты не может идти ещё одна «.цифра».
		if len(rest) >= 2 && (rest[0] == '.' || rest[0] == '/') && rest[1] >= '0' && rest[1] <= '9' {
			return time.Time{}, false
		}
	default:
		var ok bool
		if m := ruDateRe.FindStringSubmatch(s); m != nil {
			if month, ok = monthsRu[strings.ToLower(m[2])]; ok {
				day, year, rest = atoi(m[1]), atoi(m[3]), s[len(m[0]):]
			}
		}
		if m := enDayRe.FindStringSubmatch(s); !ok && m != nil {
			if month, ok = monthsEn[strings.ToLower(m[2])]; ok {
				day, year, rest = atoi(m[1]), atoi(m[3]), s[len(m[0]):]
			}
		}
		if m := enMonRe.FindStringSubmatch(s); !ok && m != nil {
			if month, ok = monthsEn[strings.ToLower(m[1])]; ok {
				day, year, rest = atoi(m[2]), atoi(m[3]), s[len(m[0]):]
			}
		}
		if !ok {
			return time.Time{}, false
		}
	}
	// «20.11.20265» или «1.2.3.4» — это не дата.
	if r, _ := utf8.DecodeRuneInString(rest); unicode.IsDigit(r) {
		return time.Time{}, false
	}
	if year == 0 {
		year = defaultYear
	}
	if month < time.January || month > time.December {
		return time.Time{}, false
	}

	hour, minute := 23, 59
	if m := dueTimeRe.FindStringSubmatch(rest); m != nil {
		hour, minute = atoi(m[1]), atoi(m[2])
		if m[3] != "" { // 12-часовой формат
			if hour < 1 || hour > 12 {
				return time.Time{}, false
			}
			hour %= 12
			if strings.EqualFold(m[3], "p") {
				hour += 12
			}
		}
		if hour > 23 || minute > 59 {
			return time.Time{}, false
		}
	}

	t := time.Date(year, month, day, hour, minute, 0, 0, loc)
	if t.Day() != day { // 31.02 «переехало» на март
		return time.Time{}, false
	}
	return t, true
}

func countLetters(s string) int {
	n := 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			n++
		}
	}
	return n
}

// ---- сценарий в боте ----

func isPDF(d *models.Document) bool {
	return d.MimeType == "application/pdf" || strings.HasSuffix(strings.ToLower(d.FileName), ".pdf")
}

// isPDFImport: PDF с подписью в одну строку и не командой. Текст задания из Teams всегда многострочный,
// поэтому многострочная подпись по-прежнему идёт в обычный импорт.
func (b *Bot) isPDFImport(m *models.Message, cmd string) bool {
	caption := strings.TrimSpace(m.Caption)
	return b.pdf != nil && m.Document != nil && isPDF(m.Document) &&
		caption != "" && !strings.Contains(caption, "\n") && !strings.HasPrefix(cmd, "/")
}

// cmdImportPDF читает PDF через pdf-parser и показывает черновик с кнопками, как импорт из Teams.
// В БД ничего не пишется до нажатия «Добавить». id — номер черновика.
func (b *Bot) cmdImportPDF(ctx context.Context, chatID int64, doc *models.Document, caption string) (string, models.ReplyMarkup, int64, error) {
	subject, title, err := parsePDFCaption(caption)
	if err != nil {
		return "", nil, 0, err
	}
	if doc.FileSize > maxTelegramFile {
		return "", nil, 0, invalid("файл больше 20 МБ — такие Telegram ботам не отдаёт. " +
			"Пришли текст задания из Teams, а файл — следом.")
	}
	// Распознавание сканов занимает до пары минут — сразу говорим, что файл принят.
	b.reply(ctx, chatID, "⏳ Читаю PDF…")

	rc, err := b.files.Open(ctx, doc.FileID)
	if err != nil {
		return "", nil, 0, err
	}
	defer rc.Close()
	pt, err := b.pdf.Text(ctx, rc)
	if err != nil {
		return "", nil, 0, err
	}

	d, err := parsePDF(subject, title, pt, b.clock(), b.loc)
	if err != nil {
		return "", nil, 0, err
	}
	d.in.FileID = doc.FileID
	active, err := b.svc.ListActive(ctx)
	if err != nil {
		return "", nil, 0, err
	}
	id := b.drafts.put(d.in, b.clock())

	text := b.draftText(d.in, active)
	if d.otherDues > 0 {
		text += "\n\n⚠️ В файле есть и другие сроки — проверь дату."
	}
	if !pt.Complete {
		text += "\n\n⚠️ Часть страниц — сканы, распознавание сейчас недоступно: текст мог прочитаться не весь."
	}
	if d.autoTitle {
		text += "\n\nНазвание — первая строка файла. Не то? Пришли файл с подписью «Предмет | Название»."
	}
	return text, draftKeyboard(id), id, nil
}

// tgFiles скачивает файлы через Bot API: getFile, затем GET по ссылке с токеном.
type tgFiles struct {
	tg   *bot.Bot
	http *http.Client
}

func (f tgFiles) Open(ctx context.Context, fileID string) (io.ReadCloser, error) {
	file, err := f.tg.GetFile(ctx, &bot.GetFileParams{FileID: fileID})
	if err != nil {
		return nil, fmt.Errorf("get telegram file: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.tg.FileDownloadLink(file), nil)
	if err != nil {
		return nil, errors.New("download telegram file: build request") // в err — ссылка с токеном
	}
	resp, err := f.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download telegram file: %w", withoutURL(err))
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("download telegram file: status %d", resp.StatusCode)
	}
	return resp.Body, nil
}

// withoutURL убирает из ошибки HTTP-клиента адрес запроса: в ссылке на файл стоит токен бота,
// а ошибка уходит в лог.
func withoutURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return fmt.Errorf("%s: %w", ue.Op, ue.Err)
	}
	return err
}
