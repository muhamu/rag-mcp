package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"

	"intelligent-pipeline/mcp-database/db"
)

type forwardArgs struct {
	DocumentID string `json:"document_id"`
}

// pipelineExport mirrors the payload served by mcp-pipeline GET /chunks/{id}
type pipelineExport struct {
	DocumentID   string          `json:"document_id"`
	DocumentName string          `json:"document_name"`
	PageCount    int             `json:"page_count"`
	Language     string          `json:"language"`
	ChunkCount   int             `json:"chunk_count"`
	Chunks       []pipelineChunk `json:"chunks"`
}

type pipelineChunk struct {
	DocumentID string `json:"document_id"`
	Index      int    `json:"index"`
	Content    string `json:"content"`
	TokenCount int    `json:"token_count"`
}

// StoreChunksFromPipeline fetches full chunk content directly from the
// mcp-pipeline server and stores it in Supabase — no Claude context needed.
func StoreChunksFromPipeline(ctx context.Context, raw json.RawMessage) (string, error) {
	var args forwardArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if args.DocumentID == "" {
		return "", fmt.Errorf("document_id is required")
	}

	pipelineURL := os.Getenv("MCP_PIPELINE_URL")
	if pipelineURL == "" {
		pipelineURL = "http://localhost:8081"
	}
	// Strip /mcp suffix if present
	if len(pipelineURL) >= 4 && pipelineURL[len(pipelineURL)-4:] == "/mcp" {
		pipelineURL = pipelineURL[:len(pipelineURL)-4]
	}

	fetchURL := fmt.Sprintf("%s/chunks/%s", pipelineURL, args.DocumentID)
	log.Printf("[forward] fetching chunks from %s", fetchURL)

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, fetchURL, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch from pipeline: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("pipeline returned %s for document %s", resp.Status, args.DocumentID)
	}

	var export pipelineExport
	if err := json.NewDecoder(resp.Body).Decode(&export); err != nil {
		return "", fmt.Errorf("decode pipeline response: %w", err)
	}

	if len(export.Chunks) == 0 {
		return "", fmt.Errorf("no chunks available for document %s — run chunk_document first", args.DocumentID)
	}

	// Persist in Supabase inside a transaction
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	lang := export.Language
	if lang == "" {
		lang = "en"
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO documents (id, name, status, page_count, language, created_at, updated_at)
		VALUES ($1, $2, 'complete', $3, $4, NOW(), NOW())
		ON CONFLICT (id) DO UPDATE
		  SET name       = EXCLUDED.name,
		      status     = 'complete',
		      page_count = EXCLUDED.page_count,
		      language   = EXCLUDED.language,
		      updated_at = NOW()
	`, export.DocumentID, export.DocumentName, export.PageCount, lang)
	if err != nil {
		return "", fmt.Errorf("upsert document: %w", err)
	}

	_, err = tx.Exec(ctx, `DELETE FROM chunks WHERE document_id = $1`, export.DocumentID)
	if err != nil {
		return "", fmt.Errorf("delete old chunks: %w", err)
	}

	for _, c := range export.Chunks {
		_, err = tx.Exec(ctx, `
			INSERT INTO chunks (document_id, chunk_index, content, token_count, created_at)
			VALUES ($1, $2, $3, $4, NOW())
		`, export.DocumentID, c.Index, c.Content, c.TokenCount)
		if err != nil {
			return "", fmt.Errorf("insert chunk %d: %w", c.Index, err)
		}
	}

	_, _ = tx.Exec(ctx, `
		INSERT INTO pipeline_log (document_id, step, status, message, created_at)
		VALUES ($1, 'store_chunks_from_pipeline', 'complete', $2, NOW())
	`, export.DocumentID, fmt.Sprintf("Stored %d chunks via server-to-server transfer", len(export.Chunks)))

	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("commit: %w", err)
	}

	log.Printf("[forward] document %s — %d chunks stored", export.DocumentID, len(export.Chunks))

	out, _ := json.Marshal(map[string]any{
		"document_id":   export.DocumentID,
		"document_name": export.DocumentName,
		"chunks_stored": len(export.Chunks),
		"language":      lang,
		"page_count":    export.PageCount,
		"status":        "complete",
	})
	return string(out), nil
}
