using System.Net;
using System.Reflection;
using System.Text;
using System.Text.Json;
using ModelContextProtocol;
using ModelContextProtocol.Server;

// Calls every adapter tool against a recording handler and checks each outgoing
// request against the Go server's routes, allow-lists and limits.
static class ToolContracts
{
    sealed record Recorded(string Method, string Path, Dictionary<string, List<string>> Query, string? Body, bool Multipart);

    // Tools that take caller-supplied paths or no RAGFlow call at all; they are
    // covered by the path-validation tests instead.
    static readonly HashSet<string> Exempt = ["RagFlowConfig", "RagFlowFileWorkspace", "RagFlowApiCatalog", "RagFlowApiRequest", "UploadRagFlowApiFiles", "DownloadRagFlowApiResponse"];

    static int _checks;

    public static async Task<int> RunAsync()
    {
        _checks = 0;
        var go = new GoServer();
        Check(go.Routes.Count > 40 && go.Match("POST", "datasets/d/documents/parse") is not null && go.Match("POST", "datasets/d/documents/stop") is not null, "the Go dataset routes were extracted");
        Check(go.ListDatasetsParams.Contains("page_size") && go.CreateDatasetFields.Contains("parser_id") && go.UpdateDatasetFields.Contains("chunk_method"), "the Go dataset allow-lists were extracted");
        Check(go.RunStatuses.Contains("FAILED") && go.LogTypes.SetEquals(["dataset", "file"]) && go.MaxPageSize == 100 && go.QueryNames.Contains("document_id"), "the Go filters and limits were extracted");
        var filesRoot = Path.Combine(Path.GetTempPath(), "lig-mcp-contract-" + Guid.NewGuid().ToString("N"));
        try
        {
            await ToolRequestsAsync(go, filesRoot);
            await BehaviourAsync(filesRoot);
        }
        finally
        {
            if (Directory.Exists(filesRoot)) Directory.Delete(filesRoot, true);
        }
        return _checks;
    }

    static void Check(bool condition, string message)
    {
        if (!condition) throw new Exception("Contract violation: " + message);
        _checks++;
    }

    static async Task ToolRequestsAsync(GoServer go, string filesRoot)
    {
        var recorder = new Recorder();
        var tools = Tools(recorder, writes: true, filesRoot: filesRoot);
        var workspace = JsonSerializer.SerializeToElement(await tools.RagFlowFileWorkspace()).GetProperty("path").GetString()!;
        Directory.CreateDirectory(workspace);
        await File.WriteAllTextAsync(Path.Combine(workspace, "sample.txt"), "contract");
        recorder.Requests.Clear();

        string[] ids = ["i1", "i2"];
        var calls = new Dictionary<string, Func<Task>>
        {
            [nameof(RagFlowTools.ListRagFlowDatasetSummaries)] = () => tools.ListRagFlowDatasetSummaries("n", 1, 1000),
            [nameof(RagFlowTools.CreateRagFlowDataset)] = () => tools.CreateRagFlowDataset("n", "me", "naive", "model@factory", "Korean", 512),
            [nameof(RagFlowTools.UpdateRagFlowDataset)] = () => tools.UpdateRagFlowDataset("d", "n", "desc", "team"),
            [nameof(RagFlowTools.DeleteRagFlowDataset)] = () => tools.DeleteRagFlowDataset("d"),
            [nameof(RagFlowTools.ListRagFlowDocuments)] = () => tools.ListRagFlowDocuments("d", "n", 1, 1000),
            [nameof(RagFlowTools.GetRagFlowDatasetProcessingStatus)] = () => tools.GetRagFlowDatasetProcessingStatus("d", 1, 1000),
            [nameof(RagFlowTools.ListRecentFailedRagFlowDocuments)] = () => tools.ListRecentFailedRagFlowDocuments("d", 1, 1000),
            [nameof(RagFlowTools.GetRagFlowDocumentStageTiming)] = () => tools.GetRagFlowDocumentStageTiming("d", "doc"),
            [nameof(RagFlowTools.UploadRagFlowDocument)] = () => tools.UploadRagFlowDocument("d", "sample.txt"),
            [nameof(RagFlowTools.UpdateRagFlowDocument)] = () => tools.UpdateRagFlowDocument("d", "doc", "n", "{\"a\":1}", "naive"),
            [nameof(RagFlowTools.DeleteRagFlowDocuments)] = () => tools.DeleteRagFlowDocuments("d", ids),
            [nameof(RagFlowTools.StartRagFlowParsing)] = () => tools.StartRagFlowParsing("d", ids),
            [nameof(RagFlowTools.StopRagFlowParsing)] = () => tools.StopRagFlowParsing("d", ids),
            [nameof(RagFlowTools.ListRagFlowChunks)] = () => tools.ListRagFlowChunks("d", "doc", "k", 1, 1000),
            [nameof(RagFlowTools.CreateRagFlowChunk)] = () => tools.CreateRagFlowChunk("d", "doc", "text", ["kw"]),
            [nameof(RagFlowTools.UpdateRagFlowChunk)] = () => tools.UpdateRagFlowChunk("d", "doc", "c", "text", ["kw"]),
            [nameof(RagFlowTools.DeleteRagFlowChunks)] = () => tools.DeleteRagFlowChunks("d", "doc", ids),
        };

        var toolMethods = typeof(RagFlowTools).GetMethods().Where(m => m.GetCustomAttribute<McpServerToolAttribute>() is not null).Select(m => m.Name).ToHashSet();
        foreach (var name in toolMethods.Except(Exempt))
            Check(calls.ContainsKey(name), $"tool {name} has no request contract; add it to ToolContracts");
        foreach (var name in calls.Keys)
            Check(toolMethods.Contains(name), $"contract entry {name} does not match a tool");
        Check(!toolMethods.Contains("ListRagFlowDatasets"), "list_rag_flow_datasets was removed in favour of the official ragflow_list_datasets");

        foreach (var (name, call) in calls)
        {
            recorder.Requests.Clear();
            await call();
            Check(recorder.Requests.Count > 0, $"{name} sent no request");
            foreach (var request in recorder.Requests)
                CheckRequest(go, name, request);
        }
    }

