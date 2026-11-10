package pdfparser

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"deadline-bot/internal/domain"
)

const testToken = "secret-token-0123456789"

func TestTextSendsPDFAndReadsResult(t *testing.T) {
	var gotAuth, gotType, gotPath, gotMethod string
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotType = r.Header.Get("Authorization"), r.Header.Get("Content-Type")
		gotPath, gotMethod = r.URL.Path, r.Method
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"sha256":"ab","cached":true,"complete":false,"source":"text","text":"Лаба 3\nDeadline: 20.11","pages":[]}`)
	}))
	defer srv.Close()

	// Слэш в конце адреса не должен давать "//v1/extract".
	got, err := New(srv.URL+"/", testToken).Text(context.Background(), strings.NewReader("%PDF-1.4 body"))
	if err != nil {
		t.Fatalf("Text: %v", err)
	}
	if got.Text != "Лаба 3\nDeadline: 20.11" || got.Complete {
		t.Errorf("result = %+v", got)
	}
	if gotMethod != http.MethodPost || gotPath != "/v1/extract" {
		t.Errorf("request = %s %s", gotMethod, gotPath)
	}
	if gotAuth != "Bearer "+testToken || gotType != "application/pdf" {
		t.Errorf("headers: Authorization = %q, Content-Type = %q", gotAuth, gotType)
	}
	if string(gotBody) != "%PDF-1.4 body" {
		t.Errorf("body = %q", gotBody)
	}
}

func TestTextMapsErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"too large", 413, `{"error":{"code":"too_large","message":"file is larger than 20 MB"}}`, domain.ErrPDFTooLarge},
		{"too large from a proxy", 413, `<html>Request Entity Too Large</html>`, domain.ErrPDFTooLarge},
		{"too many pages", 422, `{"error":{"code":"too_many_pages","message":"..."}}`, domain.ErrPDFTooManyPages},
		{"encrypted", 422, `{"error":{"code":"encrypted","message":"..."}}`, domain.ErrPDFEncrypted},
		{"malformed", 422, `{"error":{"code":"malformed_pdf","message":"..."}}`, domain.ErrPDFMalformed},
		{"not a pdf", 415, `{"error":{"code":"not_pdf","message":"..."}}`, domain.ErrPDFMalformed},
		{"empty", 400, `{"error":{"code":"empty_file","message":"..."}}`, domain.ErrPDFMalformed},
		{"wrong token", 401, `{"error":{"code":"unauthorized","message":"..."}}`, domain.ErrPDFUnavailable},
		{"timeout", 504, `{"error":{"code":"timeout","message":"..."}}`, domain.ErrPDFUnavailable},
		{"internal", 500, `{"error":{"code":"internal","message":"..."}}`, domain.ErrPDFUnavailable},
		{"bad gateway html", 502, `<html>Bad Gateway</html>`, domain.ErrPDFUnavailable},
		{"ok but not json", 200, `<html>welcome</html>`, domain.ErrPDFUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				w.WriteHeader(tt.status)
				io.WriteString(w, tt.body)
			}))
			defer srv.Close()

			_, err := New(srv.URL, testToken).Text(context.Background(), strings.NewReader("%PDF-"))
			if !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
			if err != nil && strings.Contains(err.Error(), testToken) {
				t.Errorf("error text contains the token: %v", err)
			}
		})
	}
}

func TestTextNetworkFailures(t *testing.T) {
	t.Run("server is down", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		url := srv.URL
		srv.Close()
		_, err := New(url, testToken).Text(context.Background(), strings.NewReader("%PDF-"))
		if !errors.Is(err, domain.ErrPDFUnavailable) || strings.Contains(err.Error(), testToken) {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("context deadline", func(t *testing.T) {
		release := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.Copy(io.Discard, r.Body)
			<-release
		}))
		defer srv.Close()
		defer close(release)

		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		_, err := New(srv.URL, testToken).Text(ctx, strings.NewReader("%PDF-"))
		if !errors.Is(err, domain.ErrPDFUnavailable) {
			t.Errorf("err = %v, want ErrPDFUnavailable", err)
		}
	})

	t.Run("oversized response", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.Copy(io.Discard, r.Body)
			io.WriteString(w, `{"text":"`)
			io.Copy(w, io.LimitReader(zeros{}, maxResponse+10))
			io.WriteString(w, `"}`)
		}))
		defer srv.Close()
		_, err := New(srv.URL, testToken).Text(context.Background(), strings.NewReader("%PDF-"))
		if !errors.Is(err, domain.ErrPDFUnavailable) {
			t.Errorf("err = %v, want ErrPDFUnavailable", err)
		}
	})
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = '0'
	}
	return len(p), nil
}
