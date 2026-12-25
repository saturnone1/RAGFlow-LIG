"""Run inside the API container against an isolated HTTPS OCR test container."""

import io
import json
import os
import secrets
import time
import uuid
from pathlib import Path

import requests
from pypdf import PdfWriter
from pypdf.generic import DictionaryObject, NameObject, DecodedStreamObject

from api.utils.crypt import crypt

BASE = os.environ.get("LIG_OCR_TEST_SERVER", "http://127.0.0.1")
RUN = uuid.uuid4().hex[:10]
accounts = []
datasets = []


def call(user, method, path, **kwargs):
    response = requests.request(method, BASE + path, headers={"Authorization": "Bearer " + user["token"]} if user else {}, timeout=90, **kwargs)
    return response, response.json()


def ok(user, method, path, **kwargs):
    response, body = call(user, method, path, **kwargs)
    assert response.ok and body.get("code") == 0, f"{method} {path}: {body.get('message')}"
    return body.get("data")


def account(label):
    email = f"lig-private-ocr-{RUN}-{label}@example.com"
    password = crypt(secrets.token_urlsafe(24))
    ok(None, "POST", "/api/v1/users", json={"nickname": "Private OCR test", "email": email, "password": password})
    response, login = call(None, "POST", "/api/v1/auth/login", json={"email": email, "password": password})
    assert login["code"] == 0
    user = {"id": login["data"]["id"], "email": email, "token": response.headers["Authorization"]}
    accounts.append(user)
    user["token"] = ok(user, "POST", "/api/v1/system/tokens")["token"]
    return user


def fixture():
    writer = PdfWriter()
    page = writer.add_blank_page(612, 792)
    font = DictionaryObject({NameObject("/Type"): NameObject("/Font"), NameObject("/Subtype"): NameObject("/Type1"), NameObject("/BaseFont"): NameObject("/Helvetica")})
    page[NameObject("/Resources")] = DictionaryObject({NameObject("/Font"): DictionaryObject({NameObject("/F1"): writer._add_object(font)})})
    text = DecodedStreamObject()
    text.set_data(b"BT /F1 20 Tf 40 740 Td (Private OCR device integration test.) Tj 0 -40 Td (User documents must remain isolated.) Tj ET")
    page[NameObject("/Contents")] = writer._add_object(text)
    output = io.BytesIO()
    writer.write(output)
    return output.getvalue()


