package handlers

import (
	"encoding/json"
	"net/http"
	"strings"

	"intelligent-pipeline/mcp-pipeline/store"
)

// ChunksExportHandler serves GET /chunks/{document_id}
// Used by mcp-database to fetch full chunk content server-to-server,
// bypassing Claude's context window entirely.
func ChunksExportHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Extract document_id from path: /chunks/{document_id}
	docID := strings.TrimPrefix(r.URL.Path, "/chunks/")
	if docID == "" {
		http.Error(w, "document_id required", http.StatusBadRequest)
		return
	}

	chunks, ok := store.Default.GetChunks(docID)
	if !ok {
		http.Error(w, "document not found or not yet chunked", http.StatusNotFound)
		return
	}

	doc, _ := store.Default.GetDocument(docID)
	meta, _ := store.Default.GetMetadata(docID)

	type exportPayload struct {
		DocumentID   string         `json:"document_id"`
		DocumentName string         `json:"document_name"`
		PageCount    int            `json:"page_count"`
		Language     string         `json:"language"`
		ChunkCount   int            `json:"chunk_count"`
		Chunks       []*store.Chunk `json:"chunks"`
	}

	payload := exportPayload{
		DocumentID: docID,
		ChunkCount: len(chunks),
		Chunks:     chunks,
	}
	if doc != nil {
		payload.DocumentName = doc.Name
	}
	if meta != nil {
		payload.PageCount = meta.PageCount
		payload.Language = meta.Language
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(payload)
}
