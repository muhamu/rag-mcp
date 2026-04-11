namespace IntelligentPipeline.Models;

public record UploadRequest(string DocumentName);

public record DocumentEntry(
    string Id,
    string Name,
    string Status,
    int PageCount,
    string Language,
    int ChunkCount,
    DateTime CreatedAt
);

public record DocumentListResult(int Count, List<DocumentEntry> Documents);

// SSE event emitted during pipeline processing
public record PipelineEvent(string Type, string Message, object? Data = null);
