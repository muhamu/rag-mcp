using System.Runtime.CompilerServices;
using System.Text;
using System.Text.Json;
using System.Text.Json.Nodes;
using IntelligentPipeline.Models;

namespace IntelligentPipeline.Services;

/// <summary>
/// Calls the Anthropic Messages API and runs the MCP agentic loop:
/// Claude → tool_use → MCP server → tool_result → Claude → … → final answer.
/// </summary>
public class ClaudeService(
    IHttpClientFactory factory,
    IConfiguration config,
    McpClient mcp,
    ILogger<ClaudeService> logger)
{
    private const string AnthropicEndpoint = "https://api.anthropic.com/v1/messages";
    private const string AnthropicVersion = "2023-06-01";

    private string ApiKey =>
        config["Anthropic:ApiKey"] ?? throw new InvalidOperationException("Anthropic:ApiKey is not configured.");
    private string Model => config["Anthropic:Model"] ?? "claude-sonnet-4-6";
    private int MaxTokens => int.TryParse(config["Anthropic:MaxTokens"], out var v) ? v : 4096;

    // ── Tool definitions (mirror of Go MCP tool catalogue) ────────────────────

    private static readonly JsonArray PipelineTools = JsonNode.Parse("""
    [
      {
        "name": "ingest_pdf",
        "description": "Receives a PDF file path, extracts raw text, creates a document record, and returns the document_id.",
        "input_schema": {
          "type": "object",
          "properties": {
            "file_path":     { "type": "string" },
            "document_name": { "type": "string" }
          },
          "required": ["file_path", "document_name"]
        }
      },
      {
        "name": "extract_metadata",
        "description": "Extracts metadata from an already-ingested document: page count, title, author, language.",
        "input_schema": {
          "type": "object",
          "properties": { "document_id": { "type": "string" } },
          "required": ["document_id"]
        }
      },
      {
        "name": "chunk_document",
        "description": "Splits an ingested document into overlapping text chunks optimised for retrieval.",
        "input_schema": {
          "type": "object",
          "properties": {
            "document_id": { "type": "string" },
            "chunk_size":  { "type": "integer" },
            "overlap":     { "type": "integer" }
          },
          "required": ["document_id"]
        }
      },
      {
        "name": "get_pipeline_status",
        "description": "Returns the current processing status of a document.",
        "input_schema": {
          "type": "object",
          "properties": { "document_id": { "type": "string" } },
          "required": ["document_id"]
        }
      },
      {
        "name": "store_chunks_from_pipeline",
        "description": "Transfers full chunk content directly from the pipeline server to Supabase (server-to-server). Always use this instead of store_chunks after chunk_document — it handles any document size without passing data through the model.",
        "input_schema": {
          "type": "object",
          "properties": {
            "document_id": { "type": "string", "description": "Document UUID returned by chunk_document" }
          },
          "required": ["document_id"]
        }
      }
    ]
    """)!.AsArray();

    private static readonly JsonArray DatabaseTools = JsonNode.Parse("""
    [
      {
        "name": "search_chunks",
        "description": "Full-text search across stored chunks. Returns top-k most relevant results.",
        "input_schema": {
          "type": "object",
          "properties": {
            "query":       { "type": "string" },
            "document_id": { "type": "string" },
            "top_k":       { "type": "integer" }
          },
          "required": ["query"]
        }
      },
      {
        "name": "get_document_list",
        "description": "Returns a list of all ingested documents.",
        "input_schema": { "type": "object", "properties": {} }
      },
      {
        "name": "delete_document",
        "description": "Deletes a document and all its chunks.",
        "input_schema": {
          "type": "object",
          "properties": { "document_id": { "type": "string" } },
          "required": ["document_id"]
        }
      }
    ]
    """)!.AsArray();

    // ── System prompts ────────────────────────────────────────────────────────

    private const string PipelineSystemPrompt = """
        You are a document pipeline orchestrator.
        Your job is to ingest a PDF and store it in the database by calling tools in this exact order:
        1. ingest_pdf                  — extract raw text, returns document_id
        2. extract_metadata            — get page count, language, title
        3. chunk_document              — split into chunks, returns document_id and chunk_count
        4. store_chunks_from_pipeline  — pass only the document_id; the servers handle the transfer

        Rules:
        - Call tools immediately, one at a time, in order.
        - For step 4, call store_chunks_from_pipeline with ONLY the document_id from step 3.
        - Never pass chunks data manually — store_chunks_from_pipeline fetches them automatically.
        - After step 4 completes, reply with a brief summary (document_id, chunk count, language).
        - Never fabricate data.
        """;

    private const string QuerySystemPrompt = """
        You are a RAG (Retrieval-Augmented Generation) assistant.
        To answer the user's question, call search_chunks with their query.
        Then synthesise a clear answer from the returned chunks.
        Always cite which document and chunk index each piece of information came from.
        If no relevant chunks are found, say so honestly.
        """;

    // ── Public API ────────────────────────────────────────────────────────────

    /// <summary>
    /// Runs the PDF ingestion pipeline via Claude + MCP tools.
    /// Yields SSE events: status, tool_call, tool_result, text, done, error.
    /// </summary>
    public IAsyncEnumerable<PipelineEvent> RunPipelineAsync(
        string filePath,
        string documentName,
        CancellationToken ct) =>
        RunAgentLoopAsync(
            PipelineSystemPrompt,
            $"Ingest and store this PDF document.\nFile path: {filePath}\nDocument name: {documentName}",
            PipelineTools,
            ct);

    /// <summary>
    /// Answers the user's question via Claude + search_chunks.
    /// Yields SSE events: status, tool_call, tool_result, text, done, error.
    /// </summary>
    public IAsyncEnumerable<PipelineEvent> RunQueryAsync(
        string question,
        string? documentId,
        CancellationToken ct)
    {
        var userMessage = string.IsNullOrEmpty(documentId)
            ? question
            : $"{question}\n\n(Restrict search to document_id: {documentId})";

        return RunAgentLoopAsync(
            QuerySystemPrompt,
            userMessage,
            DatabaseTools,
            ct);
    }

    // ── Agentic loop ──────────────────────────────────────────────────────────

    private async IAsyncEnumerable<PipelineEvent> RunAgentLoopAsync(
        string systemPrompt,
        string userMessage,
        JsonArray tools,
        [EnumeratorCancellation] CancellationToken ct)
    {
        var messages = new JsonArray
        {
            new JsonObject { ["role"] = "user", ["content"] = userMessage }
        };

        yield return new PipelineEvent("status", "Connecting to Claude…");

        for (var turn = 0; turn < 15; turn++) // max 15 turns safety limit
        {
            JsonNode? response;
            Exception? claudeEx = null;
            try
            {
                response = await CallClaudeAsync(systemPrompt, messages, tools, ct);
            }
            catch (Exception ex)
            {
                claudeEx = ex;
                response = null;
            }
            if (claudeEx is not null)
            {
                yield return new PipelineEvent("error", claudeEx.Message);
                yield break;
            }

            var content = response?["content"]?.AsArray() ?? [];
            var stopReason = response?["stop_reason"]?.GetValue<string>();

            // --- Stream text blocks immediately ---
            foreach (var block in content)
            {
                if (block?["type"]?.GetValue<string>() == "text")
                {
                    var text = block["text"]?.GetValue<string>() ?? "";
                    if (!string.IsNullOrWhiteSpace(text))
                        yield return new PipelineEvent("text", text);
                }
            }

            // --- Collect tool_use blocks ---
            var toolUseBlocks = content
                .Where(b => b?["type"]?.GetValue<string>() == "tool_use")
                .ToList();

            if (!toolUseBlocks.Any() || stopReason == "end_turn")
                break;

            // Append assistant message to history
            messages.Add(new JsonObject
            {
                ["role"] = "assistant",
                ["content"] = JsonNode.Parse(content.ToJsonString())!
            });

            // --- Execute each tool call ---
            var toolResults = new JsonArray();
            foreach (var toolUse in toolUseBlocks)
            {
                var toolName = toolUse?["name"]?.GetValue<string>() ?? "";
                var toolId = toolUse?["id"]?.GetValue<string>() ?? "";
                // DeepClone so the node is detached from the Claude response tree;
                // assigning an owned JsonNode to a new JsonObject throws
                // "The node already has a parent".
                var toolInput = (toolUse?["input"]?.DeepClone() as JsonNode) ?? new JsonObject();

                yield return new PipelineEvent("tool_call", $"Calling {toolName}…");
                logger.LogInformation("[claude] tool_use → {Tool}", toolName);

                string toolResult;
                string? toolError = null;
                try
                {
                    toolResult = await mcp.CallToolAsync(toolName, toolInput, ct);
                }
                catch (Exception ex)
                {
                    toolResult = JsonSerializer.Serialize(new { error = ex.Message });
                    toolError = $"{toolName} failed: {ex.Message}";
                }
                if (toolError is not null)
                    yield return new PipelineEvent("error", toolError);

                yield return new PipelineEvent("tool_result", $"{toolName} → {Truncate(toolResult, 200)}");

                toolResults.Add(new JsonObject
                {
                    ["type"] = "tool_result",
                    ["tool_use_id"] = toolId,
                    ["content"] = toolResult
                });
            }

            // Append tool results as a user turn
            messages.Add(new JsonObject
            {
                ["role"] = "user",
                ["content"] = toolResults
            });
        }

        yield return new PipelineEvent("done", "Complete");
    }

    // ── HTTP call to Anthropic API ────────────────────────────────────────────

    private async Task<JsonNode?> CallClaudeAsync(
        string systemPrompt,
        JsonArray messages,
        JsonArray tools,
        CancellationToken ct)
    {
        var body = new JsonObject
        {
            ["model"] = Model,
            ["max_tokens"] = MaxTokens,
            ["system"] = systemPrompt,
            ["tools"] = JsonNode.Parse(tools.ToJsonString()),
            ["messages"] = JsonNode.Parse(messages.ToJsonString())
        };

        var client = factory.CreateClient();
        client.DefaultRequestHeaders.TryAddWithoutValidation("x-api-key", ApiKey);
        client.DefaultRequestHeaders.TryAddWithoutValidation("anthropic-version", AnthropicVersion);

        var httpResponse = await client.PostAsync(
            AnthropicEndpoint,
            new StringContent(body.ToJsonString(), Encoding.UTF8, "application/json"),
            ct);

        var json = await httpResponse.Content.ReadAsStringAsync(ct);

        if (!httpResponse.IsSuccessStatusCode)
        {
            logger.LogError("[claude] API error {Status}: {Body}", httpResponse.StatusCode, json);
            throw new InvalidOperationException($"Claude API {httpResponse.StatusCode}: {json}");
        }

        return JsonNode.Parse(json);
    }

    private static string Truncate(string s, int max) =>
        s.Length <= max ? s : s[..max] + "…";
}
