package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"intelligent-pipeline/mcp-database/db"
)

// ─── get_document_list ────────────────────────────────────────────────────────

type documentEntry struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Status     string    `json:"status"`
	PageCount  int       `json:"page_count"`
	Language   string    `json:"language"`
	ChunkCount int       `json:"chunk_count"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type documentListResult struct {
	Count     int             `json:"count"`
	Documents []documentEntry `json:"documents"`
}

// GetDocumentList returns all documents with their chunk counts.
func GetDocumentList(ctx context.Context, _ json.RawMessage) (string, error) {
	rows, err := db.Pool.Query(ctx, `
		SELECT
			d.id::text,
			d.name,
			d.status,
			COALESCE(d.page_count, 0),
			COALESCE(d.language, ''),
			COUNT(c.id)::int AS chunk_count,
			d.created_at,
			d.updated_at
		FROM documents d
		LEFT JOIN chunks c ON c.document_id = d.id
		GROUP BY d.id
		ORDER BY d.created_at DESC
	`)
	if err != nil {
		return "", fmt.Errorf("list documents: %w", err)
	}
	defer rows.Close()

	var docs []documentEntry
	for rows.Next() {
		var e documentEntry
		if err := rows.Scan(
			&e.ID, &e.Name, &e.Status, &e.PageCount,
			&e.Language, &e.ChunkCount, &e.CreatedAt, &e.UpdatedAt,
		); err != nil {
			return "", fmt.Errorf("scan document row: %w", err)
		}
		docs = append(docs, e)
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("iterate documents: %w", err)
	}

	if docs == nil {
		docs = []documentEntry{} // return empty array, not null
	}

	log.Printf("[documents] list — %d documents", len(docs))

	out, _ := json.Marshal(documentListResult{
		Count:     len(docs),
		Documents: docs,
	})
	return string(out), nil
}

// ─── delete_document ─────────────────────────────────────────────────────────

type deleteArgs struct {
	DocumentID string `json:"document_id"`
}

type deleteResult struct {
	DocumentID  string    `json:"document_id"`
	Deleted     bool      `json:"deleted"`
	ChunksGone  int64     `json:"chunks_deleted"`
	Timestamp   time.Time `json:"timestamp"`
}

// DeleteDocument removes a document and its chunks via ON DELETE CASCADE.
func DeleteDocument(ctx context.Context, raw json.RawMessage) (string, error) {
	var args deleteArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if args.DocumentID == "" {
		return "", fmt.Errorf("document_id is required")
	}

	// Count chunks first (they will cascade-delete with the document).
	var chunkCount int64
	db.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM chunks WHERE document_id = $1`, args.DocumentID,
	).Scan(&chunkCount)

	tag, err := db.Pool.Exec(ctx,
		`DELETE FROM documents WHERE id = $1`, args.DocumentID,
	)
	if err != nil {
		return "", fmt.Errorf("delete document: %w", err)
	}

	deleted := tag.RowsAffected() > 0
	if !deleted {
		return "", fmt.Errorf("document not found: %s", args.DocumentID)
	}

	log.Printf("[documents] deleted %s (%d chunks removed)", args.DocumentID, chunkCount)

	out, _ := json.Marshal(deleteResult{
		DocumentID:  args.DocumentID,
		Deleted:     true,
		ChunksGone:  chunkCount,
		Timestamp:   time.Now(),
	})
	return string(out), nil
}
