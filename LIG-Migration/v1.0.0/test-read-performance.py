"""격리 API/MCP의 읽기 지연 및 동시 계정 분리를 검사합니다. 실제 모델 호출 없음."""

import concurrent.futures
import json
import os
import statistics
import time
import urllib.request
from pathlib import Path

if not os.environ.get("LIG_TEST_PROJECT", "").startswith("lig-v1-recovery-"):
    raise RuntimeError("Select the isolated recovery stack")
state = Path(os.environ["LIG_TEST_STATE"])
users = json.loads((state / "test-users.json").read_text(encoding="utf-8"))
fixture_ids = {user[key] for user in users for key in ("private", "shared")}


def call(url, user, body=None, session=None):
    headers = {"Authorization": "Bearer " + user["token"],
               "Accept": "application/json, text/event-stream", "Content-Type": "application/json"}
    if session:
        headers["Mcp-Session-Id"] = session
    request = urllib.request.Request(url, data=json.dumps(body).encode() if body is not None else None,
                                     headers=headers)
    started = time.monotonic()
    with urllib.request.urlopen(request, timeout=30) as response:
        text = response.read().decode()
        response_headers = dict(response.headers)
    elapsed = (time.monotonic() - started) * 1000
    if text.startswith(("event:", "data:")):
        text = [line[6:] for line in text.splitlines() if line.startswith("data: ")][-1]
    return json.loads(text), response_headers, elapsed


def check_datasets(rows, index):
    expected = {users[index]["private"], users[index]["shared"], users[(index + 2) % 3]["shared"]}
    assert {row["id"] for row in rows if row["id"] in fixture_ids} == expected, "Dataset account isolation failed"
    assert all(row["tenant_id"] == users[index]["id"] or row["permission"] == "team" for row in rows)


def api_read(task):
    index, resource = task
    result, _, elapsed = call("http://api:9380/api/v1/" + resource, users[index])
    assert result["code"] == 0, "API read failed"
    value = result["data"]
    if resource.startswith("datasets"):
        check_datasets(value, index)
    else:
        models = value if isinstance(value, list) else value["models"]
        assert all(row["tenant_id"] == users[index]["id"] for row in models), "Model account isolation failed"
    return resource.split("?")[0], elapsed


sessions = []
for user in users:
    result, headers, _ = call("http://mcp:8080/mcp", user, {
        "jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {
            "protocolVersion": "2025-06-18", "capabilities": {},
            "clientInfo": {"name": "isolated-read-performance", "version": "1"}}})
    assert "result" in result, "MCP initialization failed"
    sessions.append(next((value for key, value in headers.items() if key.lower() == "mcp-session-id"), None))


def mcp_read(index):
    result, _, elapsed = call("http://mcp:8080/mcp", users[index], {
        "jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": {
            "name": "list_rag_flow_dataset_summaries", "arguments": {"pageSize": 100}}}, sessions[index])
    assert not result["result"].get("isError"), "MCP read failed"
    payload = json.loads(next(part["text"] for part in result["result"]["content"] if part["type"] == "text"))
    check_datasets(payload["data"], index)
    return "mcp-datasets", elapsed


timings = {}
with concurrent.futures.ThreadPoolExecutor(max_workers=12) as executor:
    tasks = [(index, resource) for _ in range(8) for index in range(3)
             for resource in ("datasets?page_size=100", "models")]
    for resource, elapsed in executor.map(api_read, tasks):
        timings.setdefault(resource, []).append(elapsed)
    for resource, elapsed in executor.map(mcp_read, [index for _ in range(8) for index in range(3)]):
        timings.setdefault(resource, []).append(elapsed)

summary = {name: {"requests": len(values), "p50Ms": round(statistics.median(values), 1),
                  "p95Ms": round(sorted(values)[int((len(values) - 1) * .95)], 1), "maxMs": round(max(values), 1)}
           for name, values in timings.items()}
(state / "read-performance-result.json").write_text(json.dumps({"parallelClients": 12, "accountIsolation": True,
    "realModelInference": False, "scope": "isolated fixture only; not production capacity", "timings": summary}, indent=2), encoding="utf-8")
print("PASS: API/model/MCP reads with 12 parallel callers and 3 isolated accounts: " + json.dumps(summary))
