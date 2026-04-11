using System.Text;
using System.Text.Json;
using System.Text.Json.Nodes;

namespace IntelligentPipeline.Services;

/// <summary>
/// Sends JSON-RPC 2.0 tool calls to the Go MCP HTTP servers.
/// </summary>
public class McpClient(IHttpClientFactory factory, IConfiguration config, ILogger<McpClient> logger)
{
    private readonly string _pipelineUrl = config["Mcp:PipelineUrl"] ?? "http://localhost:8081/mcp";
    private readonly string _databaseUrl = config["Mcp:DatabaseUrl"] ?? "http://localhost:8082/mcp";

    private static int _idCounter = 1;

    /// <summary>
    /// Calls a named tool on the appropriate MCP server.
    /// Pipeline tools: ingest_pdf, extract_metadata, chunk_document, get_pipeline_status
    /// Database tools: store_chunks, search_chunks, get_document_list, delete_document
    /// </summary>
    public async Task<string> CallToolAsync(string toolName, JsonNode arguments, CancellationToken ct = default)
    {
        var url = toolName switch
        {
            "ingest_pdf" or "extract_metadata" or "chunk_document" or "get_pipeline_status" => _pipelineUrl,
            "store_chunks" or "store_chunks_from_pipeline" or "search_chunks"
                or "get_document_list" or "delete_document" => _databaseUrl,
            _ => throw new ArgumentException($"Unknown tool: {toolName}")
        };

        var id = Interlocked.Increment(ref _idCounter);

        // Serialize arguments to a JSON string then re-parse so the resulting
        // node has no parent and can be safely embedded in the request body.
        var argumentsNode = JsonNode.Parse(arguments.ToJsonString());

        var body = new JsonObject
        {
            ["jsonrpc"] = "2.0",
            ["id"] = id,
            ["method"] = "tools/call",
            ["params"] = new JsonObject
            {
                ["name"] = toolName,
                ["arguments"] = argumentsNode
            }
        };

        logger.LogInformation("[mcp] → {Tool} @ {Url}", toolName, url);

        var client = factory.CreateClient();
        var response = await client.PostAsync(
            url,
            new StringContent(body.ToJsonString(), Encoding.UTF8, "application/json"),
            ct
        );
        response.EnsureSuccessStatusCode();

        var json = await response.Content.ReadAsStringAsync(ct);
        var doc = JsonNode.Parse(json);

        // Check for JSON-RPC error
        if (doc?["error"] is JsonNode err)
            throw new InvalidOperationException($"MCP error ({toolName}): {err["message"]}");

        // Extract content[0].text from the result
        var text = doc?["result"]?["content"]?[0]?["text"]?.GetValue<string>()
            ?? throw new InvalidOperationException($"Unexpected MCP response format for {toolName}");

        logger.LogInformation("[mcp] ← {Tool} result: {Preview}",
            toolName, text.Length > 120 ? text[..120] + "…" : text);

        return text;
    }

    /// <summary>Returns true if the MCP pipeline server is reachable.</summary>
    public async Task<bool> IsPipelineHealthyAsync(CancellationToken ct = default) =>
        await IsHealthyAsync(_pipelineUrl.Replace("/mcp", "/health"), ct);

    /// <summary>Returns true if the MCP database server is reachable.</summary>
    public async Task<bool> IsDatabaseHealthyAsync(CancellationToken ct = default) =>
        await IsHealthyAsync(_databaseUrl.Replace("/mcp", "/health"), ct);

    private async Task<bool> IsHealthyAsync(string url, CancellationToken ct)
    {
        try
        {
            var client = factory.CreateClient();
            client.Timeout = TimeSpan.FromSeconds(3);
            var resp = await client.GetAsync(url, ct);
            return resp.IsSuccessStatusCode;
        }
        catch
        {
            return false;
        }
    }
}
