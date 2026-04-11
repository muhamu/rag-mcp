package handlers

import (
	"encoding/json"
	"fmt"
	"log"

	"intelligent-pipeline/mcp-pipeline/chunker"
	"intelligent-pipeline/mcp-pipeline/store"
)

type chunkArgs struct {
	DocumentID string `json:"document_id"`
	ChunkSize  int    `json:"chunk_size"`
	Overlap    int    `json:"overlap"`
}

type chunkResult struct {
	DocumentID   string        `json:"document_id"`
	DocumentName string        `json:"document_name"`
	ChunkCount   int           `json:"chunk_count"`
	ChunkSize    int           `json:"chunk_size"`
	Overlap      int           `json:"overlap"`
	Status       string        `json:"status"`
	Chunks       []chunkSummary `json:"chunks"`
}

type chunkSummary struct {
	Index      int    `json:"index"`
	TokenCount int    `json:"token_count"`
	Preview    string `json:"preview"` // first 120 chars
}

// ChunkDocument is the handler for the chunk_document tool.
// It runs the sliding-window chunker over the document's raw text and
// persists the resulting chunks in the store for later retrieval.
func ChunkDocument(raw json.RawMessage) (string, error) {
	var args chunkArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if args.DocumentID == "" {
		return "", fmt.Errorf("document_id is required")
	}

	// Apply defaults when the caller omits them.
	if args.ChunkSize == 0 {
		args.ChunkSize = 512
	}
	if args.Overlap == 0 {
		args.Overlap = 64
	}

	doc, ok := store.Default.GetDocument(args.DocumentID)
	if !ok {
		return "", fmt.Errorf("document not found: %s", args.DocumentID)
	}
	if doc.RawText == "" {
		return "", fmt.Errorf("document has no extracted text — run ingest_pdf first")
	}

	store.Default.UpdateStatus(args.DocumentID, store.StatusProcessing, "")

	opts := &chunker.Options{
		ChunkSize: args.ChunkSize,
		Overlap:   args.Overlap,
	}
	chunks := chunker.SplitIntoChunks(doc.RawText, opts)

	// Persist chunks in the store.
	storeChunks := make([]*store.Chunk, len(chunks))
	summaries := make([]chunkSummary, len(chunks))
	for i, c := range chunks {
		storeChunks[i] = &store.Chunk{
			DocumentID: args.DocumentID,
			Index:      c.Index,
			Content:    c.Content,
			TokenCount: c.TokenCount,
		}
		preview := c.Content
		if len(preview) > 120 {
			preview = preview[:120] + "…"
		}
		summaries[i] = chunkSummary{
			Index:      c.Index,
			TokenCount: c.TokenCount,
			Preview:    preview,
		}
	}
	store.Default.SaveChunks(args.DocumentID, storeChunks)
	store.Default.UpdateStatus(args.DocumentID, store.StatusChunked, "")

	log.Printf("[chunk] document %s — %d chunks (size=%d, overlap=%d)", args.DocumentID, len(chunks), args.ChunkSize, args.Overlap)

	out, _ := json.Marshal(chunkResult{
		DocumentID:   args.DocumentID,
		DocumentName: doc.Name,
		ChunkCount:   len(chunks),
		ChunkSize:    args.ChunkSize,
		Overlap:      args.Overlap,
		Status:       string(store.StatusChunked),
		Chunks:       summaries,
	})
	return string(out), nil
}
