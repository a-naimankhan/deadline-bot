package config

import (
	"strings"
	"testing"
)

func setRequired(t *testing.T) {
	t.Helper()
	t.Setenv("TELEGRAM_BOT_TOKEN", "test-token")
	t.Setenv("OWNER_CHAT_ID", "12345")
	t.Setenv("DATABASE_URL", "postgres://localhost/test")
	t.Setenv("LOG_LEVEL", "")
	t.Setenv("PORT", "")
	t.Setenv("PDF_PARSER_URL", "")
	t.Setenv("PDF_PARSER_TOKEN", "")
}

func TestPDFParserConfig(t *testing.T) {
	const token = "pdf-secret-token"
	tests := []struct {
		name    string
		url     string
		token   string
		wantURL string
		wantErr string // "" — ошибки нет
	}{
		{name: "not set: feature is off", wantURL: ""},
		{name: "token without url is ignored", token: token, wantURL: ""},
		{name: "http localhost", url: "http://localhost:8090", token: token, wantURL: "http://localhost:8090"},
		{name: "trailing slash is trimmed", url: "https://pdf.example.com/", token: token, wantURL: "https://pdf.example.com"},
		{name: "compose service name", url: "http://pdf-parser:8080", token: token, wantURL: "http://pdf-parser:8080"},
		{name: "url without token", url: "http://localhost:8090", wantErr: "PDF_PARSER_TOKEN"},
		{name: "no scheme", url: "localhost:8090", token: token, wantErr: "PDF_PARSER_URL"},
		{name: "wrong scheme", url: "ftp://localhost", token: token, wantErr: "PDF_PARSER_URL"},
		{name: "no host", url: "http://", token: token, wantErr: "PDF_PARSER_URL"},
		{name: "credentials in url", url: "https://user:hunter2@pdf.example.com", token: token, wantErr: "credentials"},
		{name: "query in url", url: "https://pdf.example.com?key=hunter2", token: token, wantErr: "query"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setRequired(t)
			t.Setenv("PDF_PARSER_URL", tt.url)
			t.Setenv("PDF_PARSER_TOKEN", tt.token)

			cfg, err := Load()
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Load error = %v, want it to mention %q", err, tt.wantErr)
				}
				// Ни токен, ни пароль из адреса в ошибку не попадают: она уходит в stderr.
				if strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), token) {
					t.Errorf("error leaks a secret: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.PDFParserURL != tt.wantURL {
				t.Errorf("PDFParserURL = %q, want %q", cfg.PDFParserURL, tt.wantURL)
			}
			if tt.wantURL != "" && cfg.PDFParserToken != token {
				t.Error("PDFParserToken is not loaded")
			}
			if tt.wantURL == "" && cfg.PDFParserToken != "" {
				t.Error("PDFParserToken is set while the feature is off")
			}
		})
	}
}
