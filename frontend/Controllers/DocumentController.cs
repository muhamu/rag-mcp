using System.Text.Json;
using System.Text.Json.Nodes;
using IntelligentPipeline.Models;
using IntelligentPipeline.Services;
using Microsoft.AspNetCore.Mvc;

namespace IntelligentPipeline.Controllers;

public class DocumentController(
    ClaudeService claude,
    McpClient mcp,
    IConfiguration config,
    ILogger<DocumentController> logger) : Controller
{
    private static readonly JsonSerializerOptions JsonOpts = new() { PropertyNamingPolicy = JsonNamingPolicy.CamelCase };

    // GET /document/list  — returns JSON list of all documents
    [HttpGet]
    public async Task<IActionResult> List(CancellationToken ct)
    {
        try
        {
            var json = await mcp.CallToolAsync("get_document_list", new JsonObject(), ct);
            return Content(json, "application/json");
        }
        catch (Exception ex)
        {
            logger.LogError(ex, "Failed to list documents");
            return StatusCode(500, new { error = ex.Message });
        }
    }

    // POST /document/upload  — multipart form: file + documentName
    // Returns SSE stream of PipelineEvent
    [HttpPost]
    public async Task Upload(CancellationToken ct)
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

        try
        {
            // Validate form
            var file = Request.Form.Files.FirstOrDefault();
            var documentName = Request.Form["documentName"].FirstOrDefault();

            if (file is null || file.Length == 0)
            {
                await EmitAsync(new PipelineEvent("error", "No file uploaded."));
                return;
            }
            if (!file.FileName.EndsWith(".pdf", StringComparison.OrdinalIgnoreCase))
            {
                await EmitAsync(new PipelineEvent("error", "Only PDF files are supported."));
                return;
            }

            documentName = string.IsNullOrWhiteSpace(documentName)
                ? Path.GetFileNameWithoutExtension(file.FileName)
                : documentName;

            // Save to temp path
            var uploadDir = Path.GetFullPath(config["Upload:TempPath"] ?? "uploads");
            Directory.CreateDirectory(uploadDir);
            var filePath = Path.Combine(uploadDir, $"{Guid.NewGuid()}_{file.FileName}");

            await using (var stream = System.IO.File.Create(filePath))
                await file.CopyToAsync(stream, ct);

            await EmitAsync(new PipelineEvent("status", $"Saved '{file.FileName}' ({file.Length / 1024} KB). Starting pipeline…"));
            logger.LogInformation("[upload] saved to {Path}", filePath);

            // Run Claude pipeline
            await foreach (var evt in claude.RunPipelineAsync(filePath, documentName, ct))
                await EmitAsync(evt);
        }
        catch (OperationCanceledException)
        {
            // Client disconnected — normal
        }
        catch (Exception ex)
        {
            logger.LogError(ex, "[upload] unhandled error");
            await EmitAsync(new PipelineEvent("error", ex.Message));
        }
    }

    // DELETE /document/{id}
    [HttpDelete("{id}")]
    public async Task<IActionResult> Delete(string id, CancellationToken ct)
    {
        try
        {
            var args = new JsonObject { ["document_id"] = id };
            var result = await mcp.CallToolAsync("delete_document", args, ct);
            return Content(result, "application/json");
        }
        catch (Exception ex)
        {
            return StatusCode(500, new { error = ex.Message });
        }
    }
}
