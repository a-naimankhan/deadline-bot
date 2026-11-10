package domain

import "errors"

var (
	ErrNotFound     = errors.New("not found")
	ErrInvalidInput = errors.New("invalid input")
	ErrNoGoal       = errors.New("no netacad goal")

	// Разбор PDF внешним сервисом. Первые четыре — отказ по самому файлу (владельцу надо сказать, что с ним не так),
	// ErrPDFUnavailable — сервис недоступен или отвечает неожиданно (сеть, таймаут, неверный токен, 5xx).
	ErrPDFTooLarge     = errors.New("pdf is too large")
	ErrPDFTooManyPages = errors.New("pdf has too many pages")
	ErrPDFEncrypted    = errors.New("pdf is password-protected")
	ErrPDFMalformed    = errors.New("pdf is damaged or not a pdf")
	ErrPDFUnavailable  = errors.New("pdf parser is unavailable")
)
