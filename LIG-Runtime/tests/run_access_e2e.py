"""Live, isolated account/team/MCP and ingestion checks; run inside the API container."""

import io
import json
import re
import secrets
import sys
import time
import uuid
import os
from concurrent.futures import ThreadPoolExecutor

import requests
from pypdf import PdfWriter
from pypdf.generic import DictionaryObject, NameObject, DecodedStreamObject
from api.utils.crypt import crypt

BASE = os.environ.get("LIG_E2E_BASE_URL", "http://127.0.0.1:9380/api/v1")
OFFICIAL_MCP_URL = os.environ.get("LIG_E2E_OFFICIAL_MCP_URL", "http://127.0.0.1:9382/mcp")
accounts = []
datasets = []
run_id = uuid.uuid4().hex[:12]


def call(user, method, path, *, allowed=True, **kwargs):
    response = requests.request(method, BASE + path, headers={"Authorization": "Bearer " + user["token"]} if user else {}, timeout=90, **kwargs)
    body = response.json()
    if allowed and body.get("code") != 0:
        raise AssertionError(f"{method} {path}: {body.get('code')}: {body.get('message')}")
    return body


def account(label):
    email = f"lig-e2e-{run_id}-{label}@example.com"
    password = crypt(secrets.token_urlsafe(24))
    created = call(None, "POST", "/users", json={"nickname": f"LIG test {label}", "email": email, "password": password})
    login = requests.post(BASE + "/auth/login", json={"email": email, "password": password}, timeout=60)
    assert login.json().get("code") == 0, "Test account login failed"
    user = {"id": login.json()["data"]["id"], "email": email, "token": login.headers["Authorization"], "run_id": run_id}
    accounts.append(user)
    token = call(user, "POST", "/system/tokens")["data"]["token"]
    user["token"] = token
    call(user, "PUT", "/providers", json={"provider_name": "HuggingFace"})
    call(user, "POST", "/providers/HuggingFace/instances", json={
        "instance_name": "lig-e2e", "api_key": "x", "base_url": "http://qwen3-embedding:8080",
        "model_info": [{"model_name": "Qwen/Qwen3-Embedding-0.6B", "model_type": ["embedding"], "max_tokens": 2048}],
    })
    call(user, "PATCH", "/models/default", json={"model_type": "embedding", "model_provider": "HuggingFace", "model_instance": "lig-e2e", "model_name": "Qwen/Qwen3-Embedding-0.6B"})
    return user


def dataset(owner, name, permission):
    data = call(owner, "POST", "/datasets", json={"name": f"lig-e2e-{run_id}-{name}", "permission": permission})["data"]
    datasets.append((owner, data["id"]))
    return data["id"]


def visible(user, **params):
    return {row["id"] for row in call(user, "GET", "/datasets", params={"page_size": 100, **params})["data"]}


def mcp(user, url, tool="list_rag_flow_datasets", arguments=None, session_user=None, host=None):
    headers = {"Authorization": "Bearer " + user["token"], "Accept": "application/json, text/event-stream"}
    if host:
        headers["Host"] = host
    initialization_headers = {**headers, "Authorization": "Bearer " + (session_user or user)["token"]}
    initialized = requests.post(url, headers=initialization_headers, json={"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {"protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "lig-live-e2e", "version": "1"}}}, timeout=60)
    initialized.raise_for_status()
    if initialized.headers.get("Mcp-Session-Id"):
        headers["Mcp-Session-Id"] = initialized.headers["Mcp-Session-Id"]
    result = requests.post(url, headers=headers, json={"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": {"name": tool, "arguments": arguments or {}}}, timeout=120)
    result.raise_for_status()
    text = result.text
    if text.startswith("event:") or text.startswith("data:"):
        text = [line[6:] for line in text.splitlines() if line.startswith("data: ")][-1]
    payload = json.loads(text)
    assert not payload.get("error"), "MCP returned protocol error"
    assert not payload["result"].get("isError"), str(payload["result"])
    content = next(block["text"] for block in payload["result"]["content"] if block["type"] == "text")
    if tool == "ragflow_list_datasets":
        return [json.loads(line) for line in content.splitlines() if line.strip()]
    return json.loads(content)


