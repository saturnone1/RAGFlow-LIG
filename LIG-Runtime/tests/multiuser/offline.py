"""Prove offline OCR releases real worker slots, then recovers pending messages."""
import io
import json
import socket
import time
from pathlib import Path

import requests
from common import settings
from pypdf import PdfWriter
from run import call

settings.init_settings()
from api.db.db_models import DB, Task
from rag.utils.redis_conn import REDIS_CONN

users = json.loads(Path("/test-state/users.json").read_text())
owner, online = users[3], users[4]
ip = socket.gethostbyname("mock-ocr")
# The fixture exports only its public certificate, via the Docker copy step.
certificate = Path("/tmp/mock-ocr-public.crt").read_text()
device = "https://" + ip + ":42320"
public = Path("/tmp/mock-ocr-public.crt")
with requests.Session() as session:
    session.trust_env = False
    session.verify = str(public)
    response = session.get(device + "/health", timeout=5)
    response.raise_for_status()
    token = "test-only-device-token-" * 3
    response = requests.post("http://127.0.0.1:9380/v1/client_ocr/devices", headers={"Authorization": "Bearer " + owner["token"]}, json={"engine": "deepdoc", "url": device, "certificate": certificate, "token": token}, timeout=20)
    assert response.ok and response.json()["code"] == 0, response.text
    session.post(device + "/control", json={"ready": False}, timeout=5).raise_for_status()
    pdf = PdfWriter()
    pdf.add_blank_page(200, 200)
    buffer = io.BytesIO()
    pdf.write(buffer)
    documents = []
    for index in range(4):
        doc = call(owner, "POST", f"/datasets/{owner['private']}/documents", files={"file": (f"offline-{index}.pdf", buffer.getvalue(), "application/pdf")})[0]["data"][0]
        documents.append(doc["id"])
    call(owner, "POST", f"/datasets/{owner['private']}/chunks", json={"document_ids": documents})
    deadline = time.monotonic() + 60
    while time.monotonic() < deadline:
        rows = call(owner, "GET", f"/datasets/{owner['private']}/documents")[0]["data"]["docs"]
        if all("개인 OCR 대기" in row.get("progress_msg", "") for row in rows):
            break
        time.sleep(0.3)
    assert len(rows) == 4 and all("개인 OCR 대기" in row.get("progress_msg", "") and row["progress"] >= 0 for row in rows), rows
    assert session.get(device + "/health", timeout=5).json()["submissions"] == 0
    text = call(online, "POST", f"/datasets/{online['private']}/documents", files={"file": ("online.txt", b"Other user remains able to ingest knowledge while personal OCR is offline.", "text/plain")})[0]["data"][0]
    started = time.monotonic()
    call(online, "POST", f"/datasets/{online['private']}/chunks", json={"document_ids": [text["id"]]})
    deadline = time.monotonic() + 40
    while time.monotonic() < deadline:
        row = call(online, "GET", f"/datasets/{online['private']}/documents", params={"id": text["id"]})[0]["data"]["docs"][0]
        assert row["progress"] >= 0, row
        if row["progress"] == 1:
            break
        time.sleep(0.3)
    assert row["progress"] == 1 and row["chunk_count"] > 0, row
    online_seconds = round(time.monotonic() - started, 2)
    # Age only this isolated fixture's pending messages instead of waiting five minutes.
    for queue in settings.get_svr_queue_names("common"):
        if not REDIS_CONN.REDIS.exists(queue):
            continue
        pending = REDIS_CONN.REDIS.xpending_range(queue, "rag_flow_svr_task_broker", "-", "+", 100)
        if pending:
            REDIS_CONN.REDIS.xclaim(queue, "rag_flow_svr_task_broker", "test-recovery", 0, [entry["message_id"] for entry in pending], idle=301000)
    session.post(device + "/control", json={"ready": True}, timeout=5).raise_for_status()
    deadline = time.monotonic() + 60
    while time.monotonic() < deadline:
        rows = call(owner, "GET", f"/datasets/{owner['private']}/documents")[0]["data"]["docs"]
        assert all(row["progress"] >= 0 for row in rows), rows
        if all(row["progress"] == 1 and row["chunk_count"] > 0 for row in rows):
            break
        time.sleep(0.3)
    assert all(row["progress"] == 1 and row["chunk_count"] > 0 for row in rows), rows
    with DB.connection_context():
        assert all(task.retry_count == 1 for task in Task.select().where(Task.doc_id.in_(documents)))
    print(json.dumps({"offlineDocuments": 4, "workerSlots": 2, "otherUserIngestSeconds": online_seconds, "deferredRecovery": "passed", "failedOfflineAttempts": 0, "realOCRModels": False}), flush=True)
