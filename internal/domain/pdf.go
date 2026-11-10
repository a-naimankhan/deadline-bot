package domain

// PDFText — текст, который внешний сервис (pdf-parser) достал из PDF.
type PDFText struct {
	Text string
	// Complete == false: часть страниц — сканы, а распознавание (OCR) у сервиса сейчас недоступно,
	// поэтому Text может быть неполным или пустым.
	Complete bool
}
