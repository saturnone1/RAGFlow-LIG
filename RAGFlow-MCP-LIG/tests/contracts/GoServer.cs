using System.Text.RegularExpressions;

// Reads the v1.1.0 Go server sources (RAGFlow/) so the tool contracts follow the
// server: when a route, an allow-list or a limit changes there, these tests fail.
sealed partial class GoServer
{
    public sealed record Route(string Method, string[] Segments);

    public List<Route> Routes { get; } = [];
    public HashSet<string> ListDatasetsParams { get; }
    public HashSet<string> CreateDatasetFields { get; }
    public HashSet<string> UpdateDatasetFields { get; }
    public HashSet<string> RunStatuses { get; }
    public HashSet<string> LogTypes { get; }
    public HashSet<string> QueryNames { get; } = ["page", "page_size"];
    public HashSet<string> BodyNames { get; } = [];
    public int MaxPageSize { get; }

    public GoServer()
    {
        var root = new DirectoryInfo(AppContext.BaseDirectory);
        while (root is not null && !File.Exists(Path.Combine(root.FullName, "RAGFlow", "internal", "router", "router.go")))
            root = root.Parent;
        if (root is null) throw new FileNotFoundException("RAGFlow/internal/router/router.go was not found above the test directory.");
        string Read(string relative) => File.ReadAllText(Path.Combine(root.FullName, "RAGFlow", relative.Replace('/', Path.DirectorySeparatorChar)));

        foreach (Match match in RouteLine().Matches(Read("internal/router/router.go")))
            Routes.Add(new Route(match.Groups[1].Value, ("datasets" + match.Groups[2].Value).Split('/', StringSplitOptions.RemoveEmptyEntries)));

        var dataset = Read("internal/handler/dataset.go");
        var document = Read("internal/handler/document.go");
        ListDatasetsParams = MapKeys(dataset, "listDatasetsAllowedParams");
        CreateDatasetFields = MapKeys(dataset, "createDatasetAllowedFields");
        UpdateDatasetFields = MapKeys(dataset, "updateDatasetAllowedFields");
        RunStatuses = MapKeys(document, "runStatusMap", @"""([A-Z]+)""\s*:");
        MaxPageSize = int.Parse(MaxPage().Match(Read("internal/common/pagination.go")).Groups[1].Value);

        var logTypeCheck = LogTypeCheck().Match(Read("internal/service/dataset/ingestion.go"));
        LogTypes = [.. Quoted(logTypeCheck.Value)];

        foreach (var source in new[] { dataset, document, Read("internal/handler/chunk.go") })
        {
            foreach (Match call in QueryCall().Matches(source))
                foreach (var name in Quoted(call.Groups[1].Value)) QueryNames.Add(name);
            foreach (Match tag in JsonTag().Matches(source)) BodyNames.Add(tag.Groups[1].Value);
            foreach (Match literal in SnakeLiteral().Matches(source)) BodyNames.Add(literal.Groups[1].Value);
        }
    }

    public Route? Match(string method, string path)
    {
        var segments = path.Split('/', StringSplitOptions.RemoveEmptyEntries);
        return Routes.FirstOrDefault(route => route.Method == method && route.Segments.Length == segments.Length
            && route.Segments.Zip(segments).All(pair => pair.First[0] is ':' or '*' || pair.First == pair.Second));
    }

    static HashSet<string> MapKeys(string source, string name, string keyPattern = @"""([a-z_]+)""\s*:")
    {
        var start = source.IndexOf($"var {name} = map", StringComparison.Ordinal);
        if (start < 0) throw new InvalidOperationException($"{name} was not found in the Go handler source.");
        var end = source.IndexOf("\n}", start, StringComparison.Ordinal);
        return [.. Regex.Matches(source[start..end], keyPattern).Select(m => m.Groups[1].Value)];
    }

    static IEnumerable<string> Quoted(string text) => Regex.Matches(text, "\"([A-Za-z_]+)\"").Select(m => m.Groups[1].Value);

    [GeneratedRegex(@"^\s*datasets\.(GET|POST|PUT|PATCH|DELETE|HEAD)\(""([^""]*)""", RegexOptions.Multiline)]
    private static partial Regex RouteLine();
    [GeneratedRegex(@"MaxPageSize\s*=\s*(\d+)")]
    private static partial Regex MaxPage();
    [GeneratedRegex(@"logType != ""[a-z]+""( && logType != ""[a-z]+"")*")]
    private static partial Regex LogTypeCheck();
    [GeneratedRegex(@"(?:Query|DefaultQuery|QueryArray|queryValues|queryStringList)\(([^)]*)\)")]
    private static partial Regex QueryCall();
    [GeneratedRegex(@"json:""([a-z_]+)")]
    private static partial Regex JsonTag();
    [GeneratedRegex(@"""([a-z_]+)""")]
    private static partial Regex SnakeLiteral();
}
