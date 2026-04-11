package pdf

import (
	"bytes"
	"fmt"
	"strings"
	"unicode"

	"github.com/ledongthuc/pdf"
)

// ExtractResult holds the result of PDF text extraction.
type ExtractResult struct {
	Text      string
	PageCount int
	Title     string
	Author    string
}

// Extract reads a PDF file and returns its plain text and metadata.
func Extract(filePath string) (*ExtractResult, error) {
	f, reader, err := pdf.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("open pdf: %w", err)
	}
	defer f.Close()

	pageCount := reader.NumPage()

	// Extract plain text from all pages
	var buf bytes.Buffer
	for i := 1; i <= pageCount; i++ {
		page := reader.Page(i)
		if page.V.IsNull() {
			continue
		}
		text, err := page.GetPlainText(nil)
		if err != nil {
			continue // Skip pages that fail to extract
		}
		buf.WriteString(text)
		buf.WriteString("\n")
	}

	rawText := cleanText(buf.String())

	// Try to extract title and author from PDF info dictionary
	title := extractInfoField(reader, "Title")
	author := extractInfoField(reader, "Author")

	return &ExtractResult{
		Text:      rawText,
		PageCount: pageCount,
		Title:     title,
		Author:    author,
	}, nil
}

// cleanText normalises whitespace and removes non-printable characters.
func cleanText(s string) string {
	var b strings.Builder
	prevSpace := false
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			continue
		}
		if unicode.IsSpace(r) && r != '\n' {
			if !prevSpace {
				b.WriteRune(' ')
			}
			prevSpace = true
			continue
		}
		prevSpace = false
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// extractInfoField attempts to read a field from the PDF info dictionary.
// Returns an empty string if the field is not present.
func extractInfoField(r *pdf.Reader, field string) string {
	info := r.Trailer().Key("Info")
	if info.IsNull() {
		return ""
	}
	val := info.Key(field)
	if val.IsNull() {
		return ""
	}
	return val.RawString()
}

// DetectLanguage makes a very simple language guess based on common words.
// Replace with a proper library (e.g., github.com/abadojack/whatlanggo) for
// production use.
func DetectLanguage(text string) string {
	lower := strings.ToLower(text)
	idWords := []string{" dan ", " yang ", " ini ", " itu ", " dari ", " untuk ", " dengan "}
	score := 0
	for _, w := range idWords {
		if strings.Contains(lower, w) {
			score++
		}
	}
	if score >= 3 {
		return "id"
	}
	return "en"
}
