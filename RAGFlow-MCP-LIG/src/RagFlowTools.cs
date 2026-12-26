using ModelContextProtocol;
using ModelContextProtocol.Server;
using System.ComponentModel;
using System.Text.Json;

public sealed class RagFlowTools
{
    // RAGFlow rejects list requests above this page size (common.MaxPageSize).
    public const int MaxPageSize = 100;

    private readonly RagFlowClient _client;
    private readonly RagFlowSettings _settings;
    public RagFlowTools(RagFlowClient client, RagFlowSettings settings) { _client = client; _settings = settings; }

    // Surface failures as MCP tool errors with the real message; the SDK hides the text of other exception types.
    private static async Task<T> Run<T>(Func<Task<T>> call)
    {
        try { return await call(); }
        catch (Exception exception) when (exception is not (McpException or OperationCanceledException))
        {
            throw new McpException(exception.Message, exception);
        }
    }

    [McpServerTool(ReadOnly = true), Description("Check the RAGFlow endpoint and adapter configuration without exposing the API key.")]
    public Task<RagFlowHealth> RagFlowConfig() => Run(() => _client.HealthAsync());

    [McpServerTool, Description("Prepare and return the authenticated user's isolated server file workspace. Upload and download paths are relative to this workspace; paths belonging to another user are rejected.")]
    public Task<object> RagFlowFileWorkspace() => Run(() => _client.FileWorkspaceAsync());

    [McpServerTool(ReadOnly = true), Description("List the " + global::RagFlowApiCatalog.Version + " API areas and routes available through the generic MCP API tools.")]
    public object RagFlowApiCatalog() => global::RagFlowApiCatalog.Describe();

    [McpServerTool, Description("Call any non-streaming RAGFlow /api/v1 JSON or text endpoint. Use a relative path such as api/v1/models or api/v1/retrieval. Set stream=false for completion APIs. Non-GET methods require writes to be enabled.")]
    public Task<JsonElement> RagFlowApiRequest(string method, string relativePath, string? bodyJson = null)
        => Run(() => _client.RequestAsync(method, relativePath, bodyJson));

    [McpServerTool, Description("Upload files from the authenticated user's server file workspace to a multipart RAGFlow /api/v1 endpoint. formFieldsJson must be a JSON object when supplied.")]
    public Task<JsonElement> UploadRagFlowApiFiles(string relativePath, string[] filePaths, string fieldName = "file", string? formFieldsJson = null)
        => Run(() => _client.UploadFilesAsync(relativePath, filePaths, fieldName, formFieldsJson));

    [McpServerTool, Description("Save an API response inside the authenticated user's server file workspace. Requires RAGFLOW_FILE_WRITES_ENABLED=true. Existing files are preserved unless overwrite=true.")]
    public Task<object> DownloadRagFlowApiResponse(string method, string relativePath, string destinationPath, string? bodyJson = null, bool overwrite = false)
        => Run(() => _client.DownloadAsync(method, relativePath, destinationPath, bodyJson, overwrite));

    [McpServerTool(ReadOnly = true), Description("List lightweight dataset summaries without avatars, parser configuration, or other large fields.")]
    public Task<JsonElement> ListRagFlowDatasetSummaries(string? name = null, int page = 1, int pageSize = 30)
        => Run(() => _client.GetProjectedCollectionAsync(
            $"api/v1/datasets?page={Math.Max(1, page)}&page_size={Math.Clamp(pageSize, 1, MaxPageSize)}&name={Uri.EscapeDataString(name ?? "")}",
            "id", "name", "description", "permission", "tenant_id", "created_by", "nickname", "doc_count", "document_count", "chunk_count", "token_count", "embedding_model", "chunk_method", "update_time"));

