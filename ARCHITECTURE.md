# Intelligent Data Pipeline Agent
## Architecture & Implementation Guide

---

## Overview

A Claude Code-orchestrated agentic pipeline that ingests PDF documents, processes and chunks them via a Go backend, stores structured data in Supabase PostgreSQL, and exposes a conversational query interface through an ASP.NET frontend — all wired together via custom MCP (Model Context Protocol) servers.

---

## System Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                        USER INTERFACE                           │
│                    ASP.NET Core Frontend                        │
│          (Upload PDF / Chat Query / Pipeline Status)            │
└──────────────────────────┬──────────────────────────────────────┘
                           │ HTTP REST
┌──────────────────────────▼──────────────────────────────────────┐
│                     ASP.NET Core API                            │
│              (Auth, Request Routing, SSE Stream)                │
└──────────────────────────┬──────────────────────────────────────┘
                           │ HTTP / gRPC
┌──────────────────────────▼──────────────────────────────────────┐
│                    CLAUDE CODE (Orchestrator)                   │
│                                                                 │
│   - Receives task from ASP.NET API                              │
│   - Calls MCP tools to coordinate pipeline                      │
│   - Streams reasoning + status back to frontend                 │
└────────────┬──────────────────────────┬────────────────────────┘
             │ MCP Protocol             │ MCP Protocol
┌────────────▼────────────┐  ┌──────────▼────────────────────────┐
│   MCP Server: Pipeline  │  │     MCP Server: Database          │
│   (Go HTTP Server)      │  │     (Go HTTP Server)              │
│                         │  │                                   │
│ Tools:                  │  │ Tools:                            │
│ - ingest_pdf            │  │ - store_chunks                    │
│ - chunk_document        │  │ - search_chunks                   │
│ - extract_metadata      │  │ - get_document_list               │
│ - get_pipeline_status   │  │ - delete_document                 │
└─────────────────────────┘  └──────────────────────────────────-┘
             │                          │
             │ Go Internal Calls        │ pgx (PostgreSQL driver)
             │                          │