try:
    startup_deadline = time.monotonic() + 120
    while time.monotonic() < startup_deadline:
        try:
            if requests.get(BASE + "/api/v1/system/healthz", timeout=3).status_code == 200:
                break
        except requests.RequestException:
            pass
        time.sleep(2)
    else:
        raise AssertionError("API startup readiness timed out before creating test accounts")
    alice, bob = account("alice"), account("bob")
    state = Path(os.environ["LIG_OCR_TEST_STATE"])
    payload = {"url": os.environ["LIG_OCR_TEST_URL"], "certificate": (state / "tls.crt").read_text(),
               "token": (state / "device.token").read_text().strip(), "engine": "deepdoc"}
    assert call(None, "GET", "/v1/client_ocr/devices")[0].status_code == 401
    ok(alice, "POST", "/v1/client_ocr/devices", json=payload)
    devices = ok(alice, "GET", "/v1/client_ocr/devices")
    assert "no-store" in call(alice, "GET", "/v1/client_ocr/devices")[0].headers.get("Cache-Control", "")
    assert len(devices) == 1 and set(devices[0]) == {"id", "engine"}
    assert ok(bob, "GET", "/v1/client_ocr/devices") == []
    assert call(bob, "POST", "/v1/client_ocr/devices", json=payload)[0].status_code == 403
    ok(bob, "DELETE", "/v1/client_ocr/devices/deepdoc")
    assert len(ok(alice, "GET", "/v1/client_ocr/devices")) == 1
    ok(alice, "POST", "/v1/client_ocr/devices/deepdoc/check")
    assert call(alice, "POST", "/v1/client_ocr/devices", json={**payload, "certificate": "invalid certificate"})[0].status_code == 400
    print("PASS: real HTTPS trust, authenticated registration, private device lists, cross-account registration/delete denial", flush=True)

    ok(alice, "PUT", "/api/v1/providers", json={"provider_name": "HuggingFace"})
    ok(alice, "POST", "/api/v1/providers/HuggingFace/instances", json={
        "instance_name": "private-ocr-e2e", "api_key": "synthetic", "base_url": "http://qwen3-embedding:8080",
        "model_info": [{"model_name": "Qwen/Qwen3-Embedding-0.6B", "model_type": ["embedding"], "max_tokens": 32768}]})
    models = ok(alice, "GET", "/api/v1/models")
    model = next(m["model_id"] for m in models if m.get("instance_name") == "private-ocr-e2e")
    created = ok(alice, "POST", "/api/v1/datasets", json={"name": "Private OCR " + RUN, "permission": "me", "embedding_model": model,
        "parser_config": {"layout_recognize": "Client-DeepDOC", "chunk_token_num": 256}})
    dataset_id = created["id"]
    datasets.append((alice, dataset_id))
    doc = ok(alice, "POST", f"/api/v1/datasets/{dataset_id}/documents", files={"file": ("private-ocr.pdf", fixture(), "application/pdf")})[0]
    ok(alice, "POST", f"/api/v1/datasets/{dataset_id}/chunks", json={"document_ids": [doc["id"]]})
    deadline = time.monotonic() + 600
    while time.monotonic() < deadline:
        status = ok(alice, "GET", f"/api/v1/datasets/{dataset_id}/documents", params={"id": doc["id"]})["docs"][0]
        if status.get("progress", 0) < 0:
            raise AssertionError(status.get("progress_msg", "")[-2000:])
        if status.get("progress", 0) >= 1 and status.get("chunk_count", 0) > 0:
            break
        time.sleep(3)
    else:
        raise AssertionError("Private OCR ingestion timed out")
    chunks = ok(alice, "GET", f"/api/v1/datasets/{dataset_id}/documents/{doc['id']}/chunks")["chunks"]
    assert chunks and "Private OCR" in json.dumps(chunks)
    assert call(bob, "GET", f"/api/v1/datasets/{dataset_id}/documents")[1].get("code") != 0
    print("PASS: isolated DeepDOC client -> PDF positions/images -> server chunking -> embedding -> Infinity; foreign document access denied", flush=True)
    ok(alice, "PUT", f"/api/v1/datasets/{dataset_id}", json={"permission": "team"})
    ok(alice, "POST", f"/api/v1/tenants/{alice['id']}/users", json={"email": bob["email"]})
    foreign = ok(bob, "POST", f"/api/v1/datasets/{dataset_id}/documents", files={"file": ("team-member.pdf", fixture(), "application/pdf")})[0]
    ok(alice, "POST", f"/api/v1/datasets/{dataset_id}/chunks", json={"document_ids": [foreign["id"]]})
    deadline = time.monotonic() + 120
    while time.monotonic() < deadline:
        status = ok(alice, "GET", f"/api/v1/datasets/{dataset_id}/documents", params={"id": foreign["id"]})["docs"][0]
        if status.get("progress", 0) < 0:
            assert "업로더" in status.get("progress_msg", "") and "등록되지" in status.get("progress_msg", "")
            break
        time.sleep(2)
    else:
        raise AssertionError("Team member document used an incorrect OCR owner")
    print("PASS: team owner reprocessing a member's PDF never borrows the owner's OCR PC", flush=True)
finally:
    for user, identifier in datasets:
        try:
            ok(user, "DELETE", "/api/v1/datasets", json={"ids": [identifier]})
        except Exception:
            print("Test dataset cleanup requires attention:", identifier)
    from common import settings
    settings.init_settings()
    from api.db.db_models import DB, User, UserTenant, Tenant, APIToken, TenantModelProvider, TenantModelInstance, TenantModel, File, Knowledgebase
    from lig_runtime.client_ocr import device_model
    with DB.atomic():
        for user in accounts:
            assert user["email"].startswith("lig-private-ocr-" + RUN)
            if Knowledgebase.select().where(Knowledgebase.tenant_id == user["id"]).exists():
                continue
            device_model().delete().where(device_model().owner_id == user["id"]).execute()
            provider_ids = [p.id for p in TenantModelProvider.select().where(TenantModelProvider.tenant_id == user["id"])]
            instance_ids = [p.id for p in TenantModelInstance.select().where(TenantModelInstance.provider_id.in_(provider_ids))]
            TenantModel.delete().where(TenantModel.instance_id.in_(instance_ids)).execute()
            TenantModelInstance.delete().where(TenantModelInstance.id.in_(instance_ids)).execute()
            TenantModelProvider.delete().where(TenantModelProvider.id.in_(provider_ids)).execute()
            APIToken.delete().where(APIToken.tenant_id == user["id"]).execute()
            File.delete().where(File.tenant_id == user["id"]).execute()
            UserTenant.delete().where((UserTenant.user_id == user["id"]) | (UserTenant.tenant_id == user["id"])).execute()
            Tenant.delete().where(Tenant.id == user["id"]).execute()
            User.delete().where((User.id == user["id"]) & (User.email == user["email"])).execute()
