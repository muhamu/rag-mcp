package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	"intelligent-pipeline/mcp-database/db"
)

type searchArgs struct {
	Query      string `json:"query"`
	DocumentID string `json:"document_id"` // optional filter
	TopK       int    `json:"top_k"`
}

type searchResult struct {
	Query   string        `json:"query"`
	TopK    int           `json:"top_k"`
	Results []chunkResult `json:"results"`
}

type chunkResult struct {
	ChunkID      string  `json:"chunk_id"`
	DocumentID   string  `json:"document_id"`
	DocumentName string  `json:"document_name"`
	ChunkIndex   int     `json:"chunk_index"`
	Content      string  `json:"content"`
	TokenCount   int     `json:"token_count"`
	Rank         float64 `json:"rank"` // ts_rank score
}

// SearchChunks runs a full-text search against PostgreSQL tsvector index.
// It supports an optional per-document filter and a configurable top-k limit.
func SearchChunks(ctx context.Context, raw json.RawMessage) (string, error) {
	var args searchArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if args.Query == "" {
		return "", fmt.Errorf("query is required")
	}
	if args.TopK <= 0 {
		args.TopK = 5
	}
	if args.TopK > 20 {
		args.TopK = 20 // safety cap
	}

	// Try FTS first; fall back to ILIKE if FTS returns nothing.
	// FTS can miss when: query terms aren't in the tsvector (e.g. proper nouns,
	// non-English text, or very short tokens).
	results, err := runFTSQuery(ctx, args)
	if err != nil {
		return "", err
	}
	if len(results) == 0 {
		log.Printf("[search] FTS returned 0 results — falling back to ILIKE for %q", args.Query)
		results, err = runILIKEQuery(ctx, args)
		if err != nil {
			return "", err
		}
	}

	log.Printf("[search] query=%q doc_filter=%q → %d results", args.Query, args.DocumentID, len(results))

	out, _ := json.Marshal(searchResult{
		Query:   args.Query,
		TopK:    args.TopK,
		Results: results,
	})
	return string(out), nil
}

// ── helpers ───────────────────────────────────────────────────────────────────

func runFTSQuery(ctx context.Context, args searchArgs) ([]chunkResult, error) {
	var (
		q    string
		qargs []any
	)
	if args.DocumentID != "" {
		q = `
			SELECT c.id::text, c.document_id::text, d.name, c.chunk_index,
			       c.content, COALESCE(c.token_count,0),
			       ts_rank(to_tsvector('english', c.content), plainto_tsquery('english', $1))
			FROM chunks c JOIN documents d ON d.id = c.document_id
			WHERE c.document_id = $2
			  AND to_tsvector('english', c.content) @@ plainto_tsquery('english', $1)
			ORDER BY 7 DESC LIMIT $3`
		qargs = []any{args.Query, args.DocumentID, args.TopK}
	} else {
		q = `
			SELECT c.id::text, c.document_id::text, d.name, c.chunk_index,
			       c.content, COALESCE(c.token_count,0),
			       ts_rank(to_tsvector('english', c.content), plainto_tsquery('english', $1))
			FROM chunks c JOIN documents d ON d.id = c.document_id
			WHERE to_tsvector('english', c.content) @@ plainto_tsquery('english', $1)
			ORDER BY 7 DESC LIMIT $2`
		qargs = []any{args.Query, args.TopK}
	}
	return scanRows(ctx, q, qargs)
}

func runILIKEQuery(ctx context.Context, args searchArgs) ([]chunkResult, error) {
	pattern := "%" + args.Query + "%"
	var (
		q     string
		qargs []any
	)
	if args.DocumentID != "" {
		q = `
			SELECT c.id::text, c.document_id::text, d.name, c.chunk_index,
			       c.content, COALESCE(c.token_count,0),
			       1.0::float8
			FROM chunks c JOIN documents d ON d.id = c.document_id
			WHERE c.document_id = $2 AND c.content ILIKE $1
			LIMIT $3`
		qargs = []any{pattern, args.DocumentID, args.TopK}
	} else {
		q = `
			SELECT c.id::text, c.document_id::text, d.name, c.chunk_index,
			       c.content, COALESCE(c.token_count,0),
			       1.0::float8
			FROM chunks c JOIN documents d ON d.id = c.document_id
			WHERE c.content ILIKE $1
			LIMIT $2`
		qargs = []any{pattern, args.TopK}
	}
	return scanRows(ctx, q, qargs)
}

func scanRows(ctx context.Context, q string, args []any) ([]chunkResult, error) {
	rows, err := db.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("search query: %w", err)
	}
	defer rows.Close()

	var results []chunkResult
	for rows.Next() {
		var r chunkResult
		if err := rows.Scan(&r.ChunkID, &r.DocumentID, &r.DocumentName,
			&r.ChunkIndex, &r.Content, &r.TokenCount, &r.Rank); err != nil {
			return nil, fmt.Errorf("scan row: %w", err)
		}
		results = append(results, r)
	}
	return results, rows.Err()
}
