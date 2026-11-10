package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	TelegramToken string
	OwnerChatID   int64
	DatabaseURL   string
	Location      *time.Location
	ReminderHour  int
	Tick          time.Duration
	Workers       int
	LogLevel      string
	HTTPPort      int
	// NetNoonHour и NetEveningHour — часы (по Location) ежедневных сводок NetAcad.
	NetNoonHour    int
	NetEveningHour int
	// PDFParserURL — адрес сервиса pdf-parser без пути; пусто — импорт задания из PDF выключен.
	// PDFParserToken — его API_TOKEN, обязателен, если адрес задан.
	PDFParserURL   string
	PDFParserToken string
}

const (
	defaultTZ       = "Asia/Almaty"
	defaultReminder = 12
	defaultTick     = time.Minute
	defaultWorkers  = 3
	defaultLogLevel = "info"
	defaultPort     = 8080

	defaultNetNoonHour    = 12
	defaultNetEveningHour = 21
)

func Load() (*Config, error) {
	var missing []string
	required := func(key string) string {
		v := os.Getenv(key)
		if v == "" {
			missing = append(missing, key)
		}
		return v
	}

	token := required("TELEGRAM_BOT_TOKEN")
	rawChatID := required("OWNER_CHAT_ID")
	dsn := required("DATABASE_URL")
	if len(missing) > 0 {
		return nil, fmt.Errorf("missing required env: %s", strings.Join(missing, ", "))
	}

	chatID, err := strconv.ParseInt(rawChatID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("parse OWNER_CHAT_ID: %w", err)
	}

	port, err := LoadPort()
	if err != nil {
		return nil, err
	}

	loc, err := time.LoadLocation(defaultTZ)
	if err != nil {
		return nil, fmt.Errorf("load location %q: %w", defaultTZ, err)
	}

	logLevel := os.Getenv("LOG_LEVEL")
	if logLevel == "" {
		logLevel = defaultLogLevel
	}

	pdfURL, pdfToken, err := loadPDFParser()
	if err != nil {
		return nil, err
	}

	return &Config{
		TelegramToken: token,
		OwnerChatID:   chatID,
		DatabaseURL:   dsn,
		Location:      loc,
		ReminderHour:  defaultReminder,
		Tick:          defaultTick,
		Workers:       defaultWorkers,
		LogLevel:      logLevel,
		HTTPPort:      port,

		NetNoonHour:    defaultNetNoonHour,
		NetEveningHour: defaultNetEveningHour,

		PDFParserURL:   pdfURL,
		PDFParserToken: pdfToken,
	}, nil
}

// loadPDFParser читает необязательную пару PDF_PARSER_URL + PDF_PARSER_TOKEN.
// Значения в текст ошибок не попадают: в адресе могут оказаться учётные данные.
func loadPDFParser() (rawURL, token string, err error) {
	rawURL = strings.TrimRight(os.Getenv("PDF_PARSER_URL"), "/")
	if rawURL == "" {
		return "", "", nil
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", "", fmt.Errorf("parse PDF_PARSER_URL: want http(s)://host[:port]")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", "", fmt.Errorf("parse PDF_PARSER_URL: must not contain credentials, query or fragment")
	}
	token = os.Getenv("PDF_PARSER_TOKEN")
	if token == "" {
		return "", "", fmt.Errorf("missing required env: PDF_PARSER_TOKEN (PDF_PARSER_URL is set)")
	}
	return rawURL, token, nil
}

// LoadPort читает необязательный PORT (по умолчанию 8080, допустимо 1..65535).
// Отдельно от Load: режиму -healthcheck не нужны токен и DSN.
func LoadPort() (int, error) {
	raw := os.Getenv("PORT")
	if raw == "" {
		return defaultPort, nil
	}
	port, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("parse PORT: %w", err)
	}
	if port < 1 || port > 65535 {
		return 0, fmt.Errorf("parse PORT: %d is out of range 1..65535", port)
	}
	return port, nil
}