def pdf_fixture(password=None):
    writer = PdfWriter()
    page = writer.add_blank_page(612, 792)
    font = DictionaryObject({NameObject("/Type"): NameObject("/Font"), NameObject("/Subtype"): NameObject("/Type1"), NameObject("/BaseFont"): NameObject("/Helvetica")})
    page[NameObject("/Resources")] = DictionaryObject({NameObject("/Font"): DictionaryObject({NameObject("/F1"): writer._add_object(font)})})
    stream = DecodedStreamObject()
    stream.set_data(b"BT /F1 16 Tf 40 740 Td (LIG Knowledge Hub OCR integration test.) Tj 0 -30 Td (Documents must remain isolated for each user and team.) Tj 0 -30 Td (This test checks parsing, embedding and indexing.) Tj ET")
    page[NameObject("/Contents")] = writer._add_object(stream)
    if password:
        writer.encrypt(password, algorithm="AES-256")
    output = io.BytesIO()
    writer.write(output)
    return output.getvalue()


def wait_document(owner, dataset_id, document_id):
    deadline = time.monotonic() + 600
    while time.monotonic() < deadline:
        document = call(owner, "GET", f"/datasets/{dataset_id}/documents", params={"id": document_id})["data"]["docs"][0]
        if document.get("progress", 0) >= 1 and document.get("chunk_count", 0) > 0:
            return document
        if document.get("progress", 0) < 0:
            raise AssertionError(f"Ingestion failed: {document.get('progress_msg', '')[-1800:]}")
        time.sleep(3)
    raise AssertionError("Ingestion did not complete within test deadline")


def cleanup():
    for owner, identifier in reversed(datasets):
        try:
            call(owner, "DELETE", "/datasets", json={"ids": [identifier]})
        except Exception as exc:
            print("CLEANUP dataset failed:", identifier, type(exc).__name__)
    if not accounts:
        return
    from common import settings
    settings.init_settings()
    from api.db.db_models import DB, User, UserTenant, Tenant, APIToken, TenantModelProvider, TenantModelInstance, TenantModel, File, Connector, Connector2Kb, Knowledgebase
    with DB.atomic():
        for user in accounts:
            # Only explicitly created test accounts are removed.
            assert user["email"].startswith("lig-e2e-" + user["run_id"])
            if Knowledgebase.select().where(Knowledgebase.tenant_id == user["id"]).exists():
                print("CLEANUP retained test account because dataset cleanup was incomplete:", user["email"])
                continue
            connector_ids = [row.id for row in Connector.select().where(Connector.tenant_id == user["id"])]
            Connector2Kb.delete().where(Connector2Kb.connector_id.in_(connector_ids)).execute()
            Connector.delete().where(Connector.tenant_id == user["id"]).execute()
            ids = [row.id for row in TenantModelProvider.select().where(TenantModelProvider.tenant_id == user["id"])]
            instance_ids = [row.id for row in TenantModelInstance.select().where(TenantModelInstance.provider_id.in_(ids))]
            TenantModel.delete().where(TenantModel.instance_id.in_(instance_ids)).execute()
            TenantModelInstance.delete().where(TenantModelInstance.id.in_(instance_ids)).execute()
            TenantModelProvider.delete().where(TenantModelProvider.id.in_(ids)).execute()
            APIToken.delete().where(APIToken.tenant_id == user["id"]).execute()
            File.delete().where(File.tenant_id == user["id"]).execute()
            UserTenant.delete().where((UserTenant.user_id == user["id"]) | (UserTenant.tenant_id == user["id"])).execute()
            Tenant.delete().where(Tenant.id == user["id"]).execute()
            User.delete().where((User.id == user["id"]) & (User.email == user["email"])).execute()


if "--cleanup-only" in sys.argv:
    from common import settings
    settings.init_settings()
    from api.db.db_models import User, APIToken, Knowledgebase
    pattern = re.compile(r"^lig-e2e-([0-9a-f]{12})-(alpha|beta|gamma)@example\.com$")
    for user in User.select().where(User.email.startswith("lig-e2e-")):
        match = pattern.fullmatch(user.email)
        if not match:
            continue
        token = APIToken.get_or_none(tenant_id=user.id)
        owner = {"id": user.id, "email": user.email, "token": token.token if token else "", "run_id": match[1]}
        accounts.append(owner)
        for kb in Knowledgebase.select().where(Knowledgebase.tenant_id == user.id):
            if not kb.name.startswith("lig-e2e-" + match[1] + "-"):
                raise AssertionError("Unexpected data in a test account; cleanup stopped")
            datasets.append((owner, kb.id))
    cleanup()
    print("PASS cleaned stranded test accounts:", len(accounts))
    raise SystemExit(0)


