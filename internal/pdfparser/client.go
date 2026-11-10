// Package pdfparser — HTTP-клиент сервиса pdf-parser (PDF → текст, с OCR и кэшем на его стороне).
package pdfparser

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"deadline-bot/internal/domain"
)

const (
	// Timeout — на весь запрос. Больше, чем EXTRACT_TIMEOUT сервиса по умолчанию (180s): распознавание сканов долгое.
	Timeout = 200 * time.Second
	// maxResponse — предел тела ответа: текст 50 страниц — это сотни килобайт, не мегабайты.
	maxResponse = 8 << 20
)

type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// New: baseURL — адрес сервиса без пути ("http://localhost:8090"), token — его API_TOKEN.
func New(baseURL, token string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   token,
		http:    &http.Client{Timeout: Timeout},
	}
}

type extractResponse struct {
	Text     string `json:"text"`
	Complete bool   `json:"complete"`
}

type errorResponse struct {
	Error struct {
		Code string `json:"code"`
	} `json:"error"`
}

// Text отправляет PDF и возвращает его текст. Тело читается потоком: файл в память целиком не берётся.
//
// Ошибки: domain.ErrPDFTooLarge, ErrPDFTooManyPages, ErrPDFEncrypted, ErrPDFMalformed — отказ по файлу;
// всё остальное оборачивает domain.ErrPDFUnavailable. Токен в текст ошибок не попадает: он уходит заголовком.
func (c *Client) Text(ctx context.Context, pdf io.Reader) (domain.PDFText, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/extract", pdf)
	if err != nil {
		return domain.PDFText{}, fmt.Errorf("%w: build request: %v", domain.ErrPDFUnavailable, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/pdf")

	resp, err := c.http.Do(req)
	if err != nil {
		return domain.PDFText{}, fmt.Errorf("%w: %v", domain.ErrPDFUnavailable, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return domain.PDFText{}, fmt.Errorf("%w: read response: %v", domain.ErrPDFUnavailable, err)
	}
	if len(body) > maxResponse {
		return domain.PDFText{}, fmt.Errorf("%w: response is larger than %d bytes", domain.ErrPDFUnavailable, maxResponse)
	}

	if resp.StatusCode != http.StatusOK {
		return domain.PDFText{}, apiError(resp.StatusCode, body)
	}
	var out extractResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return domain.PDFText{}, fmt.Errorf("%w: decode response: %v", domain.ErrPDFUnavailable, err)
	}
	return domain.PDFText{Text: out.Text, Complete: out.Complete}, nil
}

// apiError сопоставляет ответ сервиса с ошибкой домена. Смотрим на код в теле, а не только на статус:
// 422 у сервиса — это и пароль, и число страниц, и битый файл.
func apiError(status int, body []byte) error {
	var e errorResponse
	json.Unmarshal(body, &e) // не JSON (прокси, 502 от хостинга) — код останется пустым
	switch e.Error.Code {
	case "too_large":
		return domain.ErrPDFTooLarge
	case "too_many_pages":
		return domain.ErrPDFTooManyPages
	case "encrypted":
		return domain.ErrPDFEncrypted
	case "malformed_pdf", "not_pdf", "empty_file":
		return domain.ErrPDFMalformed
	}
	if status == http.StatusRequestEntityTooLarge { // 413 может вернуть и прокси перед сервисом
		return domain.ErrPDFTooLarge
	}
	return fmt.Errorf("%w: status %d, code %q", domain.ErrPDFUnavailable, status, e.Error.Code)
}
