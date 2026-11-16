package pdfmock

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"deadline-bot/internal/domain"
	"deadline-bot/internal/pdfparser"
)

func TestBuildPDFRoundTrip(t *testing.T) {
	lines := []string{"Laboratory work 3: VLANs", "Deadline: 20.11.2026 23:59", `Escapes (a) \ b`}
	got := ExtractText(BuildPDF(lines))
	if want := strings.Join(lines, "\n"); got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
}

func TestExtractFlateAndTJ(t *testing.T) {
	content := "BT /F1 12 Tf [(Dead) -20 (line: 01.12.2026)] TJ (Next\\040line\\)) ' ET"
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	zw.Write([]byte(content))
	zw.Close()
	pdf := fmt.Sprintf("%%PDF-1.5\n5 0 obj\n<< /Length %d /Filter /FlateDecode >>\nstream\n%s\nendstream\nendobj\n", z.Len(), z.String())

	if got, want := ExtractText([]byte(pdf)), "Deadline: 01.12.2026\nNext line)"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
}

// Мок проверяется настоящим клиентом бота: тот же контракт, что у pdf-parser.
func TestHandlerWithRealClient(t *testing.T) {
	srv := httptest.NewServer(Handler("tok"))
	defer srv.Close()
	ctx := context.Background()

	got, err := pdfparser.New(srv.URL, "tok").Text(ctx, bytes.NewReader(BuildPDF([]string{"Lab", "Due: 01.12"})))
	if err != nil || got.Text != "Lab\nDue: 01.12" || !got.Complete {
		t.Fatalf("Text = %+v, %v", got, err)
	}

	scan := []byte("%PDF-1.4\n1 0 obj\n<< /Length 3 /Filter /DCTDecode >>\nstream\nxyz\nendstream\nendobj\n")
	if got, err := pdfparser.New(srv.URL, "tok").Text(ctx, bytes.NewReader(scan)); err != nil || got.Text != "" || got.Complete {
		t.Errorf("scan: %+v, %v; want empty incomplete text", got, err)
	}

	errs := []struct {
		name  string
		token string
		body  []byte
		want  error
	}{
		{"wrong token", "bad", BuildPDF([]string{"x"}), domain.ErrPDFUnavailable},
		{"not a pdf", "tok", []byte("hello"), domain.ErrPDFMalformed},
		{"empty", "tok", nil, domain.ErrPDFMalformed},
		{"encrypted", "tok", []byte("%PDF-1.4\ntrailer << /Encrypt 9 0 R >>"), domain.ErrPDFEncrypted},
		{"too large", "tok", append([]byte("%PDF-"), make([]byte, MaxFile)...), domain.ErrPDFTooLarge},
	}
	for _, tt := range errs {
		t.Run(tt.name, func(t *testing.T) {
			_, err := pdfparser.New(srv.URL, tt.token).Text(ctx, bytes.NewReader(tt.body))
			if !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
		})
	}
}
