package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"intelligent-pipeline/mcp-database/db"
)

type storeArgs struct {
	DocumentID   string       `json:"document_id"`
	DocumentName string       `json:"document_name"`
	Language     string       `json:"language"`
	PageCount    int          `json:"page_count"`
	Chunks       []chunkInput `json:"chunks"`
}

type chunkInput struct {
	Index      int    `json:"index"`
	Content    string `json:"content"`
	TokenCount int    `json:"token_count"`
}

type storeResult struct {
	DocumentID   string    `json:"document_id"`
	DocumentName string    `json:"document_name"`
	ChunksStored int       `json:"chunks_stored"`
	Status       string    `json:"status"`
	Timestamp    time.Time `json:"timestamp"`
}

// StoreChunks upserts the document record and bulk-inserts all chunks into
// Supabase using a single COPY-style batch insert for efficiency.
func StoreChunks(ctx context.Context, raw json.RawMessage) (string, error) {
	var args storeArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if args.DocumentID == "" {
		return "", fmt.Errorf("document_id is required")
	}
	if args.DocumentName == "" {
		return "", fmt.Errorf("document_name is required")
	}
	if len(args.Chunks) == 0 {
		return "", fmt.Errorf("chunks array is empty")
	}

	if args.Language == "" {
		args.Language = "en"
	}

	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	// Upsert the document record.
	_, err = tx.Exec(ctx, `
		INSERT INTO documents (id, name, status, page_count, language, created_at, updated_at)
		VALUES ($1, $2, 'complete', $3, $4, NOW(), NOW())
		ON CONFLICT (id) DO UPDATE
		  SET name       = EXCLUDED.name,
		      status     = 'complete',
		      page_count = EXCLUDED.page_count,
		      language   = EXCLUDED.language,
		      updated_at = NOW()
	`, args.DocumentID, args.DocumentName, args.PageCount, args.Language)
	if err != nil {
		return "", fmt.Errorf("upsert document: %w", err)
	}

	// Delete existing chunks for this document before re-inserting
	// (idempotent re-processing support).
	_, err = tx.Exec(ctx, `DELETE FROM chunks WHERE document_id = $1`, args.DocumentID)
	if err != nil {
		return "", fmt.Errorf("delete old chunks: %w", err)
	}

	// Bulk-insert chunks.
	for _, c := range args.Chunks {
		_, err = tx.Exec(ctx, `
			INSERT INTO chunks (document_id, chunk_index, content, token_count, created_at)
			VALUES ($1, $2, $3, $4, NOW())
		`, args.DocumentID, c.Index, c.Content, c.TokenCount)
		if err != nil {
			return "", fmt.Errorf("insert chunk %d: %w", c.Index, err)
		}
	}

	// Log the pipeline step.
	_, err = tx.Exec(ctx, `
		INSERT INTO pipeline_log (document_id, step, status, message, created_at)
		VALUES ($1, 'store_chunks', 'complete', $2, NOW())
	`, args.DocumentID, fmt.Sprintf("Stored %d chunks", len(args.Chunks)))
	if err != nil {
		// Non-fatal — log and continue.
		log.Printf("[store] warning: could not write pipeline_log: %v", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("commit transaction: %w", err)
	}

	log.Printf("[store] document %s — %d chunks stored", args.DocumentID, len(args.Chunks))

	out, _ := json.Marshal(storeResult{
		DocumentID:   args.DocumentID,
		DocumentName: args.DocumentName,
		ChunksStored: len(args.Chunks),
		Status:       "complete",
		Timestamp:    time.Now(),
	})
	return string(out), nil
}
