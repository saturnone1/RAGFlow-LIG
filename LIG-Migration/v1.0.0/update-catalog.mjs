import { readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

const [Source, Output] = process.argv.slice(2);
if (!Source || !Output) throw new Error('Usage: node update-catalog.mjs <v1-source> <C#-output>');
const Text = readFileSync(join(Source, 'internal/router/router.go'), 'utf8');
const Scopes = [new Map([['engine', '']])];
const Routes = new Set();
let BlockComment = false;
function braces(line) {
  let result = '', quote = '';
  for (let i=0; i<line.length; i++) {
    const c = line[i], n = line[i+1];
    if (BlockComment) { if (c==='*' && n==='/') { BlockComment=false; i++; } continue; }
    if (quote) { if (c==='\\' && quote!=='`') { i++; continue; } if (c===quote) quote=''; continue; }
    if (c==='/' && n==='/') break;
    if (c==='/' && n==='*') { BlockComment=true; i++; continue; }
    if (c==='"' || c==='`' || c==="'") { quote=c; continue; }
    if (c==='{' || c==='}') result += c;
  }
  return result;
}
for (const line of Text.split('\n')) {
  const symbols = braces(line);
  const scope = Scopes.at(-1);
  const group = line.match(/^\s*(\w+)\s*:=\s*(\w+)\.Group\("([^"]*)"/);
  const alias = line.match(/^\s*(\w+)\s*:=\s*(\w+)\s*$/);
  if (group && scope.has(group[2])) scope.set(group[1], scope.get(group[2])+group[3]);
  else if (alias && scope.has(alias[2])) scope.set(alias[1], scope.get(alias[2]));
  const route = line.match(/^\s*(\w+)\.(GET|HEAD|POST|PUT|PATCH|DELETE|OPTIONS)\("([^"]*)"/);
  if (route && scope.has(route[1])) {
    const path = scope.get(route[1])+route[3];
    if (path.startsWith('/api/v1/')) Routes.add(route[2]+' '+path);
  }
  for (const symbol of symbols) {
    if (symbol==='{') Scopes.push(new Map(Scopes.at(-1)));
    else if (Scopes.length>1) Scopes.pop();
  }
}
if (Routes.size < 200) throw new Error('Incomplete v1 router inventory; refusing to replace the catalog');
const Groups = {};
for (const route of [...Routes].sort()) {
  const category = route.split('/')[3];
  (Groups[category] ??= []).push(route.replace(/:([A-Za-z_][A-Za-z0-9_]*)/g, '{$1}').replace(/\*([A-Za-z_][A-Za-z0-9_]*)/g, '{$1}'));
}
const Categories = Object.entries(Groups).map(([key, rows]) => `            [${JSON.stringify(key)}] =\n            [\n${rows.map((row)=>'                '+JSON.stringify(row)).join(',\n')}\n            ]`).join(',\n');
const Content = `// Generated from the pinned v1.0.0 Go router by LIG-Migration/v1.0.0/update-catalog.mjs.\npublic static class RagFlowApiCatalog\n{\n    public static object Describe() => new\n    {\n        scope = "/api/v1",\n        version = "RAGFlow v1.0.0",\n        coverage = "Canonical routes declared in the v1.0.0 router. Helper-registered routes are also callable through the generic API tools.",\n        guidance = new[]\n        {\n            "Use rag_flow_api_request for JSON/text, upload_rag_flow_api_files for multipart, and download_rag_flow_api_response for binary data.",\n            "Each client supplies its own personal API key; team/private scope is enforced by RAGFlow.",\n            "Create datasets with parse_type=1 and parser_id (for example naive). parser_config uses component-scoped node IDs, not flat chunk_method/layout_recognize fields.",\n            "Use page_size between 1 and 100. Success acknowledgments may omit data; inspect code.",\n            "Use stream=false for completion endpoints. SSE is consumed directly from RAGFlow.",\n            "Writes require RAGFLOW_WRITES_ENABLED=true; local downloads require RAGFLOW_FILE_WRITES_ENABLED=true."\n        },\n        categories = new Dictionary<string, string[]>\n        {\n${Categories}\n        }\n    };\n}\n`;
writeFileSync(Output, Content);
console.log(`Generated ${Routes.size} canonical route entries.`);
