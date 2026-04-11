using System.Text.Json;
using IntelligentPipeline.Models;
using IntelligentPipeline.Services;
using Microsoft.AspNetCore.Mvc;

namespace IntelligentPipeline.Controllers;

public class QueryController(
    ClaudeService claude,
    ILogger<QueryController> logger) : Controller
{
    private static readonly JsonSerializerOptions JsonOpts = new() { PropertyNamingPolicy = JsonNamingPolicy.CamelCase };

    // POST /query/ask
    // Body: { "question": "...", "documentId": "optional-uuid" }
    // Returns SSE stream of PipelineEvent
    [HttpPost]
    public async Task Ask([FromBody] QueryRequest request, CancellationToken ct)
    {
        Response.ContentType = "text/event-stream";
        Response.Headers["Cache-Control"] = "no-cache";
        Response.Headers["X-Accel-Buffering"] = "no";

        async Task EmitAsync(PipelineEvent evt)
        {
            var data = JsonSerializer.Serialize(evt, JsonOpts);
            await Response.WriteAsync($"data: {data}\n\n", ct);
            await Response.Body.FlushAsync(ct);
        }

        if (string.IsNullOrWhiteSpace(request.Question))
        {
            await EmitAsync(new PipelineEvent("error", "Question cannot be empty."));
            return;
        }

        try
        {
            logger.LogInformation("[query] question={Q} docId={D}", request.Question, request.DocumentId);

            await EmitAsync(new PipelineEvent("status", "Searching documents…"));

            await foreach (var evt in claude.RunQueryAsync(request.Question, request.DocumentId, ct))
                await EmitAsync(evt);
        }
        catch (OperationCanceledException)
        {
            // Client disconnected
        }
        catch (Exception ex)
        {
            logger.LogError(ex, "[query] unhandled error");
            await EmitAsync(new PipelineEvent("error", ex.Message));
        }
    }
}