def rolling_embedding_test(owner, member, identifier, document_id):
    import hashlib
    import threading
    from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
    from api.db.db_models import DB, Knowledgebase
    from common import settings

    settings.init_settings()

    copying = threading.Event()
    release = threading.Event()
    control = {"copies": 0}

    class Endpoint(BaseHTTPRequestHandler):
        def log_message(self, *_args):
            pass

        def do_POST(self):
            request = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            values = request["inputs"]
            texts = values if isinstance(values, list) else [values]
            chunk_request = any("사용자별" in text or "manual chunk" in text for text in texts)
            if self.path.startswith("/fail") and chunk_request:
                self.send_error(503)
                return
            if chunk_request:
                control["copies"] += 1
                if control["copies"] == 2:
                    copying.set()
                    release.wait(60)
            vectors = [[(byte + 1) / 256 for byte in hashlib.sha256(text.encode()).digest()[:8]] for text in texts]
            encoded = json.dumps(vectors).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(encoded)))
            self.end_headers()
            try:
                self.wfile.write(encoded)
            except (BrokenPipeError, ConnectionResetError):
                # Expected when a coordinator is killed during recovery tests.
                pass

    embedding_host = os.environ.get("LIG_E2E_EMBEDDING_HOST", "127.0.0.1")
    server = ThreadingHTTPServer(("0.0.0.0" if embedding_host != "127.0.0.1" else "127.0.0.1", 19489), Endpoint)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()

    def register(instance, base):
        call(owner, "POST", "/providers/HuggingFace/instances", json={
            "instance_name": instance, "api_key": "x", "base_url": base,
            "model_info": [{"model_name": "lig-rolling-test", "model_type": ["embedding"], "max_tokens": 2048}],
        })
        models = call(owner, "GET", "/models")["data"]
        if isinstance(models, dict):
            models = models["models"]
        return next(row["model_id"] for row in models if row["instance_name"] == instance and row["name"] == "lig-rolling-test")

    def state():
        with DB.connection_context():
            row = Knowledgebase.get_by_id(identifier)
            return row.tenant_embd_id, row.parser_config

    retrieval = {"dataset_ids": [identifier], "question": "LIG Knowledge Hub integration test", "similarity_threshold": 0}
    try:
        for index in range(5):
            call(owner, "POST", f"/datasets/{identifier}/documents/{document_id}/chunks", json={"content": f"LIG manual chunk {index}: preserve content during embedding transition."})
        target = register("lig-rolling-good", f"http://{embedding_host}:19489")
        original, original_config = state()
        call(owner, "PUT", f"/datasets/{identifier}", json={"embedding_model": target})
        deadline = time.monotonic() + 90
        while not copying.wait(1) and time.monotonic() < deadline:
            pending = state()[1].get("_lig_embedding_transition", {})
            assert pending.get("phase") != "failed", pending.get("error")
        assert copying.is_set(), "Transition did not reach its second batch"
        effective, config = state()
        assert effective == original and config["_lig_embedding_transition"]["offset"] >= 4
        assert call(member, "POST", "/retrieval", json=retrieval)["data"]["chunks"]
        blocked = call(owner, "POST", f"/datasets/{identifier}/chunks", allowed=False, json={"document_ids": [document_id]})
        assert blocked.get("code") != 0, "Reparse was admitted while the source index was frozen"
        call(owner, "PUT", f"/datasets/{identifier}", json={"description": "Save must retain transition checkpoint"})
        assert state()[1]["_lig_embedding_transition"]["offset"] >= 4
        print("PASS old search remains available and settings saves preserve the rolling checkpoint")
        if "--wait-for-rolling-recovery" in sys.argv:
            print("READY-ROLLING: restart the API container, then send a newline to continue", flush=True)
            assert sys.stdin.readline(), "Recovery continuation was not received"
            assert state()[0] == original and state()[1]["_lig_embedding_transition"]["offset"] >= 4
            from rag.utils.redis_conn import REDIS_CONN

            # The killed test coordinator's own lease is shortened only for
            # this generated dataset, to avoid spending 180s idle in the test.
            REDIS_CONN.REDIS.expire(f"lig:embedding-transition:{identifier}", 1)
            assert call(member, "POST", "/retrieval", json=retrieval)["data"]["chunks"]
        release.set()
        deadline = time.monotonic() + 180
        while time.monotonic() < deadline:
            effective, config = state()
            if "_lig_embedding_transition" not in config:
                break
            assert config["_lig_embedding_transition"]["phase"] != "failed", config["_lig_embedding_transition"]
            time.sleep(2)
        assert effective == target and "_lig_embedding_transition" not in config
        assert config["_lig_index_generation"]["id"] != identifier
        chunks = call(owner, "GET", f"/datasets/{identifier}/documents/{document_id}/chunks")["data"]["chunks"]
        assert any("manual chunk" in row["content"] for row in chunks), "Manual chunks were lost"
        assert call(member, "POST", "/retrieval", json=retrieval)["data"]["chunks"]
        print("PASS rolling index switch from 1024 to 8 dimensions preserves manual chunks and team search")
        failing = register("lig-rolling-bad", f"http://{embedding_host}:19489/fail")
        call(owner, "PUT", f"/datasets/{identifier}", json={"embedding_model": failing})
        deadline = time.monotonic() + 60
        while time.monotonic() < deadline:
            effective, config = state()
            if config.get("_lig_embedding_transition", {}).get("phase") == "failed":
                break
            time.sleep(2)
        assert effective == target and config["_lig_embedding_transition"]["phase"] == "failed"
        assert call(member, "POST", "/retrieval", json=retrieval)["data"]["chunks"]
        print("PASS failed shadow index build leaves the active model and search intact")
    finally:
        release.set()
        # Restore the real model before removing this isolated mock endpoint.
        effective, config = state()
        if config.get("_lig_embedding_transition", {}).get("phase") == "failed":
            call(owner, "DELETE", f"/datasets/{identifier}/embedding-transition")
            deadline = time.monotonic() + 60
            while time.monotonic() < deadline and "_lig_embedding_transition" in state()[1]:
                time.sleep(2)
            assert "_lig_embedding_transition" not in state()[1], "Could not cancel the failed transition"
        call(owner, "PUT", f"/datasets/{identifier}", json={"embedding_model": original})
        deadline = time.monotonic() + 180
        while time.monotonic() < deadline and state()[0] != original:
            time.sleep(2)
        assert state()[0] == original, "Could not restore the real test embedding model"
        server.shutdown()
        server.server_close()

