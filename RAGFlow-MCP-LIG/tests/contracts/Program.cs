using System.Net;
using System.Reflection;
using ModelContextProtocol;
using ModelContextProtocol.Server;
using System.Text;
using System.Text.Json;

var count = 0;
foreach (var body in new[] { "{\"code\":0}", "{\"code\":\"0\"}" })
{
    var client = Client(body, out _);
    await client.GetAsync("api/v1/datasets");
    count++;
}
foreach (var body in new[] { "{\"code\":true}", "{\"code\":null}", "{\"code\":{}}", "{\"code\":\"unknown\"}", "{\"code\":1.5}", "{\"code\":2147483648}" })
{
    var client = Client(body, out _);
    await Reject<JsonException>(() => client.GetAsync("api/v1/datasets"));
    count++;
}
foreach (var body in new[] { "{\"code\":401,\"message\":\"denied\"}", "{\"code\":\"403\",\"message\":\"denied\"}" })
{
    var client = Client(body, out _);
    await Reject<InvalidOperationException>(() => client.GetAsync("api/v1/datasets"));
    count++;
}
foreach (var path in new[] { "https://elsewhere.invalid/api/v1/datasets", "api/v1/../../v1/client_ocr", "api/v1/%2e%2e/%2e%2e/v1/client_ocr", "api/v1/%5csecret", "api/v1/%0d%0a" })
{
    var client = Client("{\"code\":0}", out var handler);
    await Reject<ArgumentException>(() => client.RequestAsync("GET", path));
    if (handler.Calls != 0) throw new Exception("Rejected path reached the network");
    count++;
}
count += await ToolContracts.RunAsync();
Console.WriteLine($"PASS: {count} MCP contracts (response codes, paths, tool requests vs the RAGFlow v1.1.0 Go router/handlers); synthetic HTTP handler, no network or models");

static RagFlowClient Client(string body, out ReplyHandler handler)
{
    handler = new ReplyHandler(body);
    var http = new HttpClient(handler) { BaseAddress = new Uri("http://ragflow.invalid/") };
    var context = new DefaultHttpContext();
    context.Request.Headers.Authorization = "Bearer synthetic-contract-key";
    return new RagFlowClient(http, new RagFlowSettings("http://ragflow.invalid", 1, false, false, 1024 * 1024, Path.GetTempPath()), new HttpContextAccessor { HttpContext = context });
}

static async Task Reject<T>(Func<Task<JsonElement>> action) where T : Exception
{
    try { await action(); }
    catch (T) { return; }
    throw new Exception($"Expected {typeof(T).Name}");
}

sealed class ReplyHandler(string body) : HttpMessageHandler
{
    public int Calls { get; private set; }
    protected override Task<HttpResponseMessage> SendAsync(HttpRequestMessage request, CancellationToken cancellationToken)
    {
        Calls++;
        if (request.Headers.Authorization?.ToString() != "Bearer synthetic-contract-key") throw new Exception("Caller credential was lost");
        return Task.FromResult(new HttpResponseMessage(HttpStatusCode.OK) { Content = new StringContent(body, Encoding.UTF8, "application/json") });
    }
}
