"""Integration test against the disposable compose stack, not the user's stack."""
import concurrent.futures
import json
import statistics
import sys
import time
from pathlib import Path

import requests
from api.utils.crypt import crypt

BASE = "http://127.0.0.1:9380/api/v1"


def call(user, method, path, *, expected=True, **kwargs):
    started = time.perf_counter()
    response = requests.request(method, BASE + path, headers={"Authorization": "Bearer " + user["token"]} if user else {}, timeout=45, **kwargs)
    body = response.json()
    if expected:
        assert response.ok and body.get("code") == 0, (method, path, response.status_code, body.get("message"))
    return body, (time.perf_counter() - started) * 1000


def account(index):
    email = f"isolated-{index}@example.com"
    password = crypt("isolated-ui-only-20261111")
    call(None, "POST", "/users", json={"nickname": "Test user " + str(index), "email": email, "password": password})
    response = requests.post(BASE + "/auth/login", json={"email": email, "password": password}, timeout=45)
    assert response.json().get("code") == 0, response.text
    user = {"id": response.json()["data"]["id"], "email": email, "login": response.headers["Authorization"]}
    user["token"] = call({"token": user["login"]}, "POST", "/system/tokens")[0]["data"]["token"]
    call(user, "PUT", "/providers", json={"provider_name": "HuggingFace"})
    call(user, "POST", "/providers/HuggingFace/instances", json={"instance_name": "mock", "api_key": "test-only", "base_url": "http://mock-embedding:8080", "model_info": [{"model_name": "hash-fixture", "model_type": ["embedding"], "max_tokens": 2048}]})
    call(user, "PATCH", "/models/default", json={"model_type": "embedding", "model_provider": "HuggingFace", "model_instance": "mock", "model_name": "hash-fixture"})
    configure_chat(user)
    user["private"] = call(user, "POST", "/datasets", json={"name": "Private " + str(index), "permission": "me"})[0]["data"]["id"]
    user["shared"] = call(user, "POST", "/datasets", json={"name": "Team " + str(index), "permission": "team"})[0]["data"]["id"]
    return user


def configure_chat(user):
    call(user, "PUT", "/providers", json={"provider_name": "OpenAI-API-Compatible"})
    call(user, "POST", "/providers/OpenAI-API-Compatible/instances", json={"instance_name": "mock", "api_key": "test-only", "base_url": "http://mock-embedding:8080/v1", "model_info": [{"model_name": "chat-fixture", "model_type": ["chat"], "max_tokens": 2048}]})
    call(user, "PATCH", "/models/default", json={"model_type": "chat", "model_provider": "OpenAI-API-Compatible", "model_instance": "mock", "model_name": "chat-fixture"})


def mcp(user, session_owner=None):
    headers = {"Authorization": "Bearer " + (session_owner or user)["token"], "Accept": "application/json, text/event-stream"}
    url = "http://mcp:8080/mcp"
    response = requests.post(url, headers=headers, json={"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {"protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "isolated-load", "version": "1"}}}, timeout=30)
    response.raise_for_status()
    headers["Authorization"] = "Bearer " + user["token"]
    if response.headers.get("Mcp-Session-Id"):
        headers["Mcp-Session-Id"] = response.headers["Mcp-Session-Id"]
    response = requests.post(url, headers=headers, json={"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": {"name": "list_rag_flow_datasets", "arguments": {}}}, timeout=30)
    response.raise_for_status()
    text = response.text
    if text.startswith(("data:", "event:")):
        text = [line[6:] for line in text.splitlines() if line.startswith("data: ")][-1]
    result = json.loads(text)["result"]
    assert not result.get("isError"), result
    return json.loads(next(block["text"] for block in result["content"] if block["type"] == "text"))["data"]


def run(users=None):
    if users is None:
        with concurrent.futures.ThreadPoolExecutor(max_workers=6) as pool:
            users = list(pool.map(account, range(6)))
        # Only the next user in the ring joins each owner's team.
        for index, owner in enumerate(users):
            call(owner, "POST", f"/tenants/{owner['id']}/users", json={"email": users[(index + 1) % len(users)]["email"]})

    def exercise(index):
        user = users[index % len(users)]
        owner = users[(index % len(users) - 1) % len(users)]
        body, latency = call(user, "GET", "/datasets", params={"page_size": 100})
        visible = {row["id"] for row in body["data"]}
        assert visible == {user["private"], user["shared"], owner["shared"]}, visible
        denied, _ = call(user, "GET", f"/datasets/{owner['private']}", expected=False)
        assert denied.get("code") != 0
        denied, _ = call(user, "GET", f"/datasets/{owner['private']}/documents", expected=False)
        assert denied.get("code") != 0
        denied, _ = call(user, "POST", "/retrieval", expected=False, json={"dataset_ids": [owner["private"]], "question": "unauthorized fixture"})
        assert denied.get("code") != 0
        denied, _ = call(user, "PUT", f"/datasets/{owner['shared']}", expected=False, json={"permission": "me"})
        assert denied.get("code") != 0
        model_body, model_latency = call(user, "GET", "/models")
        model_rows = model_body["data"]
        model_rows = model_rows["models"] if isinstance(model_rows, dict) else model_rows
        assert all(model["tenant_id"] == user["id"] for model in model_rows)
        provider_latency = call(user, "GET", "/providers")[1]
        default_latency = call(user, "GET", "/models/default")[1]
        return [latency, model_latency, provider_latency, default_latency]
    with concurrent.futures.ThreadPoolExecutor(max_workers=12) as pool:
        samples = list(pool.map(exercise, range(60)))
        mcp_results = list(pool.map(mcp, users * 2))
    for index, rows in enumerate(mcp_results):
        user = users[index % len(users)]
        assert user["private"] in {row["id"] for row in rows}
        assert not ({other["private"] for other in users if other != user} & {row["id"] for row in rows})
    reused = mcp(users[1], users[0])
    assert users[0]["private"] not in {row["id"] for row in reused}

    # Concurrent writes to separate owners must remain isolated and immediately visible.
    def update(user):
        description = "Saved concurrently: " + user["id"]
        call(user, "PUT", f"/datasets/{user['private']}", json={"description": description})
        result = call(user, "GET", f"/datasets/{user['private']}")[0]["data"]
        assert result["description"] == description
    with concurrent.futures.ThreadPoolExecutor(max_workers=6) as pool:
        list(pool.map(update, users))
    # The UI harness gets only synthetic test account sessions, never real keys.
    Path("/test-state/users.json").write_text(json.dumps(users), encoding="utf-8")
    latencies = [sample[0] for sample in samples]
    model_metadata = {name: {"medianMs": round(statistics.median(sample[index] for sample in samples), 1), "maxMs": round(max(sample[index] for sample in samples), 1)} for index, name in enumerate(["datasets", "models", "providers", "defaults"])}
    result = {"users": len(users), "concurrency": 12, "datasetListSamples": len(latencies), "datasetListMedianMs": round(statistics.median(latencies), 1), "datasetListMaxMs": round(max(latencies), 1), "metadataLatency": model_metadata, "mcpConcurrentRequests": len(mcp_results), "unauthorizedAccess": 0, "status": "passed"}
    print(json.dumps(result), flush=True)


if __name__ == "__main__":
    if "--load-only" in sys.argv:
        run(json.loads(Path("/test-state/users.json").read_text(encoding="utf-8")))
    else:
        run()