┌────────────▼─────────────────────────▼────────────────────────┐
│                    Supabase PostgreSQL                         │
│                                                               │
│  Tables:                                                      │
│  - documents    (id, name, status, metadata, created_at)      │
│  - chunks       (id, document_id, content, embedding, index)  │
│  - pipeline_log (id, document_id, step, status, message, ts)  │
└───────────────────────────────────────────────────────────────┘
```

---

## Directory Structure

```
intelligent-pipeline-agent/
│
├── ARCHITECTURE.md              # This file
│
├── frontend/                    # ASP.NET Core
│   ├── IntelligentPipeline.sln
│   └── IntelligentPipeline/
│       ├── Controllers/
│       │   ├── DocumentController.cs
│       │   └── QueryController.cs
│       ├── Services/
│       │   ├── ClaudeService.cs       # Claude API calls + SSE streaming
│       │   └── PipelineService.cs     # Communicate with Go MCP servers
│       ├── Models/
│       │   ├── DocumentModel.cs
│       │   └── QueryModel.cs
│       ├── Views/
│       │   ├── Home/Index.cshtml      # Upload + Chat UI
│       │   └── Shared/_Layout.cshtml
│       ├── wwwroot/
│       │   └── js/pipeline.js         # SSE client, file upload, chat
│       └── appsettings.json
│
├── mcp-pipeline/                # MCP Server 1 - Document Processing (Go)
│   ├── main.go
│   ├── handlers/
│   │   ├── ingest.go              # PDF ingestion entry point
│   │   ├── chunk.go               # Chunking logic
│   │   └── metadata.go            # Metadata extraction
│   ├── pdf/
│   │   └── extractor.go           # PDF text extraction (pdfcpu / unipdf)
│   ├── chunker/
│   │   └── chunker.go             # Sliding window chunker
│   └── go.mod
│
├── mcp-database/                # MCP Server 2 - Database Ops (Go)
│   ├── main.go
│   ├── handlers/
│   │   ├── store.go               # store_chunks tool
│   │   ├── search.go              # search_chunks tool (vector + keyword)
│   │   └── documents.go           # list, delete tools
│   ├── db/
│   │   └── supabase.go            # pgx connection pool to Supabase
│   └── go.mod
│
├── claude/                      # Claude orchestration config
│   ├── CLAUDE.md                 # Instructions for Claude Code
│   ├── mcp_config.json           # MCP server definitions
│   └── prompts/
│       ├── pipeline_orchestrator.md
│       └── query_agent.md
│
└── docker-compose.yml           # Run both MCP servers locally
```

---

## MCP Servers Specification

### MCP Server 1: Pipeline (`mcp-pipeline`) — Port 8081

Handles all document ingestion and processing. Exposes tools via HTTP POST following MCP JSON-RPC spec.

#### Tool: `ingest_pdf`
```json
{
  "name": "ingest_pdf",
  "description": "Receives a PDF file path or base64 content, extracts raw text, and returns document_id",
  "inputSchema": {
    "type": "object",
    "properties": {
      "file_path": { "type": "string", "description": "Absolute path to the PDF file" },
      "document_name": { "type": "string", "description": "Human-readable name for the document" }
    },
    "required": ["file_path", "document_name"]
  }
}
```

#### Tool: `chunk_document`
```json
{
  "name": "chunk_document",
  "description": "Splits extracted text into overlapping chunks optimized for retrieval",
  "inputSchema": {
    "type": "object",
    "properties": {
      "document_id": { "type": "string" },
      "chunk_size": { "type": "integer", "default": 512, "description": "Tokens per chunk" },
      "overlap": { "type": "integer", "default": 64, "description": "Overlapping tokens between chunks" }
    },
    "required": ["document_id"]
  }
}
```

#### Tool: `extract_metadata`
```json
{
  "name": "extract_metadata",
  "description": "Extracts metadata from a document: page count, title, author, language",
  "inputSchema": {
    "type": "object",
    "properties": {
      "document_id": { "type": "string" }
    },
    "required": ["document_id"]
  }
}
```

#### Tool: `get_pipeline_status`
```json
{
  "name": "get_pipeline_status",
  "description": "Returns current processing status of a document pipeline",
  "inputSchema": {
    "type": "object",
    "properties": {
      "document_id": { "type": "string" }
    },
    "required": ["document_id"]
  }
}
```

---

### MCP Server 2: Database (`mcp-database`) — Port 8082

Handles all Supabase PostgreSQL operations.

#### Tool: `store_chunks`
```json
{
  "name": "store_chunks",
  "description": "Stores processed chunks into Supabase PostgreSQL chunks table",
  "inputSchema": {
    "type": "object",
    "properties": {
      "document_id": { "type": "string" },
      "chunks": {
        "type": "array",
        "items": {
          "type": "object",
          "properties": {
            "index": { "type": "integer" },
            "content": { "type": "string" }
          }
        }
      }
    },
    "required": ["document_id", "chunks"]
  }
}
```

#### Tool: `search_chunks`
```json
{
  "name": "search_chunks",
  "description": "Full-text search across stored chunks, returns top-k relevant results",
  "inputSchema": {
    "type": "object",
    "properties": {
      "query": { "type": "string" },
      "document_id": { "type": "string", "description": "Optional: filter by document" },
      "top_k": { "type": "integer", "default": 5 }
    },
    "required": ["query"]
  }
}
```

#### Tool: `get_document_list`
```json
{
  "name": "get_document_list",
  "description": "Returns list of all ingested documents with their processing status",
  "inputSchema": {
    "type": "object",
    "properties": {}
  }
}
```

#### Tool: `delete_document`
```json
{
  "name": "delete_document",
  "description": "Deletes a document and all its chunks from the database",
  "inputSchema": {
    "type": "object",
    "properties": {
      "document_id": { "type": "string" }
    },
    "required": ["document_id"]
  }
}
```

---

## Database Schema (Supabase PostgreSQL)

```sql
-- Documents table
CREATE TABLE documents (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name        TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'pending',
    -- status: pending | processing | chunked | complete | error
    page_count  INTEGER,
    language    TEXT,
    metadata    JSONB,
    created_at  TIMESTAMPTZ DEFAULT NOW(),
    updated_at  TIMESTAMPTZ DEFAULT NOW()
);

-- Chunks table
CREATE TABLE chunks (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    document_id UUID REFERENCES documents(id) ON DELETE CASCADE,
    chunk_index INTEGER NOT NULL,
    content     TEXT NOT NULL,
    token_count INTEGER,
    created_at  TIMESTAMPTZ DEFAULT NOW()
);

-- Full-text search index
CREATE INDEX chunks_content_fts ON chunks USING gin(to_tsvector('english', content));

-- Pipeline log table
CREATE TABLE pipeline_log (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    document_id UUID REFERENCES documents(id) ON DELETE CASCADE,
    step        TEXT NOT NULL,
    status      TEXT NOT NULL,
    message     TEXT,
    created_at  TIMESTAMPTZ DEFAULT NOW()
);
```

---

## Claude Orchestration Config

### `claude/mcp_config.json`
```json
{
  "mcpServers": {
    "pipeline": {
      "type": "http",
      "url": "http://localhost:8081/mcp",
      "description": "PDF ingestion and chunking pipeline"
    },
    "database": {
      "type": "http",
      "url": "http://localhost:8082/mcp",
      "description": "Supabase PostgreSQL operations"
    }
  }
}
```

### `claude/CLAUDE.md`
```markdown
# Intelligent Data Pipeline Agent

