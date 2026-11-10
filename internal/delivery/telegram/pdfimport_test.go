package telegram

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"deadline-bot/internal/domain"
)

func TestParseDueDate(t *testing.T) {
	loc := almaty(t)
	at := func(y int, m time.Month, d, h, min int) time.Time { return time.Date(y, m, d, h, min, 0, 0, loc) }
	tests := []struct {
		in   string
		want time.Time // нулевое — не дата
	}{
		{"20.11.2026 23:59", at(2026, 11, 20, 23, 59)},
		{"20.11.2026", at(2026, 11, 20, 23, 59)},
		{"20.11 18:00", at(2026, 11, 20, 18, 0)},
		{"20.11", at(2026, 11, 20, 23, 59)},
		{"5.1.27 09:05", at(2027, 1, 5, 9, 5)},
		{"20/11/2026, 23:59", at(2026, 11, 20, 23, 59)},
		{"2026-11-20 14:30", at(2026, 11, 20, 14, 30)},
		{"20.11.2026 в 18:00", at(2026, 11, 20, 18, 0)},
		{"20.11.2026 до 18:00", at(2026, 11, 20, 18, 0)},
		{"20.11.2026. Late work is not accepted", at(2026, 11, 20, 23, 59)},

		{"10 ноября 2026 г., 23:59", at(2026, 11, 10, 23, 59)},
		{"10 ноября, 18:00", at(2026, 11, 10, 18, 0)},
		{"10 Ноября", at(2026, 11, 10, 23, 59)},
		{"1 декабря 2026 года в 12:00", at(2026, 12, 1, 12, 0)},

		{"20 November 2026, 23:59", at(2026, 11, 20, 23, 59)},
		{"20 November", at(2026, 11, 20, 23, 59)},
		{"20th of November 2026", at(2026, 11, 20, 23, 59)},
		{"20 Nov 2026 at 18:00", at(2026, 11, 20, 18, 0)},
		{"November 20, 2026 at 11:59 PM", at(2026, 11, 20, 23, 59)},
		{"November 20th, 2026", at(2026, 11, 20, 23, 59)},
		{"Nov. 20 at 9:30 am", at(2026, 11, 20, 9, 30)},
		{"December 1 12:00 AM", at(2026, 12, 1, 0, 0)},
		{"December 1 12:15 PM", at(2026, 12, 1, 12, 15)},

		// Не даты.
		{"", time.Time{}},
		{"next week", time.Time{}},
		{"5 дней", time.Time{}},
		{"to 5 students", time.Time{}},
		{"31.02.2026", time.Time{}},
		{"31 ноября", time.Time{}},
		{"20.13.2026", time.Time{}},
		{"0.11.2026", time.Time{}},
		{"20.11.2026 25:00", time.Time{}},
		{"20.11.2026 23:60", time.Time{}},
		{"November 20 13:00 PM", time.Time{}},
		{"1.2.3.4", time.Time{}},
		{"20.11.20265", time.Time{}},
		{"3 weeks", time.Time{}},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, ok := parseDueDate(tt.in, 2026, loc)
			if ok != !tt.want.IsZero() || (ok && !got.Equal(tt.want)) {
				t.Errorf("parseDueDate(%q) = %v, %v; want %v", tt.in, got, ok, tt.want)
			}
		})
	}
}