try:
    alpha, beta, gamma = [account(label) for label in ("alpha", "beta", "gamma")]
    for path in ("/providers", "/models", "/models/default"):
        durations = []
        for _ in range(5):
            started = time.perf_counter()
            call(alpha, "GET", path)
            durations.append(round((time.perf_counter() - started) * 1000, 2))
        print("MODEL_LIST_LATENCY_MS", path, json.dumps(durations), flush=True)
    private = dataset(alpha, "private", "me")
    shared = dataset(alpha, "shared", "team")
    other = dataset(gamma, "private", "team")
    call(gamma, "POST", f"/datasets/{other}/documents", files={"file": ("other-team.txt", b"Other team file isolation fixture", "text/plain")})
    assert call(alpha, "DELETE", f"/tenants/{alpha['id']}/users", allowed=False, json={"user_id": alpha["id"]}).get("code") != 0
    assert call(alpha, "PATCH", f"/tenants/{alpha['id']}", allowed=False, json={}).get("code") != 0
    assert private not in visible(beta) and shared not in visible(beta)
    call(alpha, "POST", f"/tenants/{alpha['id']}/users", json={"email": beta["email"]})
    assert shared in visible(beta) and private not in visible(beta) and other not in visible(beta)
    assert other not in visible(beta, owner_ids=gamma["id"]), "Owner filter bypassed team authorization"
    denied = call(beta, "PUT", f"/datasets/{shared}", allowed=False, json={"permission": "me"})
    assert denied.get("code") != 0, "Member could change owner-only dataset settings"
    denied = call(beta, "GET", f"/datasets/{private}", allowed=False)
    assert denied.get("code") != 0, "Member accessed a private dataset directly"
    denied = call(gamma, "GET", f"/datasets/{shared}", allowed=False)
    assert denied.get("code") != 0, "Unrelated team accessed a shared dataset"
    print("PASS account/private/team/owner-filter/settings isolation")
    from api.db.db_models import DB, Connector, Connector2Kb
    connector_id = uuid.uuid4().hex
    with DB.connection_context():
        Connector.create(id=connector_id, tenant_id=alpha["id"], name=f"lig-e2e-{run_id}-connector", source="local", input_type="event", status="disabled")
        Connector2Kb.create(id=uuid.uuid4().hex, connector_id=connector_id, kb_id=shared)
    call(alpha, "PUT", f"/datasets/{shared}", json={"description": "Do not unlink connectors"})
    with DB.connection_context():
        assert Connector2Kb.get_or_none(connector_id=connector_id, kb_id=shared)
    call(alpha, "PUT", f"/datasets/{shared}", json={"connectors": []})
    with DB.connection_context():
        assert Connector2Kb.get_or_none(connector_id=connector_id, kb_id=shared) is None
    print("PASS omitted connectors are preserved; explicit empty connectors unlink")

    with ThreadPoolExecutor(max_workers=3) as pool:
        results = list(pool.map(lambda user: mcp(user, "http://ragflow-mcp-lig:8080/mcp"), (alpha, beta, gamma)))
    lists = [{row["id"] for row in result["data"]} for result in results]
    assert private in lists[0] and private not in lists[1] and private not in lists[2]
    assert shared in lists[1] and shared not in lists[2]
    summary = mcp(beta, "http://ragflow-mcp-lig:8080/mcp", "list_rag_flow_dataset_summaries")
    assert any(row.get("permission") == "team" for row in summary["data"])
    print("PASS concurrent management MCP and server-side summaries")
    with ThreadPoolExecutor(max_workers=3) as pool:
        official = list(pool.map(lambda user: mcp(user, OFFICIAL_MCP_URL, "ragflow_list_datasets"), (alpha, beta, gamma)))
    official_ids = [{row["id"] for row in rows} for rows in official]
    assert private in official_ids[0] and private not in official_ids[1] and shared in official_ids[1] and shared not in official_ids[2]
    print("PASS concurrent official MCP account/team isolation")
    proxied = mcp(alpha, "http://127.0.0.1/mcp", "ragflow_list_datasets", host="ragflow.mits3.internal")
    assert private in {row["id"] for row in proxied}
    print("PASS official MCP through the company hostname nginx route")
    reused = mcp(beta, "http://ragflow-mcp-lig:8080/mcp", session_user=alpha)
    assert private not in {row["id"] for row in reused["data"]}
    reused_official = mcp(beta, OFFICIAL_MCP_URL, "ragflow_list_datasets", session_user=alpha)
    assert private not in {row["id"] for row in reused_official}
    print("PASS MCP session reuse does not inherit another user's identity")

    uploaded = call(alpha, "POST", f"/datasets/{shared}/documents", files={"file": ("lig-e2e.txt", "사용자별 지식과 팀별 문서를 분리합니다. LIG Knowledge Hub integration test.", "text/plain")})["data"][0]
    call(alpha, "POST", f"/datasets/{shared}/chunks", json={"document_ids": [uploaded["id"]]})
    document = wait_document(alpha, shared, uploaded["id"])
    print("PASS text chunking and Qwen embedding:", document["chunk_count"], "chunks")
    if "--rolling-embedding" in sys.argv:
        rolling_embedding_test(alpha, beta, shared, uploaded["id"])
    from api.db.db_models import DB, Document
    with DB.connection_context():
        Document.update(progress_msg="LIG synthetic progress log\n" * 180000).where(
            (Document.id == uploaded["id"]) & (Document.kb_id == shared)
        ).execute()
    status = mcp(beta, "http://ragflow-mcp-lig:8080/mcp", "get_rag_flow_dataset_processing_status", {"datasetId": shared})
    assert status["data"][0]["progress"] == 1
    assert "progress_msg" not in status["data"][0]
    print("PASS lightweight document status with a progress log larger than the MCP response limit")

    ocr_dataset = dataset(alpha, "ocr", "me")
    # Listing is read-only. Explicitly register the optional local test endpoint.
    providers = call(alpha, "GET", "/providers")["data"]
    if not any(item["name"] == "PaddleOCR" for item in providers):
        call(alpha, "PUT", "/providers", json={"provider_name": "PaddleOCR"})
    call(alpha, "POST", "/providers/PaddleOCR/instances", json={
        "instance_name": "lig-e2e-ocr", "api_key": {
            "paddleocr_api_url": "http://paddleocr:8080",
            "paddleocr_access_token": os.environ["PADDLEOCR_ACCESS_TOKEN"],
            "paddleocr_algorithm": "PP-OCRv5", "paddleocr_api_mode": "job",
        }, "model_info": [{"model_name": "lig-e2e-ocr", "model_type": ["ocr"], "max_tokens": 8192}],
    })
    call(alpha, "PUT", f"/datasets/{ocr_dataset}", json={"parser_config": {
        "layout_recognize": "lig-e2e-ocr@lig-e2e-ocr@PaddleOCR", "chunk_token_num": 512,
        "task_page_size": 40, "paddleocr_direct_render_dpi": 144,
    }})
    pdf = call(alpha, "POST", f"/datasets/{ocr_dataset}/documents", files={"file": ("lig-ocr.pdf", pdf_fixture(), "application/pdf")})["data"][0]
    call(alpha, "POST", f"/datasets/{ocr_dataset}/chunks", json={"document_ids": [pdf["id"]]})
    pdf_result = wait_document(alpha, ocr_dataset, pdf["id"])
    assert pdf_result["chunk_count"] > 0
    print("PASS PaddleOCR PDF to chunks, Qwen embedding and Infinity index:", pdf_result["chunk_count"], "chunks")

    password = secrets.token_urlsafe(16)
    secured = call(alpha, "POST", f"/datasets/{ocr_dataset}/documents",
        data={"document_passwords": json.dumps([password])},
        files={"file": ("lig-secured.pdf", pdf_fixture(password), "application/pdf")})["data"][0]
    call(alpha, "PUT", f"/datasets/{ocr_dataset}", json={"parser_config": {"chunk_token_num": 256}})
    saved = call(alpha, "GET", f"/datasets/{ocr_dataset}/documents", params={"id": secured["id"]})["data"]["docs"][0]
    assert saved.get("parser_config", {}).get("document_password_configured"), "Dataset save lost the sealed document password"
    assert "_lig_document_password_v2" not in json.dumps(saved), "API exposed the sealed document password"
    call(alpha, "POST", f"/datasets/{ocr_dataset}/chunks", json={"document_ids": [secured["id"]]})
    secured_result = wait_document(alpha, ocr_dataset, secured["id"])
    print("PASS encrypted PDF remains parseable after dataset settings save:", secured_result["chunk_count"], "chunks")
    from api.db.db_models import File
    from common.constants import FileSource
    with DB.connection_context():
        foreign_folder = File.get(File.tenant_id == gamma["id"], File.name == f"lig-e2e-{run_id}-private", File.source_type == FileSource.KNOWLEDGEBASE, File.type == "folder").id
    call(alpha, "DELETE", "/datasets", json={"ids": [private]})
    datasets.remove((alpha, private))
    with DB.connection_context():
        assert File.get_or_none(id=foreign_folder) is not None, "Deleting a dataset removed another tenant's same-name folder"
    print("PASS same-name dataset folder deletion is tenant scoped")

    retrieval = {"dataset_ids": [shared], "question": "LIG Knowledge Hub integration test", "similarity_threshold": 0}
    assert call(alpha, "POST", "/retrieval", json=retrieval)["data"]["chunks"], "Completed chunks were not searchable"
    assert call(beta, "POST", "/retrieval", allowed=False, json={**retrieval, "dataset_ids": [other]}).get("code") != 0, "Retrieval exposed an unrelated team's dataset"
    if "--wait-for-recovery" in sys.argv:
        print("READY: run the scoped worker/Infinity recovery test, then send a newline to continue", flush=True)
        if not sys.stdin.readline():
            raise AssertionError("Recovery continuation was not received")
        assert call(alpha, "POST", "/retrieval", json=retrieval)["data"]["chunks"], "Indexed data was not searchable after recovery"
        print("PASS retrieval remains available after worker/Infinity restart")

    call(alpha, "DELETE", f"/tenants/{alpha['id']}/users", json={"user_id": beta["id"]})
    assert shared not in visible(beta)
    denied = call(beta, "GET", f"/datasets/{shared}/documents", allowed=False)
    assert denied.get("code") != 0, "Removed member retained document access"
    assert shared not in {row["id"] for row in mcp(beta, OFFICIAL_MCP_URL, "ragflow_list_datasets")}
    assert shared not in {row["id"] for row in mcp(beta, "http://ragflow-mcp-lig:8080/mcp")["data"]}
    print("PASS membership removal revokes API access")
finally:
    cleanup()