    static void CheckRequest(GoServer go, string tool, Recorded request)
    {
        var where = $"{tool}: {request.Method} /{request.Path}";
        var route = go.Match(request.Method, request.Path.Replace("api/v1/", ""));
        Check(route is not null, $"{where} is not a route of the Go server");

        var isDatasetList = request.Method == "GET" && request.Path == "api/v1/datasets";
        foreach (var key in request.Query.Keys)
        {
            Check(key != "summary", $"{where} sends the unsupported summary query");
            Check(isDatasetList ? go.ListDatasetsParams.Contains(key) : go.QueryNames.Contains(key), $"{where} sends query '{key}' that the Go handler does not read");
        }
        if (request.Query.TryGetValue("page_size", out var sizes))
            Check(sizes.All(size => int.Parse(size) is >= 1 && int.Parse(size) <= go.MaxPageSize), $"{where} page_size exceeds the Go limit {go.MaxPageSize}");
        if (request.Query.TryGetValue("run", out var runs))
            Check(runs.All(run => go.RunStatuses.Contains(run.ToUpperInvariant())), $"{where} sends an unknown run status");
        if (request.Query.TryGetValue("log_type", out var logTypes))
            Check(logTypes.All(go.LogTypes.Contains), $"{where} sends an unsupported log_type");

        if (request.Body is null) return;
        using var body = JsonDocument.Parse(request.Body);
        var fields = body.RootElement.EnumerateObject().Select(p => p.Name).ToList();
        HashSet<string> allowed = request.Method == "POST" && request.Path == "api/v1/datasets" ? go.CreateDatasetFields
            : request.Method == "PUT" && route!.Segments.Length == 2 ? go.UpdateDatasetFields
            : go.BodyNames;
        foreach (var field in fields)
            Check(allowed.Contains(field), $"{where} sends body field '{field}' that the Go handler does not accept");
        if (request.Path == "api/v1/datasets" && request.Method == "POST")
            Check(!fields.Contains("chunk_method") && fields.Contains("parser_id") && fields.Contains("parse_type"), $"{where} must use parser_id with parse_type, not chunk_method");
    }

