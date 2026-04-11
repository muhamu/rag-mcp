package handlers

import (
	"encoding/json"
	"fmt"

	"intelligent-pipeline/mcp-pipeline/store"
)

type metadataArgs struct {
	DocumentID string `json:"document_id"`
}

type metadataResult struct {
	DocumentID   string `json:"document_id"`
	DocumentName string `json:"document_name"`
	PageCount    int    `json:"page_count"`
	Title        string `json:"title"`
	Author       string `json:"author"`
	Language     string `json:"language"`
	WordCount    int    `json:"word_count"`
	Status       string `json:"status"`
}

// ExtractMetadata is the handler for the extract_metadata tool.
// It returns metadata that was collected during IngestPDF.
func ExtractMetadata(raw json.RawMessage) (string, error) {
	var args metadataArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if args.DocumentID == "" {
		return "", fmt.Errorf("document_id is required")
	}

	doc, ok := store.Default.GetDocument(args.DocumentID)
	if !ok {
		return "", fmt.Errorf("document not found: %s", args.DocumentID)
	}

	meta, ok := store.Default.GetMetadata(args.DocumentID)
	if !ok {
		return "", fmt.Errorf("metadata not available yet for document: %s — run ingest_pdf first", args.DocumentID)
	}

	out, _ := json.Marshal(metadataResult{
		DocumentID:   doc.ID,
		DocumentName: doc.Name,
		PageCount:    meta.PageCount,
		Title:        meta.Title,
		Author:       meta.Author,
		Language:     meta.Language,
		WordCount:    meta.WordCount,
		Status:       string(doc.Status),
	})
	return string(out), nil
}