func TestParsePDF(t *testing.T) {
	loc := almaty(t)
	now := time.Date(2026, time.November, 5, 10, 0, 0, 0, loc)
	due := func(d, h, min int) time.Time { return time.Date(2026, time.November, d, h, min, 0, 0, loc) }

	tests := []struct {
		name       string
		title      string // из подписи
		text       string
		incomplete bool
		wantTitle  string
		wantDue    time.Time
		wantAuto   bool
		wantOthers int
		wantErr    string // подстрока сообщения владельцу
	}{
		{
			name:      "english lab with a deadline line",
			text:      "Laboratory work 3: VLANs\nKazakh-British Technical University\nDeadline: 20.11.2026 23:59\nConfigure two switches",
			wantTitle: "Laboratory work 3: VLANs", wantDue: due(20, 23, 59), wantAuto: true,
		},
		{
			name:      "teams line still works",
			text:      "Reading Exercise\nСрок заканчивается 10 ноября 2026 г., 23:59\nRead pp. 512-514",
			wantTitle: "Reading Exercise", wantDue: due(10, 23, 59), wantAuto: true,
		},
		{
			name:      "russian variants",
			text:      "Лабораторная работа №3\nСрок сдачи: 20 ноября, 18:00",
			wantTitle: "Лабораторная работа №3", wantDue: due(20, 18, 0), wantAuto: true,
		},
		{
			name:      "keyword inside a sentence",
			text:      "Homework 2\nPlease note that the submission deadline is Friday, 20 November at 18:00 sharp.",
			wantTitle: "Homework 2", wantDue: due(20, 18, 0), wantAuto: true,
		},
		{
			name:      "сдать до",
			text:      "Отчёт по практике\nРаботу нужно сдать до 15.11 в 12:00",
			wantTitle: "Отчёт по практике", wantDue: due(15, 12, 0), wantAuto: true,
		},
		{
			name:      "date on the next line (table cell)",
			text:      "Project brief\nDue date\n20.11.2026\nTeam size: 3",
			wantTitle: "Project brief", wantDue: due(20, 23, 59), wantAuto: true,
		},
		{
			name:      "title from the caption wins",
			title:     "Лаба 3",
			text:      "Kazakh-British Technical University\nDeadline: 20.11.2026",
			wantTitle: "Лаба 3", wantDue: due(20, 23, 59),
		},
		{
			name:      "title skips the deadline line and junk",
			text:      "1\nDeadline: 20.11.2026\n—\nAssignment 4",
			wantTitle: "Assignment 4", wantDue: due(20, 23, 59), wantAuto: true,
		},
		{
			name:      "first deadline wins, the rest are counted",
			text:      "Lab 5\nDeadline: 20.11.2026 23:59\nLate submission deadline: 27.11.2026 23:59\nDue: 20.11.2026 23:59",
			wantTitle: "Lab 5", wantDue: due(20, 23, 59), wantAuto: true, wantOthers: 1,
		},
		{
			name:      "words that only look like the keyword are skipped",
			text:      "Lab 6\nСроки проведения курса: 01.09.2026\nDeadlines are strict\nDue to illness ask the teacher\nDeadline — 21.11.2026",
			wantTitle: "Lab 6", wantDue: due(21, 23, 59), wantAuto: true,
		},
		{
			name:      "invalid date is skipped, the next one is used",
			text:      "Lab 7\nDeadline: 31.11.2026\nDue: 30.11.2026",
			wantTitle: "Lab 7", wantDue: due(30, 23, 59), wantAuto: true,
		},
		{
			name:       "incomplete text still parses",
			text:       "Lab 8\nDeadline: 20.11.2026",
			incomplete: true,
			wantTitle:  "Lab 8", wantDue: due(20, 23, 59), wantAuto: true,
		},

		{name: "no text", text: " \n ", wantErr: "нет текста"},
		{name: "no text, scan without OCR", text: "", incomplete: true, wantErr: "сканы"},
		{name: "no deadline", text: "Lab 3\nConfigure two switches\nSubmit a report on 20.11.2026", wantErr: "не нашёл в PDF срок"},
		{name: "no deadline, scan without OCR", text: "Lab 3", incomplete: true, wantErr: "распознавание сейчас недоступно"},
		{name: "deadline in the past", text: "Lab 3\nDeadline: 01.11.2026", wantErr: "уже прошёл"},
		{name: "deadline today but earlier", text: "Lab 3\nDeadline: 05.11.2026 09:00", wantErr: "уже прошёл"},
		{name: "deadline too far", text: "Lab 3\nDeadline: 20.11.2028", wantErr: "дальше чем через год"},
		{name: "only the deadline line", text: "Deadline: 20.11.2026", wantErr: "названия"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, err := parsePDF("ФБИС", tt.title, domain.PDFText{Text: tt.text, Complete: !tt.incomplete}, now, loc)
			if tt.wantErr != "" {
				if !errors.Is(err, domain.ErrInvalidInput) || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want an input error mentioning %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("parsePDF: %v", err)
			}
			if d.in.Subject != "ФБИС" || d.in.Title != tt.wantTitle {
				t.Errorf("subject/title = %q / %q, want ФБИС / %q", d.in.Subject, d.in.Title, tt.wantTitle)
			}
			if !d.in.Deadline.Equal(tt.wantDue) || d.in.Deadline.Location() != time.UTC {
				t.Errorf("deadline = %v, want %v in UTC", d.in.Deadline, tt.wantDue)
			}
			if d.autoTitle != tt.wantAuto || d.otherDues != tt.wantOthers {
				t.Errorf("autoTitle = %v, otherDues = %d; want %v, %d", d.autoTitle, d.otherDues, tt.wantAuto, tt.wantOthers)
			}
		})
	}
}

