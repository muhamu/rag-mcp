// Package handlers implements the MCP (Model Context Protocol) JSON-RPC 2.0
// transport over HTTP for the pipeline server.
package handlers

import (
	"encoding/json"
	"log"
	"net/http"
)

// ─── JSON-RPC 2.0 types ──────────────────────────────────────────────────────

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

// ─── MCP message types ───────────────────────────────────────────────────────

type initializeParams struct {
	ProtocolVersion string `json:"protocolVersion"`
	ClientInfo      struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"clientInfo"`
}

type initializeResult struct {
	ProtocolVersion string `json:"protocolVersion"`
	Capabilities    struct {
		Tools map[string]any `json:"tools"`
	} `json:"capabilities"`
	ServerInfo struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"serverInfo"`
}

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
		Name:        "ingest_pdf",
		Description: "Receives a PDF file path, extracts raw text, creates a document record, and returns the document_id.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"file_path":     map[string]any{"type": "string", "description": "Absolute path to the PDF file"},
				"document_name": map[string]any{"type": "string", "description": "Human-readable document name"},
			},
			"required": []string{"file_path", "document_name"},
		},
	},
	{
		Name:        "extract_metadata",
		Description: "Extracts metadata from an already-ingested document: page count, title, author, language, word count.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"document_id": map[string]any{"type": "string", "description": "Document UUID returned by ingest_pdf"},
			},
			"required": []string{"document_id"},
		},
	},
	{
		Name:        "chunk_document",
		Description: "Splits an ingested document into overlapping text chunks optimised for retrieval.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"document_id": map[string]any{"type": "string", "description": "Document UUID returned by ingest_pdf"},
				"chunk_size":  map[string]any{"type": "integer", "default": 512, "description": "Target tokens per chunk"},
				"overlap":     map[string]any{"type": "integer", "default": 64, "description": "Overlapping tokens between chunks"},
			},
			"required": []string{"document_id"},
		},
	},
	{
		Name:        "get_pipeline_status",
		Description: "Returns the current processing status of a document (pending|processing|chunked|complete|error).",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"document_id": map[string]any{"type": "string", "description": "Document UUID"},
			},
			"required": []string{"document_id"},
		},
	},
}

// ─── HTTP handlers ───────────────────────────────────────────────────────────

// MCPHandler is the single HTTP endpoint that handles all MCP JSON-RPC traffic.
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

	log.Printf("[mcp-pipeline] ← %s (id=%v)", req.Method, req.ID)

	var result any
	var rpcError *rpcErr

	switch req.Method {
	case "initialize":
		result, rpcError = handleInitialize(req.Params)
	case "notifications/initialized":
		// Client notification — no response needed.
		w.WriteHeader(http.StatusNoContent)
		return
	case "tools/list":
		result = toolsListResult{Tools: tools}
	case "tools/call":
		result, rpcError = handleToolCall(req.Params)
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

// HealthHandler returns a simple health check.
func HealthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"status":  "ok",
		"service": "mcp-pipeline",
	})
}

// ─── Method handlers ─────────────────────────────────────────────────────────

func handleInitialize(_ json.RawMessage) (any, *rpcErr) {
	var result initializeResult
	result.ProtocolVersion = "2024-11-05"
	result.Capabilities.Tools = map[string]any{}
	result.ServerInfo.Name = "mcp-pipeline"
	result.ServerInfo.Version = "1.0.0"
	return result, nil
}

func handleToolCall(raw json.RawMessage) (any, *rpcErr) {
	var params toolCallParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, &rpcErr{Code: -32602, Message: "invalid params: " + err.Error()}
	}

	var (
		text string
		err  error
	)

	switch params.Name {
	case "ingest_pdf":
		text, err = IngestPDF(params.Arguments)
	case "extract_metadata":
		text, err = ExtractMetadata(params.Arguments)
	case "chunk_document":
		text, err = ChunkDocument(params.Arguments)
	case "get_pipeline_status":
		text, err = GetPipelineStatus(params.Arguments)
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

// ─── helpers ─────────────────────────────────────────────────────────────────

func writeError(w http.ResponseWriter, id any, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &rpcErr{Code: code, Message: msg},
	})
}
