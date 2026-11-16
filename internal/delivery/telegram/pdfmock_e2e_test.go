package telegram

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"deadline-bot/internal/pdfparser"
	"deadline-bot/internal/pdfparser/pdfmock"
)

// Весь путь PDF-импорта без подделки парсера: документ → файл из «Telegram» → настоящий
// pdfparser.Client → HTTP → мок pdf-parser → разбор срока → черновик → «Добавить ✅» → задача.
func TestPDFImportThroughMockService(t *testing.T) {
	loc := almaty(t)
	now := time.Date(2026, time.November, 16, 10, 0, 0, 0, loc)
	ctx := context.Background()

	srv := httptest.NewServer(pdfmock.Handler("tok"))
	defer srv.Close()

	pdf := pdfmock.BuildPDF([]string{
		"Laboratory work 3: VLANs",
		"Deadline: 20.11.2026 23:59",
		"Configure two switches",
	})

	t.Run("draft and task", func(t *testing.T) {
		svc := &fakeService{}
		b, api := newTestBot(t, svc, now)
		files := &fakeFiles{content: string(pdf)}
		b.pdf, b.files = pdfparser.New(srv.URL, "tok"), files

		b.handle(ctx, docMessage("ФБИС", labPDF))

		if len(api.sent) != 2 || api.sent[0].Text != "⏳ Читаю PDF…" {
			t.Fatalf("messages = %d; want a progress note and the draft", len(api.sent))
		}
		draft := api.sent[1]
		for _, want := range []string{"Нашёл задание", "ФБИС — Laboratory work 3: VLANs", "20.11 (пт) 23:59", "Configure two switches", "📎 Файл прикреплён"} {
			if !strings.Contains(draft.Text, want) {
				t.Errorf("draft %q does not contain %q", draft.Text, want)
			}
		}
		kb, ok := draft.ReplyMarkup.(*models.InlineKeyboardMarkup)
		if !ok {
			t.Fatal("draft has no buttons")
		}
		b.handle(ctx, callback(ownerID, kb.InlineKeyboard[0][0].CallbackData))

		if len(svc.added) != 1 {
			t.Fatalf("added %d tasks, want 1", len(svc.added))
		}
		got := svc.added[0]
		if got.Subject != "ФБИС" || got.Title != "Laboratory work 3: VLANs" || got.FileID != labPDF.FileID ||
			!got.Deadline.Equal(time.Date(2026, time.November, 20, 23, 59, 0, 0, loc)) {
			t.Errorf("task = %+v", got)
		}
	})

	t.Run("wrong token: service unavailable reply, no draft", func(t *testing.T) {
		b, api := newTestBot(t, &fakeService{}, now)
		b.pdf, b.files = pdfparser.New(srv.URL, "wrong"), &fakeFiles{content: string(pdf)}

		b.handle(ctx, docMessage("ФБИС", labPDF))

		last := api.sent[len(api.sent)-1]
		if last.ReplyMarkup != nil || strings.Contains(last.Text, "Нашёл задание") {
			t.Errorf("reply = %q, markup = %v; want an error reply without buttons", last.Text, last.ReplyMarkup)
		}
	})
}