    [McpServerTool, Description("Create a RAGFlow dataset using the tenant default embedding model unless embeddingModel is given. parserId selects the chunking method (default naive). Set the description afterwards with update_rag_flow_dataset.")]
    public Task<JsonElement> CreateRagFlowDataset(string name, string permission = "me", string parserId = "naive", string? embeddingModel = null, string? language = null, int? chunkTokenNum = null)
    {
        _settings.RequireWrites();
        var body = new Dictionary<string, object?> { ["name"] = name, ["permission"] = permission, ["parser_id"] = parserId, ["parse_type"] = 1 };
        if (embeddingModel is not null) body["embedding_model"] = embeddingModel;
        if (language is not null) body["language"] = language;
        if (chunkTokenNum is not null) body["parser_config"] = new { chunk_token_num = Math.Clamp(chunkTokenNum.Value, 1, 2048) };
        return Run(() => _client.PostAsync("api/v1/datasets", body));
    }

    [McpServerTool, Description("Update a RAGFlow dataset. Pass only fields that should change.")]
    public Task<JsonElement> UpdateRagFlowDataset(string datasetId, string? name = null, string? description = null, string? permission = null)
    {
        _settings.RequireWrites();
        var body = new Dictionary<string, object?>();
        if (name is not null) body["name"] = name;
        if (description is not null) body["description"] = description;
        if (permission is not null) body["permission"] = permission;
        return Run(() => _client.PutAsync($"api/v1/datasets/{Uri.EscapeDataString(datasetId)}", body));
    }

    [McpServerTool, Description("Delete a RAGFlow dataset and its documents, chunks, and index data.")]
    public Task<JsonElement> DeleteRagFlowDataset(string datasetId)
    { _settings.RequireWrites(); return Run(() => _client.DeleteAsync("api/v1/datasets", new { ids = new[] { datasetId } })); }

    [McpServerTool(ReadOnly = true), Description("List documents in a RAGFlow dataset with status, progress, chunk, and token counts.")]
    public Task<JsonElement> ListRagFlowDocuments(string datasetId, string? name = null, int page = 1, int pageSize = 100)
        => Run(() => _client.GetAsync($"api/v1/datasets/{Uri.EscapeDataString(datasetId)}/documents?page={Math.Max(1, page)}&page_size={Math.Clamp(pageSize, 1, MaxPageSize)}&name={Uri.EscapeDataString(name ?? "")}"));

    [McpServerTool(ReadOnly = true), Description("Get lightweight processing status for documents without returning full progress logs or metadata.")]
    public Task<JsonElement> GetRagFlowDatasetProcessingStatus(string datasetId, int page = 1, int pageSize = 100)
        => Run(() => _client.GetProjectedCollectionAsync(
            $"api/v1/datasets/{Uri.EscapeDataString(datasetId)}/documents?page={Math.Max(1, page)}&page_size={Math.Clamp(pageSize, 1, MaxPageSize)}&orderby=update_time&desc=true",
            "id", "name", "run", "progress", "chunk_count", "token_count", "process_duration", "update_time"));

    [McpServerTool(ReadOnly = true), Description("List recently updated failed documents with a short status projection.")]
    public Task<JsonElement> ListRecentFailedRagFlowDocuments(string datasetId, int page = 1, int pageSize = 30)
        => Run(() => _client.GetProjectedCollectionAsync(
            $"api/v1/datasets/{Uri.EscapeDataString(datasetId)}/documents?page={Math.Max(1, page)}&page_size={Math.Clamp(pageSize, 1, MaxPageSize)}&run=FAILED&orderby=update_time&desc=true",
            "id", "name", "run", "progress", "chunk_count", "token_count", "process_duration", "update_time"));

    [McpServerTool(ReadOnly = true), Description("Get one document's current stage timing and processing counters without returning its full progress log.")]
    public Task<JsonElement> GetRagFlowDocumentStageTiming(string datasetId, string documentId)
        => Run(() => _client.GetDocumentStageTimingsAsync(datasetId, documentId));

    [McpServerTool, Description("Upload a supported file from the authenticated user's server file workspace to a RAGFlow dataset.")]
    public Task<JsonElement> UploadRagFlowDocument(string datasetId, string filePath)
    { _settings.RequireWrites(); return Run(() => _client.UploadAsync(datasetId, filePath)); }