func TestParsePDFDetails(t *testing.T) {
	loc := almaty(t)
	now := time.Date(2026, time.November, 5, 10, 0, 0, 0, loc)

	// Название из файла в details не дублируется; строка со сроком остаётся как контекст.
	d, err := parsePDF("ФБИС", "", domain.PDFText{Text: "Lab 3\nDeadline: 20.11.2026\n  Configure   two switches  ", Complete: true}, now, loc)
	if err != nil {
		t.Fatal(err)
	}
	if want := "Deadline: 20.11.2026\nConfigure two switches"; d.in.Details != want {
		t.Errorf("details = %q, want %q", d.in.Details, want)
	}

	// Название из подписи: весь текст файла идёт в details.
	d, err = parsePDF("ФБИС", "Моё название", domain.PDFText{Text: "Lab 3\nDeadline: 20.11.2026", Complete: true}, now, loc)
	if err != nil {
		t.Fatal(err)
	}
	if want := "Lab 3\nDeadline: 20.11.2026"; d.in.Details != want {
		t.Errorf("details = %q, want %q", d.in.Details, want)
	}

	// Длинный текст и длинная первая строка обрезаются.
	long := strings.Repeat("я", 300) + "\nDeadline: 20.11.2026\n" + strings.Repeat("слово ", 400)
	d, err = parsePDF("ФБИС", "", domain.PDFText{Text: long, Complete: true}, now, loc)
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(d.in.Title)); n != maxTitleLen {
		t.Errorf("title is %d runes, want %d", n, maxTitleLen)
	}
	if n := len([]rune(d.in.Details)); n != maxDetailsLen {
		t.Errorf("details are %d runes, want %d", n, maxDetailsLen)
	}
}

func TestParsePDFCaption(t *testing.T) {
	tests := []struct {
		caption     string
		wantSubject string
		wantTitle   string
		wantErr     bool
	}{
		{"фбис", "ФБИС", "", false},
		{"  Сети  и   телекоммуникации ", "Сети и телекоммуникации", "", false},
		{"ФБИС | Лаба  3", "ФБИС", "Лаба 3", false},
		{"ФБИС|Лаба 3", "ФБИС", "Лаба 3", false},
		{"ФБИС |", "", "", true},
		{"| Лаба 3", "", "", true},
		{"ФБИС | Лаба 3 | 20.11", "", "", true},
		{strings.Repeat("я", 51), "", "", true},
		{"ФБИС | " + strings.Repeat("я", 201), "", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.caption, func(t *testing.T) {
			subject, title, err := parsePDFCaption(tt.caption)
			if tt.wantErr {
				if !errors.Is(err, domain.ErrInvalidInput) {
					t.Errorf("err = %v, want an input error", err)
				}
				return
			}
			if err != nil || subject != tt.wantSubject || title != tt.wantTitle {
				t.Errorf("got %q, %q, %v; want %q, %q", subject, title, err, tt.wantSubject, tt.wantTitle)
			}
		})
	}
}

