// Package pdfmock — мок сервиса pdf-parser для локальной проверки импорта из PDF и для тестов.
//
// Повторяет HTTP-контракт настоящего сервиса (POST /v1/extract, bearer-токен, коды ошибок в
// {"error":{"code":...}}), но вместо text layer + OCR достаёт только литеральные строки операторов
// Tj/TJ/'/" из потоков содержимого (с FlateDecode). Этого хватает для PDF из BuildPDF и для простых
// PDF со стандартными шрифтами. Кириллица в PDF кодируется шрифтом и мок её не прочтёт; сканы
// (нет текста) дают пустой text и complete=false, как настоящий сервис без OCR.
package pdfmock

import (
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// MaxFile — предел файла, как у настоящего сервиса (и у Telegram для ботов).
const MaxFile = 20 << 20

// Handler отдаёт POST /v1/extract и GET /healthz. Пустой token отключает проверку авторизации.
func Handler(token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "ok")
	})
	mux.HandleFunc("POST /v1/extract", func(w http.ResponseWriter, r *http.Request) {
		if token != "" && r.Header.Get("Authorization") != "Bearer "+token {
			writeError(w, http.StatusUnauthorized, "unauthorized", "bad or missing bearer token")
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, MaxFile+1))
		if err != nil {
			writeError(w, http.StatusBadRequest, "malformed_pdf", "cannot read body")
			return
		}
		switch {
		case len(body) > MaxFile:
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "file is larger than 20 MB")
			return
		case len(body) == 0:
			writeError(w, http.StatusBadRequest, "empty_file", "empty body")
			return
		case !bytes.HasPrefix(body, []byte("%PDF-")):
			writeError(w, http.StatusUnsupportedMediaType, "not_pdf", "body is not a PDF")
			return
		case bytes.Contains(body, []byte("/Encrypt")):
			writeError(w, http.StatusUnprocessableEntity, "encrypted", "pdf is password-protected")
			return
		}
		text := ExtractText(body)
		sum := sha256.Sum256(body)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"sha256":   hex.EncodeToString(sum[:]),
			"cached":   false,
			"complete": text != "",
			"source":   "text",
			"text":     text,
			"pages":    []any{},
		})
	})
	return mux
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

var streamRe = regexp.MustCompile(`(?s)stream\r?\n(.*?)\r?\nendstream`)

// ExtractText возвращает текст всех потоков содержимого: одна строка на оператор показа текста.
func ExtractText(pdf []byte) string {
	var lines []string
	for _, objText := range bytes.Split(pdf, []byte("endobj")) {
		m := streamRe.FindSubmatchIndex(objText)
		if m == nil {
			continue
		}
		dict, data := objText[:m[0]], objText[m[2]:m[3]]
		if bytes.Contains(dict, []byte("/FlateDecode")) {
			zr, err := zlib.NewReader(bytes.NewReader(data))
			if err != nil {
				continue
			}
			data, err = io.ReadAll(io.LimitReader(zr, 64<<20))
			zr.Close()
			if err != nil && len(data) == 0 {
				continue
			}
		} else if bytes.Contains(dict, []byte("/Filter")) {
			continue // картинки и прочие фильтры — не текст
		}
		lines = append(lines, contentLines(data)...)
	}
	return strings.Join(lines, "\n")
}

// contentLines разбирает поток содержимого: копит строки (...) и отдаёт их строкой на Tj, TJ, ' и ".
func contentLines(c []byte) []string {
	var lines []string
	var pending strings.Builder
	for i := 0; i < len(c); {
		switch ch := c[i]; {
		case ch == '(':
			s, next := literal(c, i)
			pending.WriteString(s)
			i = next
		case ch == '%': // комментарий до конца строки
			for i < len(c) && c[i] != '\n' && c[i] != '\r' {
				i++
			}
		case isRegular(ch):
			j := i
			for j < len(c) && isRegular(c[j]) {
				j++
			}
			switch string(c[i:j]) {
			case "Tj", "TJ", "'", `"`:
				if s := strings.TrimSpace(pending.String()); s != "" {
					lines = append(lines, s)
				}
				pending.Reset()
			}
			i = j
		default:
			i++
		}
	}
	return lines
}

func isRegular(ch byte) bool {
	return !strings.ContainsRune(" \t\r\n\f\x00()<>[]{}/%", rune(ch))
}

// literal читает строку PDF с позиции открывающей скобки: вложенные скобки, \-escape и \ddd.
func literal(c []byte, i int) (string, int) {
	var b strings.Builder
	depth := 0
	for i < len(c) {
		ch := c[i]
		switch {
		case ch == '\\' && i+1 < len(c):
			i++
			switch e := c[i]; e {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case 'b', 'f':
			case '\r', '\n': // перенос строки внутри литерала
			default:
				if e >= '0' && e <= '7' {
					v, n := 0, 0
					for n < 3 && i < len(c) && c[i] >= '0' && c[i] <= '7' {
						v = v*8 + int(c[i]-'0')
						i++
						n++
					}
					b.WriteByte(byte(v))
					continue
				}
				b.WriteByte(e)
			}
		case ch == '(':
			if depth > 0 {
				b.WriteByte(ch)
			}
			depth++
		case ch == ')':
			depth--
			if depth == 0 {
				return b.String(), i + 1
			}
			b.WriteByte(ch)
		default:
			b.WriteByte(ch)
		}
		i++
	}
	return b.String(), i
}

// BuildPDF собирает минимальный корректный PDF: одна страница A4, Helvetica, строка текста на элемент lines.
// Символы вне Latin-1 заменяются на '?': стандартный шрифт их не покажет.
func BuildPDF(lines []string) []byte {
	var content strings.Builder
	content.WriteString("BT\n/F1 12 Tf\n14 TL\n50 790 Td\n")
	for _, l := range lines {
		content.WriteString("(" + escape(l) + ") Tj T*\n")
	}
	content.WriteString("ET\n")

	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", content.Len(), content.String()),
	}
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return buf.Bytes()
}

func escape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '(' || r == ')' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r > 0xFF:
			b.WriteByte('?')
		default:
			b.WriteByte(byte(r)) // Latin-1 → один байт WinAnsi
		}
	}
	return b.String()
}
