namespace IntelligentPipeline.Models;

public record QueryRequest(string Question, string? DocumentId = null);

// SSE event emitted during query streaming
public record QueryEvent(string Type, string Content);