// ---- сценарий в боте ----

type fakePDF struct {
	out   domain.PDFText
	err   error
	calls int
	got   string // что пришло на разбор
}

func (f *fakePDF) Text(_ context.Context, r io.Reader) (domain.PDFText, error) {
	f.calls++
	b, _ := io.ReadAll(r)
	f.got = string(b)
	return f.out, f.err
}

type fakeFiles struct {
	content string
	err     error
	asked   []string
	closed  int
}

func (f *fakeFiles) Open(_ context.Context, fileID string) (io.ReadCloser, error) {
	f.asked = append(f.asked, fileID)
	if f.err != nil {
		return nil, f.err
	}
	return &countingCloser{Reader: strings.NewReader(f.content), closed: &f.closed}, nil
}

type countingCloser struct {
	io.Reader
	closed *int
}

func (c *countingCloser) Close() error { *c.closed++; return nil }

func docMessage(caption string, doc models.Document) *models.Update {
	return &models.Update{Message: &models.Message{Chat: models.Chat{ID: ownerID}, Caption: caption, Document: &doc}}
}

var labPDF = models.Document{FileID: "pdf-7", FileName: "lab3.pdf", MimeType: "application/pdf", FileSize: 1000}

func newPDFBot(t *testing.T, svc *fakeService, now time.Time, pdf *fakePDF) (*Bot, *fakeSender, *fakeFiles) {
	t.Helper()
	b, api := newTestBot(t, svc, now)
	files := &fakeFiles{content: "%PDF-1.4 bytes"}
	b.pdf, b.files = pdf, files
	return b, api, files
}

