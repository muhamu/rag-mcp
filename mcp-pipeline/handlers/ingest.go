package handlers

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/google/uuid"
	"intelligent-pipeline/mcp-pipeline/pdf"
	"intelligent-pipeline/mcp-pipeline/store"
)

type ingestArgs struct {
	FilePath     string `json:"file_path"`
	DocumentName string `json:"document_name"`
}

type ingestResult struct {
	DocumentID   string    `json:"document_id"`
	DocumentName string    `json:"document_name"`
	FilePath     string    `json:"file_path"`
	Status       string    `json:"status"`
	WordCount    int       `json:"word_count"`
	CreatedAt    time.Time `json:"created_at"`
}

// IngestPDF is the handler for the ingest_pdf tool.
// It validates the file path, extracts text from the PDF, and persists a
// Document record in the in-memory store.
func IngestPDF(raw json.RawMessage) (string, error) {
	var args ingestArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if args.FilePath == "" {
		return "", fmt.Errorf("file_path is required")
	}
	if args.DocumentName == "" {
		return "", fmt.Errorf("document_name is required")
	}

	// Verify the file exists before doing anything.
	if _, err := os.Stat(args.FilePath); os.IsNotExist(err) {
		return "", fmt.Errorf("file not found: %s", args.FilePath)
	}

	docID := uuid.New().String()
	now := time.Now()

	// Persist an initial record so callers can track status.
	doc := &store.Document{
		ID:        docID,
		Name:      args.DocumentName,
		FilePath:  args.FilePath,
		Status:    store.StatusProcessing,
		CreatedAt: now,
		UpdatedAt: now,
	}
	store.Default.SaveDocument(doc)
	log.Printf("[ingest] document %s — processing %s", docID, args.FilePath)

	// Extract text from PDF.
	result, err := pdf.Extract(args.FilePath)
	if err != nil {
		store.Default.UpdateStatus(docID, store.StatusError, err.Error())
		return "", fmt.Errorf("pdf extraction failed: %w", err)
	}

	doc.RawText = result.Text
	doc.Status = store.StatusPending // ready for chunking
	store.Default.SaveDocument(doc)

	// Persist metadata immediately so extract_metadata can return it.
	wordCount := len(splitWords(result.Text))
	store.Default.SaveMetadata(&store.Metadata{
		DocumentID: docID,
		PageCount:  result.PageCount,
		Title:      result.Title,
		Author:     result.Author,
		Language:   pdf.DetectLanguage(result.Text),
		WordCount:  wordCount,
	})

	log.Printf("[ingest] document %s — extracted %d words from %d pages", docID, wordCount, result.PageCount)

	out, _ := json.Marshal(ingestResult{
		DocumentID:   docID,
		DocumentName: args.DocumentName,
		FilePath:     args.FilePath,
		Status:       string(store.StatusPending),
		WordCount:    wordCount,
		CreatedAt:    now,
	})
	return string(out), nil
}

// splitWords counts whitespace-separated words.
func splitWords(text string) []string {
	var words []string
	inWord := false
	start := 0
	for i, r := range text {
		if r == ' ' || r == '\n' || r == '\t' {
			if inWord {
				words = append(words, text[start:i])
				inWord = false
			}
		} else {
			if !inWord {
				start = i
				inWord = true
			}
		}
	}
	if inWord {
		words = append(words, text[start:])
	}
	return words
}