    static async Task BehaviourAsync(string filesRoot)
    {
        // Oversized response: cut off with paging guidance instead of an exception.
        var big = new Recorder { Body = "{\"code\":0,\"data\":[" + string.Join(",", Enumerable.Repeat("{\"x\":\"" + new string('a', 200) + "\"}", 20)) + "]}" };
        var small = Tools(big, writes: true, filesRoot: filesRoot, maxBytes: 1024);
        var truncated = await small.ListRagFlowDocuments("d");
        Check(truncated.GetProperty("truncated").GetBoolean() && truncated.GetProperty("message").GetString()!.Contains("page_size"), "oversized responses are truncated with a paging hint");

        // Wrong key: the first call fails with a clear MCP error message.
        foreach (var rejected in new[] { new Recorder { Status = HttpStatusCode.Unauthorized, Body = "{}" }, new Recorder { Body = "{\"code\":102,\"message\":\"Authorization is not valid!\"}" } })
        {
            var error = await Assert<McpException>(() => Tools(rejected, true, filesRoot).ListRagFlowDocuments("d"));
            Check(error.Message.Contains("API key"), "an invalid key is reported with a clear message");
        }
        var invalid = await Assert<McpException>(() => Tools(new Recorder { Body = "{\"code\":102,\"message\":\"parse_type is required\"}" }, true, filesRoot).ListRagFlowDocuments("d"));
        Check(!invalid.Message.Contains("API key") && invalid.Message.Contains("parse_type"), "a validation error is not reported as a rejected API key");

        // Writes disabled: a clear MCP error, no request.
        var readOnly = new Recorder();
        await Assert<McpException>(() => Tools(readOnly, writes: false, filesRoot).CreateRagFlowDataset("n"));
        Check(readOnly.Requests.Count == 0, "disabled writes never reach RAGFlow");

        // /healthz payload does not disclose the upstream address.
        var health = await Tools(new Recorder { Body = "{\"status\":\"ok\"}" }, true, filesRoot).RagFlowConfig();
        Check(!JsonSerializer.Serialize(health).Contains("ragflow.invalid", StringComparison.OrdinalIgnoreCase), "health output hides the RAGFlow base URL");
    }

    static async Task<T> Assert<T>(Func<Task> action) where T : Exception
    {
        try { await action(); }
        catch (T exception) { _checks++; return exception; }
        throw new Exception($"Expected {typeof(T).Name}");
    }

    static RagFlowTools Tools(Recorder recorder, bool writes, string filesRoot, long maxBytes = 1024 * 1024)
    {
        var http = new HttpClient(recorder) { BaseAddress = new Uri("http://ragflow.invalid/") };
        var context = new DefaultHttpContext();
        context.Request.Headers.Authorization = "Bearer synthetic-contract-key";
        var settings = new RagFlowSettings("http://ragflow.invalid", 1, writes, false, maxBytes, filesRoot);
        return new RagFlowTools(new RagFlowClient(http, settings, new HttpContextAccessor { HttpContext = context }), settings);
    }

    sealed class Recorder : HttpMessageHandler
    {
        public List<Recorded> Requests { get; } = [];
        public HttpStatusCode Status { get; init; } = HttpStatusCode.OK;
        public string Body { get; init; } = "{\"code\":0,\"data\":{\"id\":\"u1\",\"docs\":[],\"logs\":[],\"total\":0}}";

        protected override async Task<HttpResponseMessage> SendAsync(HttpRequestMessage request, CancellationToken cancellationToken)
        {
            var query = new Dictionary<string, List<string>>();
            foreach (var pair in request.RequestUri!.Query.TrimStart('?').Split('&', StringSplitOptions.RemoveEmptyEntries))
            {
                var parts = pair.Split('=', 2);
                var key = Uri.UnescapeDataString(parts[0]);
                if (!query.TryGetValue(key, out var values)) query[key] = values = [];
                values.Add(Uri.UnescapeDataString(parts.Length > 1 ? parts[1] : ""));
            }
            var multipart = request.Content is MultipartFormDataContent;
            var body = request.Content is null || multipart ? null : await request.Content.ReadAsStringAsync(cancellationToken);
            Requests.Add(new Recorded(request.Method.Method, request.RequestUri.AbsolutePath.TrimStart('/'), query, body, multipart));
            return new HttpResponseMessage(Status) { Content = new StringContent(Body, Encoding.UTF8, "application/json") };
        }
    }
}