func TestPDFImportFlow(t *testing.T) {
	loc := almaty(t)
	now := time.Date(2026, time.November, 5, 10, 0, 0, 0, loc)
	ctx := context.Background()
	labText := domain.PDFText{Text: "Laboratory work 3: VLANs\nDeadline: 20.11.2026 23:59\nConfigure two switches", Complete: true}

	t.Run("pdf with a subject caption becomes a draft, then a task", func(t *testing.T) {
		svc := &fakeService{}
		pdf := &fakePDF{out: labText}
		b, api, files := newPDFBot(t, svc, now, pdf)

		b.handle(ctx, docMessage("фбис", labPDF))

		if len(api.sent) != 2 || api.sent[0].Text != "⏳ Читаю PDF…" {
			t.Fatalf("messages = %d, first = %q; want a progress note and the draft", len(api.sent), api.sent[0].Text)
		}
		draft := api.sent[1]
		for _, want := range []string{"Нашёл задание", "ФБИС — Laboratory work 3: VLANs", "20.11 (пт) 23:59", "📎 Файл прикреплён", "первая строка файла"} {
			if !strings.Contains(draft.Text, want) {
				t.Errorf("draft %q does not contain %q", draft.Text, want)
			}
		}
		if draft.ReplyMarkup == nil {
			t.Fatal("draft has no buttons")
		}
		if len(files.asked) != 1 || files.asked[0] != "pdf-7" || files.closed != 1 {
			t.Errorf("file source: asked %v, closed %d times", files.asked, files.closed)
		}
		if pdf.got != "%PDF-1.4 bytes" {
			t.Errorf("parser got %q, want the file content", pdf.got)
		}
		if len(svc.added) != 0 {
			t.Fatal("task was created before the confirmation")
		}

		// «Добавить» создаёт задачу с файлом и сроком в UTC.
		kb := draft.ReplyMarkup.(*models.InlineKeyboardMarkup)
		b.handle(ctx, callback(ownerID, kb.InlineKeyboard[0][0].CallbackData))
		if len(svc.added) != 1 {
			t.Fatalf("added %d tasks, want 1", len(svc.added))
		}
		got := svc.added[0]
		wantDue := time.Date(2026, time.November, 20, 23, 59, 0, 0, loc)
		if got.Subject != "ФБИС" || got.Title != "Laboratory work 3: VLANs" || got.FileID != "pdf-7" || !got.Deadline.Equal(wantDue) {
			t.Errorf("task = %+v", got)
		}
		if !strings.Contains(got.Details, "Configure two switches") {
			t.Errorf("details = %q", got.Details)
		}
	})

	t.Run("caption with a title", func(t *testing.T) {
		pdf := &fakePDF{out: labText}
		b, api, _ := newPDFBot(t, &fakeService{}, now, pdf)
		b.handle(ctx, docMessage("ФБИС | Лаба 3", labPDF))
		got := lastText(t, api)
		if !strings.Contains(got, "ФБИС — Лаба 3") || strings.Contains(got, "первая строка файла") {
			t.Errorf("draft = %q", got)
		}
	})

	t.Run("warnings: other deadlines and unread scans", func(t *testing.T) {
		pdf := &fakePDF{out: domain.PDFText{Text: "Lab\nDeadline: 20.11.2026\nLate deadline: 27.11.2026", Complete: false}}
		b, api, _ := newPDFBot(t, &fakeService{}, now, pdf)
		b.handle(ctx, docMessage("ФБИС", labPDF))
		got := lastText(t, api)
		if !strings.Contains(got, "другие сроки") || !strings.Contains(got, "сканы") {
			t.Errorf("draft = %q", got)
		}
	})

	t.Run("duplicate is flagged", func(t *testing.T) {
		svc := &fakeService{tasks: []domain.Task{{ID: 7, Subject: "ФБИС", Title: "laboratory work 3: vlans"}}}
		b, api, _ := newPDFBot(t, svc, now, &fakePDF{out: labText})
		b.handle(ctx, docMessage("ФБИС", labPDF))
		if got := lastText(t, api); !strings.Contains(got, "Похоже, это уже есть: #7") {
			t.Errorf("draft = %q", got)
		}
	})

	t.Run("no deadline in the file: hint, no draft", func(t *testing.T) {
		pdf := &fakePDF{out: domain.PDFText{Text: "Lab 3\nConfigure two switches", Complete: true}}
		b, api, _ := newPDFBot(t, &fakeService{}, now, pdf)
		b.handle(ctx, docMessage("ФБИС", labPDF))
		last := api.sent[len(api.sent)-1]
		if !strings.Contains(last.Text, "не нашёл в PDF срок") || !strings.Contains(last.Text, "/add") || last.ReplyMarkup != nil {
			t.Errorf("reply = %q, markup = %v", last.Text, last.ReplyMarkup)
		}
	})
}

