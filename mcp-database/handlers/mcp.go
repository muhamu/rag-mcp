// Package handlers implements the MCP (Model Context Protocol) JSON-RPC 2.0
// transport for the database server.
package handlers

import (
	"context"
	"encoding/json"
	"log"
	"net/http"

	"intelligent-pipeline/mcp-database/db"
)

// ─── JSON-RPC 2.0 ─────────────────────────────────────────────────────────────

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string  `json:"jsonrpc"`
	ID      any     `json:"id"`
	Result  any     `json:"result,omitempty"`
	Error   *rpcErr `json:"error,omitempty"`
}

type rpcErr struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// ─── MCP types ────────────────────────────────────────────────────────────────

type toolsListResult struct {
	Tools []toolDef `json:"tools"`
}

type toolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type toolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type toolCallResult struct {
	Content []contentBlock `json:"content"`
}

type contentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// ─── Tool catalogue ──────────────────────────────────────────────────────────

var tools = []toolDef{
	{
		Name:        "store_chunks",
		Description: "Stores processed chunks from the pipeline into Supabase PostgreSQL. Creates a document record if it does not already exist.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"document_id":   map[string]any{"type": "string", "description": "Document UUID from the pipeline server"},
				"document_name": map[string]any{"type": "string", "description": "Human-readable document name"},
				"language":      map[string]any{"type": "string", "description": "Detected language code, e.g. 'en' or 'id'"},
				"page_count":    map[string]any{"type": "integer", "description": "Number of pages in the source PDF"},
				"chunks": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"index":       map[string]any{"type": "integer"},
							"content":     map[string]any{"type": "string"},
							"token_count": map[string]any{"type": "integer"},
						},
						"required": []string{"index", "content"},
					},
				},
			},
			"required": []string{"document_id", "document_name", "chunks"},
		},
	},
	{
		Name:        "search_chunks",
		Description: "Full-text search across stored chunks using PostgreSQL tsvector. Returns the top-k most relevant results with their source document.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query":       map[string]any{"type": "string", "description": "Search query string"},
				"document_id": map[string]any{"type": "string", "description": "Optional: restrict search to one document"},
				"top_k":       map[string]any{"type": "integer", "default": 5, "description": "Maximum results to return"},
			},
			"required": []string{"query"},
		},
	},
	{
		Name:        "get_document_list",
		Description: "Returns a list of all ingested documents with their status, chunk count, language, and timestamps.",
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		},
	},
	{
		Name:        "delete_document",
		Description: "Deletes a document and all its chunks from the database (cascading delete).",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"document_id": map[string]any{"type": "string", "description": "Document UUID to delete"},
			},
			"required": []string{"document_id"},
		},
	},
	{
		Name:        "store_chunks_from_pipeline",
		Description: "Fetches full chunk content directly from the pipeline server and stores it in Supabase. Use this instead of store_chunks after chunk_document — it transfers data server-to-server without passing chunks through Claude.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"document_id": map[string]any{"type": "string", "description": "Document UUID returned by chunk_document"},
			},
			"required": []string{"document_id"},
		},
	},
}

// ─── HTTP handlers ────────────────────────────────────────────────────────────

func MCPHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req rpcRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, nil, -32700, "parse error: "+err.Error())
		return
	}

	log.Printf("[mcp-database] ← %s (id=%v)", req.Method, req.ID)

	var result any
	var rpcError *rpcErr

	switch req.Method {
	case "initialize":
		result = map[string]any{
			"protocolVersion": "2024-11-05",
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "mcp-database", "version": "1.0.0"},
		}
	case "notifications/initialized":
		w.WriteHeader(http.StatusNoContent)
		return
	case "tools/list":
		result = toolsListResult{Tools: tools}
	case "tools/call":
		result, rpcError = dispatchTool(r.Context(), req.Params)
	default:
		rpcError = &rpcErr{Code: -32601, Message: "method not found: " + req.Method}
	}

	resp := rpcResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result:  result,
		Error:   rpcError,
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func HealthHandler(w http.ResponseWriter, r *http.Request) {
	status := "ok"
	if err := db.Ping(r.Context()); err != nil {
		status = "degraded: " + err.Error()
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"status":  status,
		"service": "mcp-database",
	})
}

// ─── Tool dispatcher ─────────────────────────────────────────────────────────

func dispatchTool(ctx context.Context, raw json.RawMessage) (any, *rpcErr) {
	var params toolCallParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, &rpcErr{Code: -32602, Message: "invalid params: " + err.Error()}
	}

	var (
		text string
		err  error
	)

	switch params.Name {
	case "store_chunks":
		text, err = StoreChunks(ctx, params.Arguments)
	case "search_chunks":
		text, err = SearchChunks(ctx, params.Arguments)
	case "get_document_list":
		text, err = GetDocumentList(ctx, params.Arguments)
	case "delete_document":
		text, err = DeleteDocument(ctx, params.Arguments)
	case "store_chunks_from_pipeline":
		text, err = StoreChunksFromPipeline(ctx, params.Arguments)
	default:
		return nil, &rpcErr{Code: -32601, Message: "unknown tool: " + params.Name}
	}

	if err != nil {
		return nil, &rpcErr{Code: -32000, Message: err.Error()}
	}

	return toolCallResult{
		Content: []contentBlock{{Type: "text", Text: text}},
	}, nil
}

func writeError(w http.ResponseWriter, id any, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &rpcErr{Code: code, Message: msg},
	})
}