You are an orchestrator for an intelligent document processing pipeline.

## Your available MCP tools:
- `pipeline.*` — for ingesting and chunking PDF documents
- `database.*` — for storing and querying chunks in PostgreSQL

## Pipeline workflow (always follow this order):
1. Call `pipeline.ingest_pdf` with the provided file path
2. Call `pipeline.extract_metadata` to get document info
3. Call `pipeline.chunk_document` to split into chunks
4. Call `database.store_chunks` to persist all chunks
5. Confirm completion and summarize what was processed

## Query workflow:
1. Call `database.search_chunks` with the user's question
2. Synthesize retrieved chunks into a coherent answer
3. Always cite which document and chunk index the answer came from

## Rules:
- Always log each step clearly so the user can follow progress
- If any step fails, report the exact error and stop the pipeline
- Never fabricate content — only answer from retrieved chunks
```

---

## Pipeline Flow (Step by Step)

```
1. User uploads PDF via ASP.NET frontend
2. ASP.NET API saves file to local temp storage
3. ASP.NET calls Claude API with task + MCP config
4. Claude calls mcp-pipeline.ingest_pdf → Go extracts raw text
5. Claude calls mcp-pipeline.extract_metadata → gets page count, language
6. Claude calls mcp-pipeline.chunk_document → Go runs sliding window chunker
7. Claude calls mcp-database.store_chunks → Go writes to Supabase
8. Claude streams completion status back to ASP.NET via SSE
9. User sees pipeline complete in frontend

--- QUERY MODE ---

1. User types question in chat UI
2. ASP.NET sends question to Claude via API
3. Claude calls mcp-database.search_chunks with query
4. Go runs full-text search on Supabase
5. Claude synthesizes answer from retrieved chunks
6. Answer streamed back to frontend via SSE
```

---

## Key Go Libraries

| Purpose | Library |
|---|---|
| PDF extraction | `github.com/pdfcpu/pdfcpu` |
| PostgreSQL driver | `github.com/jackc/pgx/v5` |
| HTTP server (MCP) | `net/http` (stdlib) |
| JSON handling | `encoding/json` (stdlib) |
| UUID generation | `github.com/google/uuid` |
| Environment config | `github.com/joho/godotenv` |

## Key ASP.NET Packages

| Purpose | Package |
|---|---|
| Claude API client | `Anthropic.SDK` |
| SSE streaming | Built-in `HttpResponse` |
| HTTP client (MCP) | `System.Net.Http.HttpClient` |
| Environment config | `Microsoft.Extensions.Configuration` |

---

## Environment Variables

```env
# Supabase
SUPABASE_URL=https://xxxx.supabase.co
SUPABASE_DB_URL=postgresql://postgres:[password]@db.xxxx.supabase.co:5432/postgres

# Claude
ANTHROPIC_API_KEY=sk-ant-...

# MCP Servers
MCP_PIPELINE_URL=http://localhost:8081/mcp
MCP_DATABASE_URL=http://localhost:8082/mcp

# ASP.NET
ASPNETCORE_ENVIRONMENT=Development
```

---

## Docker Compose (Local Dev)

```yaml
version: '3.8'

services:
  mcp-pipeline:
    build: ./mcp-pipeline
    ports:
      - "8081:8081"
    environment:
      - SUPABASE_DB_URL=${SUPABASE_DB_URL}
    volumes:
      - ./uploads:/tmp/uploads

  mcp-database:
    build: ./mcp-database
    ports:
      - "8082:8082"
    environment:
      - SUPABASE_DB_URL=${SUPABASE_DB_URL}

  frontend:
    build: ./frontend
    ports:
      - "5000:5000"
    environment:
      - ANTHROPIC_API_KEY=${ANTHROPIC_API_KEY}
      - MCP_PIPELINE_URL=http://mcp-pipeline:8081/mcp
      - MCP_DATABASE_URL=http://mcp-database:8082/mcp
    depends_on:
      - mcp-pipeline
      - mcp-database
```

---

## Demo Script (untuk Loom Video)

```
1. Buka terminal, jalankan: docker-compose up
2. Buka frontend di browser (localhost:5000)
3. Upload sample PDF
4. Tunjukin Claude Code di terminal mengeksekusi pipeline step by step
5. Saat pipeline selesai, ketik pertanyaan di chat UI
6. Tunjukin Claude mengambil chunk relevan dan menjawab
7. Highlight MCP server logs di terminal — tunjukin tool calls masuk
```