// Что НЕ должно уходить в pdf-parser.
func TestPDFImportRouting(t *testing.T) {
	loc := almaty(t)
	now := time.Date(2026, time.November, 5, 10, 0, 0, 0, loc)
	ctx := context.Background()
	labText := domain.PDFText{Text: "Lab 3\nDeadline: 20.11.2026", Complete: true}

	t.Run("teams text in the caption keeps the old import path", func(t *testing.T) {
		pdf := &fakePDF{out: labText}
		b, api, _ := newPDFBot(t, &fakeService{}, now, pdf)
		b.handle(ctx, docMessage(teamsFBIS, labPDF))
		if pdf.calls != 0 {
			t.Error("parser was called for a Teams caption")
		}
		if got := lastText(t, api); !strings.Contains(got, "Reading Exercise") || !strings.Contains(got, "📎 Файл прикреплён") {
			t.Errorf("reply = %q", got)
		}
	})

	t.Run("pdf without a caption is attached to the latest draft", func(t *testing.T) {
		pdf := &fakePDF{out: labText}
		b, api, _ := newPDFBot(t, &fakeService{}, now, pdf)
		b.handle(ctx, message(ownerID, teamsFBIS))
		b.handle(ctx, docMessage("", labPDF))
		if pdf.calls != 0 {
			t.Error("parser was called for a file without a caption")
		}
		if got := lastText(t, api); !strings.Contains(got, "Прикрепил к черновику") {
			t.Errorf("reply = %q", got)
		}
	})

	t.Run("pdf without a caption and without a draft: hint mentions the caption", func(t *testing.T) {
		pdf := &fakePDF{out: labText}
		b, api, _ := newPDFBot(t, &fakeService{}, now, pdf)
		b.handle(ctx, docMessage("", labPDF))
		if got := lastText(t, api); pdf.calls != 0 || !strings.Contains(got, "подписью-предметом") {
			t.Errorf("calls = %d, reply = %q", pdf.calls, got)
		}
	})

	t.Run("not a pdf", func(t *testing.T) {
		pdf := &fakePDF{out: labText}
		b, _, files := newPDFBot(t, &fakeService{}, now, pdf)
		b.handle(ctx, docMessage("ФБИС", models.Document{FileID: "doc-1", FileName: "lab.docx", MimeType: "application/msword"}))
		if pdf.calls != 0 || len(files.asked) != 0 {
			t.Error("a non-PDF document was downloaded or parsed")
		}
	})

	t.Run("pdf by file name when the mime type is generic", func(t *testing.T) {
		pdf := &fakePDF{out: labText}
		b, _, _ := newPDFBot(t, &fakeService{}, now, pdf)
		b.handle(ctx, docMessage("ФБИС", models.Document{FileID: "x", FileName: "Lab3.PDF", MimeType: "application/octet-stream"}))
		if pdf.calls != 1 {
			t.Errorf("parser calls = %d, want 1", pdf.calls)
		}
	})

	t.Run("command in the caption is still a command", func(t *testing.T) {
		pdf := &fakePDF{out: labText}
		b, api, _ := newPDFBot(t, &fakeService{}, now, pdf)
		b.handle(ctx, docMessage("/list", labPDF))
		if got := lastText(t, api); pdf.calls != 0 || !strings.Contains(got, "Несданных задач нет") && !strings.Contains(got, "нет") {
			t.Errorf("calls = %d, reply = %q", pdf.calls, got)
		}
	})

	t.Run("feature off: single-line caption goes to the old import and gets its hint", func(t *testing.T) {
		b, api := newTestBot(t, &fakeService{}, now) // b.pdf == nil
		b.handle(ctx, docMessage("ФБИС", labPDF))
		if got := lastText(t, api); !strings.Contains(got, "не нашёл строку со сроком") {
			t.Errorf("reply = %q", got)
		}
	})

	t.Run("help mentions pdf import only when it is on", func(t *testing.T) {
		on, apiOn, _ := newPDFBot(t, &fakeService{}, now, &fakePDF{})
		on.handle(ctx, message(ownerID, "/help"))
		off, apiOff := newTestBot(t, &fakeService{}, now)
		off.handle(ctx, message(ownerID, "/help"))
		if !strings.Contains(lastText(t, apiOn), "подписью-предметом") || strings.Contains(lastText(t, apiOff), "подписью-предметом") {
			t.Errorf("help on = %q\nhelp off = %q", lastText(t, apiOn), lastText(t, apiOff))
		}
	})
}

