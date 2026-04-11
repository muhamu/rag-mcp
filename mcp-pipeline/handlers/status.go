package handlers

import (
	"encoding/json"
	"fmt"
	"time"

	"intelligent-pipeline/mcp-pipeline/store"
)

type statusArgs struct {
	DocumentID string `json:"document_id"`
}

type statusResult struct {
	DocumentID   string    `json:"document_id"`
	DocumentName string    `json:"document_name"`
	Status       string    `json:"status"`
	Error        string    `json:"error,omitempty"`
	ChunkCount   int       `json:"chunk_count"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// GetPipelineStatus is the handler for the get_pipeline_status tool.
func GetPipelineStatus(raw json.RawMessage) (string, error) {
	var args statusArgs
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

	chunkCount := 0
	if chunks, ok := store.Default.GetChunks(args.DocumentID); ok {
		chunkCount = len(chunks)
	}

	out, _ := json.Marshal(statusResult{
		DocumentID:   doc.ID,
		DocumentName: doc.Name,
		Status:       string(doc.Status),
		Error:        doc.Error,
		ChunkCount:   chunkCount,
		UpdatedAt:    doc.UpdatedAt,
	})
	return string(out), nil
}