    [McpServerTool, Description("Update a RAGFlow document name, metadata JSON, or chunk method.")]
    public Task<JsonElement> UpdateRagFlowDocument(string datasetId, string documentId, string? name = null, string? metadataJson = null, string? chunkMethod = null)
    {
        _settings.RequireWrites();
        var body = new Dictionary<string, object?>();
        if (name is not null) body["name"] = name;
        if (metadataJson is not null) body["meta_fields"] = JsonSerializer.Deserialize<JsonElement>(metadataJson);
        if (chunkMethod is not null) body["chunk_method"] = chunkMethod;
        return Run(() => _client.PatchAsync($"api/v1/datasets/{Uri.EscapeDataString(datasetId)}/documents/{Uri.EscapeDataString(documentId)}", body));
    }

    [McpServerTool, Description("Delete documents and all of their chunks from a RAGFlow dataset.")]
    public Task<JsonElement> DeleteRagFlowDocuments(string datasetId, string[] documentIds)
    { _settings.RequireWrites(); return Run(() => _client.DeleteAsync($"api/v1/datasets/{Uri.EscapeDataString(datasetId)}/documents", new { ids = documentIds })); }

    [McpServerTool, Description("Start or rerun parsing, chunking, embedding, and indexing for documents.")]
    public Task<JsonElement> StartRagFlowParsing(string datasetId, string[] documentIds)
    { _settings.RequireWrites(); return Run(() => _client.PostAsync($"api/v1/datasets/{Uri.EscapeDataString(datasetId)}/documents/parse", new { document_ids = documentIds })); }

    [McpServerTool, Description("Cancel active parsing for documents.")]
    public Task<JsonElement> StopRagFlowParsing(string datasetId, string[] documentIds)
    { _settings.RequireWrites(); return Run(() => _client.PostAsync($"api/v1/datasets/{Uri.EscapeDataString(datasetId)}/documents/stop", new { document_ids = documentIds })); }

    [McpServerTool(ReadOnly = true), Description("List chunks for one RAGFlow document, optionally filtering by keywords.")]
    public Task<JsonElement> ListRagFlowChunks(string datasetId, string documentId, string? keywords = null, int page = 1, int pageSize = 100)
        => Run(() => _client.GetAsync($"api/v1/datasets/{Uri.EscapeDataString(datasetId)}/documents/{Uri.EscapeDataString(documentId)}/chunks?page={Math.Max(1, page)}&page_size={Math.Clamp(pageSize, 1, MaxPageSize)}&keywords={Uri.EscapeDataString(keywords ?? "")}"));

    [McpServerTool, Description("Create a manual chunk in a RAGFlow document.")]
    public Task<JsonElement> CreateRagFlowChunk(string datasetId, string documentId, string content, string[]? importantKeywords = null)
    { _settings.RequireWrites(); return Run(() => _client.PostAsync($"api/v1/datasets/{Uri.EscapeDataString(datasetId)}/documents/{Uri.EscapeDataString(documentId)}/chunks", new { content, important_keywords = importantKeywords ?? Array.Empty<string>() })); }

    [McpServerTool, Description("Update chunk content or important keywords. Content changes trigger a new embedding.")]
    public Task<JsonElement> UpdateRagFlowChunk(string datasetId, string documentId, string chunkId, string? content = null, string[]? importantKeywords = null)
    {
        _settings.RequireWrites();
        var body = new Dictionary<string, object?>();
        if (content is not null) body["content"] = content;
        if (importantKeywords is not null) body["important_keywords"] = importantKeywords;
        return Run(() => _client.PatchAsync($"api/v1/datasets/{Uri.EscapeDataString(datasetId)}/documents/{Uri.EscapeDataString(documentId)}/chunks/{Uri.EscapeDataString(chunkId)}", body));
    }

    [McpServerTool, Description("Delete chunks from one RAGFlow document.")]
    public Task<JsonElement> DeleteRagFlowChunks(string datasetId, string documentId, string[] chunkIds)
    { _settings.RequireWrites(); return Run(() => _client.DeleteAsync($"api/v1/datasets/{Uri.EscapeDataString(datasetId)}/documents/{Uri.EscapeDataString(documentId)}/chunks", new { chunk_ids = chunkIds })); }
}