func TestPDFImportErrors(t *testing.T) {
	loc := almaty(t)
	now := time.Date(2026, time.November, 5, 10, 0, 0, 0, loc)
	ctx := context.Background()

	tests := []struct {
		name     string
		pdfErr   error
		filesErr error
		doc      models.Document
		caption  string
		want     string // подстрока ответа
		noCalls  bool   // до скачивания дело не дошло
	}{
		{name: "too large for the parser", pdfErr: domain.ErrPDFTooLarge, want: "слишком большой"},
		{name: "too many pages", pdfErr: domain.ErrPDFTooManyPages, want: "слишком много страниц"},
		{name: "encrypted", pdfErr: domain.ErrPDFEncrypted, want: "защищён паролем"},
		{name: "malformed", pdfErr: domain.ErrPDFMalformed, want: "повреждён"},
		{name: "service down", pdfErr: fmt.Errorf("%w: dial tcp 10.0.0.5:8090: connection refused", domain.ErrPDFUnavailable), want: "сервис разбора сейчас недоступен"},
		{name: "telegram download fails", filesErr: errors.New("download telegram file: status 404"), want: "Что-то сломалось"},
		{name: "over the telegram limit", doc: models.Document{FileID: "big", FileName: "big.pdf", MimeType: "application/pdf", FileSize: 21 << 20},
			want: "больше 20 МБ", noCalls: true},
		{name: "bad caption", caption: "ФБИС | Лаба | 20.11", want: "подписью-предметом", noCalls: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := &fakeService{}
			pdf := &fakePDF{err: tt.pdfErr}
			b, api, files := newPDFBot(t, svc, now, pdf)
			files.err = tt.filesErr
			doc := tt.doc
			if doc.FileID == "" {
				doc = labPDF
			}
			caption := tt.caption
			if caption == "" {
				caption = "ФБИС"
			}

			b.handle(ctx, docMessage(caption, doc))

			last := api.sent[len(api.sent)-1]
			if !strings.Contains(last.Text, tt.want) || last.ReplyMarkup != nil {
				t.Errorf("reply = %q (markup %v), want it to contain %q", last.Text, last.ReplyMarkup, tt.want)
			}
			// Внутренние детали (адреса, тексты ошибок) владельцу не показываем.
			if strings.Contains(last.Text, "10.0.0.5") || strings.Contains(last.Text, "status 404") {
				t.Errorf("reply leaks internals: %q", last.Text)
			}
			if tt.noCalls && (len(files.asked) != 0 || pdf.calls != 0 || len(api.sent) != 1) {
				t.Errorf("file asked %d times, parser called %d times, %d messages; want nothing before the refusal",
					len(files.asked), pdf.calls, len(api.sent))
			}
			if len(svc.added) != 0 {
				t.Error("a task was created")
			}
		})
	}
}

// В ссылке на файл Telegram стоит токен бота: в ошибку (и в лог) он попасть не должен.
func TestWithoutURLHidesToken(t *testing.T) {
	const token = "123456:AAH-secret-bot-token"
	orig := &url.Error{Op: "Get", URL: "https://api.telegram.org/file/bot" + token + "/documents/file_1.pdf", Err: errors.New("connection reset")}

	got := fmt.Errorf("download telegram file: %w", withoutURL(orig)).Error()
	if strings.Contains(got, token) || strings.Contains(got, "api.telegram.org") {
		t.Errorf("error still has the URL: %q", got)
	}
	if !strings.Contains(got, "connection reset") {
		t.Errorf("error lost the cause: %q", got)
	}
	if plain := errors.New("boom"); withoutURL(plain) != plain {
		t.Error("a non-URL error must pass through unchanged")
	}
}

// То же на настоящем HTTP-клиенте: сервер закрыт, ошибка клиента содержит адрес — наружу он не выходит.
func TestTgFilesDownloadErrorHasNoURL(t *testing.T) {
	client := &http.Client{Timeout: time.Second}
	req, err := http.NewRequest(http.MethodGet, "http://127.0.0.1:1/file/botSECRET-TOKEN/doc.pdf", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, doErr := client.Do(req)
	if doErr == nil {
		t.Skip("port 1 unexpectedly accepts connections")
	}
	if !strings.Contains(doErr.Error(), "SECRET-TOKEN") {
		t.Fatalf("precondition: the raw client error should contain the URL, got %q", doErr)
	}
	if got := withoutURL(doErr).Error(); strings.Contains(got, "SECRET-TOKEN") {
		t.Errorf("sanitized error still has the token: %q", got)
	}
}
