# Intelligent Data Pipeline Agent

A RAG system built on top of Claude Code with two custom MCP servers. Upload a PDF, ask a question, get an answer grounded in the actual document content.

No hallucinations. No vague summaries. Claude only speaks from what's in the chunks.

---

## What it does

You upload a PDF through the ASP.NET frontend. Claude Code picks it up, calls the MCP pipeline server to extract and chunk the text, then calls the MCP database server to store everything in Supabase. When you type a question, Claude does a full-text search on those stored chunks and synthesizes an answer from what it finds — streaming back to the UI via SSE the whole time.

The two MCP servers are written in Go. The orchestration logic lives entirely in Claude Code via `CLAUDE.md` and `mcp_config.json`.

---

## Architecture

```
ASP.NET Core Frontend
       │ HTTP REST
ASP.NET Core API (Auth, SSE Streaming)
       │
Claude Code (Orchestrator)
       │
       ├── MCP Server: mcp-pipeline (Go, port 8081)
       │   ├── ingest_pdf
       │   ├── chunk_document
       │   ├── extract_metadata
       │   └── get_pipeline_status
       │
       └── MCP Server: mcp-database (Go, port 8082)
           ├── store_chunks
           ├── search_chunks
           ├── get_document_list
           └── delete_document
                   │
            Supabase PostgreSQL
            (documents, chunks, pipeline_log)
```

Full architecture breakdown ada di [`ARCHITECTURE.md`](./ARCHITECTURE.md).

---

## Tech Stack

| Layer | Tech |
|---|---|
| Orchestrator | Claude Code (claude-3-5-sonnet) |
| MCP Servers | Go (`net/http`, `pgx/v5`, `pdfcpu`) |
| Frontend | ASP.NET Core MVC |
| Database | Supabase PostgreSQL |
| Streaming | SSE (Server-Sent Events) |
| Local Dev | Docker Compose |

---

## Project Structure

```
rag-mcp/
├── frontend/          # ASP.NET Core — upload UI + chat interface
├── mcp-pipeline/      # MCP Server 1 — PDF ingestion & chunking (Go)
├── mcp-database/      # MCP Server 2 — Supabase read/write ops (Go)
├── .claude/           # Claude Code config & prompts
├── .env.example
├── docker-compose.yml
└── ARCHITECTURE.md
```

---

## Getting Started

### Prerequisites

- Go 1.21+
- .NET 8 SDK
- Docker & Docker Compose
- Supabase project (free tier works)
- Anthropic API key

### Setup

**1. Clone dan copy env**

```bash
git clone https://github.com/muhamu/rag-mcp.git
cd rag-mcp
cp .env.example .env
```

**2. Isi `.env`**

```env
SUPABASE_DB_URL=postgresql://postgres:[password]@db.xxxx.supabase.co:5432/postgres
ANTHROPIC_API_KEY=sk-ant-...
MCP_PIPELINE_URL=http://localhost:8081/mcp
MCP_DATABASE_URL=http://localhost:8082/mcp
```

**3. Jalankan database migration di Supabase SQL editor**

```sql
CREATE TABLE documents (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name        TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'pending',
    page_count  INTEGER,
    language    TEXT,
    metadata    JSONB,
    created_at  TIMESTAMPTZ DEFAULT NOW(),
    updated_at  TIMESTAMPTZ DEFAULT NOW()
);

CREATE TABLE chunks (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    document_id UUID REFERENCES documents(id) ON DELETE CASCADE,
    chunk_index INTEGER NOT NULL,
    content     TEXT NOT NULL,
    token_count INTEGER,
    created_at  TIMESTAMPTZ DEFAULT NOW()
);

CREATE INDEX chunks_content_fts ON chunks USING gin(to_tsvector('english', content));

CREATE TABLE pipeline_log (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    document_id UUID REFERENCES documents(id) ON DELETE CASCADE,
    step        TEXT NOT NULL,
    status      TEXT NOT NULL,
    message     TEXT,
    created_at  TIMESTAMPTZ DEFAULT NOW()
);
```

**4. Jalankan semua service**

```bash
docker-compose up
```

Frontend bisa diakses di `http://localhost:5000`.

---

## How the Pipeline Works

Upload → ingest → chunk → store → query. Semua step di-log ke `pipeline_log` table dan di-stream ke UI real-time.

```
1. User upload PDF via frontend
2. ASP.NET simpan file ke temp storage
3. Claude Code dipanggil via Anthropic API
4. Claude call mcp-pipeline.ingest_pdf → Go ekstrak raw text
5. Claude call mcp-pipeline.extract_metadata → page count, language
6. Claude call mcp-pipeline.chunk_document → sliding window, 512 tokens, 64 overlap
7. Claude call mcp-database.store_chunks → tulis ke Supabase
8. Status di-stream balik ke frontend via SSE

--- Query mode ---
1. User ketik pertanyaan
2. Claude call mcp-database.search_chunks (full-text search)
3. Claude synthesize jawaban dari chunk yang relevan
4. Jawaban di-stream ke UI
```

Chunking pakai sliding window dengan 64-token overlap antar chunk supaya konteks tidak putus di tengah kalimat.

---

## MCP Server Tools

### `mcp-pipeline` (port 8081)

| Tool | Description |
|---|---|
| `ingest_pdf` | Ekstrak raw text dari PDF |
| `chunk_document` | Split teks jadi overlapping chunks |
| `extract_metadata` | Ambil page count, language, title |
| `get_pipeline_status` | Cek status processing per document |

### `mcp-database` (port 8082)

| Tool | Description |
|---|---|
| `store_chunks` | Simpan chunks ke Supabase |
| `search_chunks` | Full-text search, return top-k |
| `get_document_list` | List semua dokumen yang sudah diproses |
| `delete_document` | Hapus dokumen beserta semua chunk-nya |

---

## Notes

RAG-nya saat ini pakai full-text search PostgreSQL, bukan vector similarity. Cukup untuk dokumen structured. Kalau mau vector search (cosine similarity), tinggal swap `search_chunks` dengan pgvector — schema-nya sudah disiapkan kolom `embedding` di tabel `chunks`.

MCP server-nya stateless. Semua state ada di Supabase. Bisa scale horizontal tanpa masalah.

---

## License

MIT
