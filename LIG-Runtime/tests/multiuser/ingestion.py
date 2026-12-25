"""Real queue/Infinity/retrieval/rolling-index checks using hash-only HTTP vectors."""
import concurrent.futures
import json
import time
from pathlib import Path

from common import settings
from lig_runtime.generation_readers import SearchReaders
from run import call

settings.init_settings()
from api.db.db_models import DB, Knowledgebase
from rag.nlp.search import index_name
from rag.utils.redis_conn import REDIS_CONN

users = json.loads(Path("/test-state/users.json").read_text())[:2]


def wait_for(predicate, timeout=120):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if predicate():
            return
        time.sleep(0.2)
    raise AssertionError("Integration test condition timed out")


def prepare(user):
    identifier = user["private"]
    call(user, "PUT", f"/datasets/{identifier}", json={"parser_config": {"layout_recognize": "Plain Text", "chunk_token_num": 32, "delimiter": "\n", "filename_embd_weight": 0}})
    text = "\n".join(f"LIG isolated user {user['id']} paragraph {number}: knowledge retrieval and concurrent indexing preserve document ownership and access permissions." for number in range(80))
    doc = call(user, "POST", f"/datasets/{identifier}/documents", files={"file": ("fixture.txt", text.encode(), "text/plain")})[0]["data"][0]
    call(user, "POST", f"/datasets/{identifier}/chunks", json={"document_ids": [doc["id"]]})
    def done():
        rows = call(user, "GET", f"/datasets/{identifier}/documents", params={"id": doc["id"]})[0]["data"]["docs"]
        assert rows[0]["progress"] >= 0, rows[0].get("progress_msg")
        return rows[0]["progress"] == 1 and rows[0]["chunk_count"] > 4
    wait_for(done)
    return doc


with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
    documents = list(pool.map(prepare, users))


def state(user):
    with DB.connection_context():
        kb = Knowledgebase.get_by_id(user["private"])
        return kb.tenant_embd_id, kb.parser_config or {}


leases = []
try:
    original = [state(user)[0] for user in users]
    for user in users:
        lease = SearchReaders({user["private"]: user["private"]}, REDIS_CONN.REDIS)
        lease.start()
        leases.append(lease)
        call(user, "POST", "/providers/HuggingFace/instances", json={"instance_name": "target", "api_key": "test-only", "base_url": "http://mock-embedding:8080/slow", "model_info": [{"model_name": "hash-target", "model_type": ["embedding"], "max_tokens": 2048}]})
        models = call(user, "GET", "/models")[0]["data"]
        models = models.get("models", []) if isinstance(models, dict) else models
        user["target"] = next(row["model_id"] for row in models if row["instance_name"] == "target")
    with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
        list(pool.map(lambda user: call(user, "PUT", f"/datasets/{user['private']}", json={"embedding_model": user["target"]}), users))
    def both_progress():
        rows = [state(user)[1].get("_lig_embedding_transition", {}) for user in users]
        assert not any(row.get("phase") == "failed" for row in rows), rows
        return all(row.get("offset", 0) >= 4 for row in rows)
    wait_for(both_progress)
    for index, user in enumerate(users):
        assert state(user)[0] == original[index], "A dataset monopolized the whole transition before the other user received a batch"
        result = call(user, "POST", "/retrieval", json={"dataset_ids": [user["private"]], "question": "LIG knowledge retrieval", "similarity_threshold": 0})[0]["data"]
        assert result["chunks"], "Existing search disappeared during transition"
    wait_for(lambda: all(state(user)[0] == user["target"] for user in users))
    time.sleep(3)
    for user in users:
        assert state(user)[1]["_lig_index_generation"]["history"], "GC deleted a leased old generation"
        assert settings.docStoreConn.backend.index_exist(index_name(user["id"]), user["private"])
    for lease in leases:
        lease.close()
    leases.clear()
    wait_for(lambda: all(not state(user)[1]["_lig_index_generation"]["history"] for user in users), timeout=20)
    for user in users:
        assert not settings.docStoreConn.backend.index_exist(index_name(user["id"]), user["private"])
        result = call(user, "POST", "/retrieval", json={"dataset_ids": [user["private"]], "question": "LIG knowledge retrieval", "similarity_threshold": 0})[0]["data"]
        assert result["chunks"]
    print(json.dumps({"concurrentDocuments": 2, "concurrentRollingTransitions": 2, "oldSearchDuringBuild": "passed", "readerProtectedGC": "passed", "retiredIndexCollection": "passed", "modelInference": False}), flush=True)
finally:
    for lease in leases:
        lease.close()
