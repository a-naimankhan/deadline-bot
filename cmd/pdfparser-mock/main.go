// pdfparser-mock — локальная замена сервиса pdf-parser для ручной проверки импорта из PDF.
//
//	API_TOKEN=dev-token go run ./cmd/pdfparser-mock                 # слушает 127.0.0.1:8090
//	go run ./cmd/pdfparser-mock -sample lab.pdf -deadline 20.12.2026  # записать тестовый PDF и выйти
//
// В .env бота: PDF_PARSER_URL=http://localhost:8090 и PDF_PARSER_TOKEN=<тот же API_TOKEN>.
// Мок читает только текстовые строки PDF (латиница); OCR и кэша нет, см. internal/pdfparser/pdfmock.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"deadline-bot/internal/pdfparser/pdfmock"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8090", "адрес HTTP-сервера")
	sample := flag.String("sample", "", "записать тестовый PDF задания в этот файл и выйти")
	deadline := flag.String("deadline", "", "срок для -sample, например 20.12.2026 23:59 (по умолчанию через неделю)")
	flag.Parse()

	if *sample != "" {
		if err := writeSample(*sample, *deadline); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	token := os.Getenv("API_TOKEN")
	if token == "" {
		token = "dev-token"
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	srv := &http.Server{Addr: *addr, Handler: logRequests(log, pdfmock.Handler(token)), ReadHeaderTimeout: 10 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(shutdownCtx)
	}()

	log.Info("pdf-parser mock listening", "addr", *addr, "token_from_env", os.Getenv("API_TOKEN") != "")
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func writeSample(path, deadline string) error {
	if deadline == "" {
		deadline = time.Now().AddDate(0, 0, 7).Format("02.01.2006") + " 23:59"
	}
	pdf := pdfmock.BuildPDF([]string{
		"Laboratory work 3: VLANs",
		"Deadline: " + deadline,
		"Configure two switches and verify trunking.",
		"Submit the Packet Tracer file and a short report.",
	})
	if err := os.WriteFile(path, pdf, 0o644); err != nil {
		return fmt.Errorf("write sample: %w", err)
	}
	fmt.Printf("wrote %s (%d bytes), deadline %s\n", path, len(pdf), deadline)
	return nil
}

// logRequests пишет метод, путь, статус и длительность. Тело и токен не логируются.
func logRequests(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		log.Info("request", "method", r.Method, "path", r.URL.Path, "status", rec.status, "bytes_in", r.ContentLength, "duration", time.Since(start).String())
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}
