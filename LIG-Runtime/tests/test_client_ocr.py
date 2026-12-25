import importlib.util
import sys
import types
from contextlib import contextmanager
from pathlib import Path
from unittest.mock import patch

import pytest
from lig_runtime import client_ocr
from PIL import Image


@pytest.mark.parametrize("url", ["http://192.168.1.2:42320", "https://localhost:42320", "https://127.0.0.1:42320", "https://169.254.169.254:42320", "https://8.8.8.8:42320", "https://192.168.1.2:443", "https://user:pass@192.168.1.2:42320", "https://192.168.1.2:42320/evil", "https://192.168.1.2:42320?next=x", None])
def test_endpoint_rejects_ssrf_and_untrusted_destinations(url):
    with pytest.raises(ValueError):
        client_ocr.validate_endpoint(url)


def test_endpoint_admin_allowlist(monkeypatch):
    monkeypatch.setenv("LIG_CLIENT_OCR_NETWORKS", "192.168.10.0/24")
    assert client_ocr.validate_endpoint("https://192.168.10.5:42320/") == "https://192.168.10.5:42320"
    with pytest.raises(ValueError):
        client_ocr.validate_endpoint("https://192.168.1.5:42320")


def test_parser_identity_is_required_before_network():
    with pytest.raises(ValueError):
        client_ocr.parse_on_device("x.pdf", binary=b"%PDF-", layout_recognizer="Client-DeepDOC", parser_config={})


def test_tls_is_verified_without_environment_proxies():
    with client_ocr.device_session({"certificate": "PUBLIC", "token": "private"}) as session:
        assert session.trust_env is False
        assert Path(session.verify).read_text() == "PUBLIC"
        assert session.headers["Authorization"] == "Bearer private"
        path = session.verify
    assert not Path(path).exists()


def test_private_key_cannot_be_registered():
    with pytest.raises(ValueError):
        client_ocr.validate_certificate("-----BEGIN PRIVATE KEY-----")


@pytest.fixture
def gateway(tmp_path, monkeypatch):
    token = tmp_path / "token"
    token.write_text("synthetic-device-" * 4)
    monkeypatch.setenv("OCR_TOKEN_FILE", str(token))
    spec = importlib.util.spec_from_file_location("private_ocr_test", Path(__file__).parents[2] / "LIG-OCR-Client/app.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    yield module
    module.executor.shutdown(wait=True, cancel_futures=True)


def test_wire_format_is_json_and_images_round_trip(gateway):
    picture = Image.new("RGB", (20, 10), "white")
    decoded = client_ocr._decode(gateway.encode({"sections": [("한국어", "@@1\t0\t10\t0\t10##")], "image": picture}))
    assert decoded["sections"][0][0] == "한국어"
    assert decoded["image"].size == (20, 10)


def test_gateway_auth_and_payload_validation(gateway):
    import asyncio

    async def check():
        client = gateway.app.test_client()
        assert (await client.get("/health")).status_code == 401
        headers = {"Authorization": "Bearer " + gateway.TOKEN}
        health = await (await client.get("/health", headers=headers)).get_json()
        assert health == {"engine": "deepdoc", "ready": True, "protocol": 1}
        assert (await client.put("/jobs/" + "a" * 32, headers=headers, data=b"not pdf")).status_code == 400
        assert (await client.get("/jobs/../state", headers=headers)).status_code == 404
        assert (await client.get("/jobs/" + "b" * 32, headers=headers)).status_code == 404
    asyncio.run(check())


def test_certificate_creation_is_offline_and_non_overwriting(tmp_path):
    spec = importlib.util.spec_from_file_location("client_cert_test", Path(__file__).parents[2] / "LIG-OCR-Client/certificates.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    fingerprint = module.create(tmp_path, "192.168.10.5")
    assert len(fingerprint) == 64
    assert client_ocr.validate_certificate((tmp_path / "tls.crt").read_text()) == fingerprint
    with pytest.raises(ValueError):
        module.create(tmp_path, "192.168.10.5")


def test_remote_parser_never_initializes_models_and_restores_page_offsets(monkeypatch):
    class Parser:
        def __init__(self):
            raise AssertionError("Server must not load parser models")

    monkeypatch.setitem(sys.modules, "deepdoc.parser.pdf_parser", types.SimpleNamespace(RAGFlowPdfParser=Parser))
    monkeypatch.setattr(client_ocr, "load_device", lambda owner, engine: {"url": "https://192.168.1.5:42320"} if owner == "alice" else (_ for _ in ()).throw(AssertionError("foreign user")))
    monkeypatch.setattr(client_ocr, "check_device", lambda *args: None)
    from lig_runtime import pdf_range

    monkeypatch.setattr(pdf_range, "slice_pdf", lambda data, first, last: data)
    result = {"sections": [["text", "tag"]], "tables": [[[None, "<table></table>"], [[0, 0, 10, 0, 10]]]], "page_images": []}
    class Session:
        def put(self, *args, **kwargs):
            return types.SimpleNamespace(status_code=202)
        def get(self, *args, **kwargs):
            return types.SimpleNamespace(status_code=200, json=lambda: {"state": "done", "result": result})
        def delete(self, *args, **kwargs):
            pass
    @contextmanager
    def session(config):
        yield Session()
    monkeypatch.setattr(client_ocr, "device_session", session)
    token = client_ocr._OWNER.set("alice")
    try:
        sections, tables, parser = client_ocr.parse_on_device("test.pdf", b"PDF", 40, 80, layout_recognizer="Client-DeepDOC", parser_config={"_lig_client_owner": "forged-other-user"})
    finally:
        client_ocr._OWNER.reset(token)
    assert sections == [["text", "tag"]]
    assert tables[0][1][0][0] == 40
    assert parser.page_from == 40


def test_revoked_or_foreign_device_never_receives_a_document(monkeypatch):
    monkeypatch.setattr(client_ocr, "load_device", lambda *args: (_ for _ in ()).throw(ValueError("not registered")))
    token = client_ocr._OWNER.set("bob")
    try:
        with patch.object(client_ocr, "device_session") as session, pytest.raises(ValueError, match="not registered"):
            client_ocr.parse_on_device("x.pdf", b"PDF", layout_recognizer="Client-DeepDOC", parser_config={"_lig_client_owner": "alice"})
    finally:
        client_ocr._OWNER.reset(token)
    session.assert_not_called()


def test_context_identity_isolated_between_concurrent_users(monkeypatch):
    from concurrent.futures import ThreadPoolExecutor

    @contextmanager
    def connection():
        yield
    fake_db = types.SimpleNamespace(connection_context=connection)
    fake_doc = types.SimpleNamespace(get_by_id=lambda identity: types.SimpleNamespace(created_by=identity))
    monkeypatch.setitem(sys.modules, "api.db.db_models", types.SimpleNamespace(DB=fake_db, Document=fake_doc))
    def execute(identity):
        return client_ocr.run_document_chunker(lambda *a, **kw: client_ocr._OWNER.get(), "x.pdf", document_id=identity, parser_config={"layout_recognize": "Client-DeepDOC", "_lig_client_owner": "forged"})
    with ThreadPoolExecutor(max_workers=2) as pool:
        assert list(pool.map(execute, ["alice", "bob"])) == ["alice", "bob"]
    assert client_ocr._OWNER.get() is None


def test_company_profile_blocks_local_pdf_ocr_but_preserves_plain_text(monkeypatch):
    monkeypatch.setenv("LIG_CLIENT_OCR_ONLY", "true")
    with pytest.raises(ValueError, match="개인 PC OCR"):
        client_ocr.run_document_chunker(lambda *a, **kw: "unexpected", "x.pdf", document_id="alice", parser_config={"layout_recognize": "Docling"})
    assert client_ocr.run_document_chunker(lambda *a, **kw: "plain", "x.pdf", document_id="alice", parser_config={"layout_recognize": "Plain Text"}) == "plain"


@pytest.mark.parametrize("selection", [None, "", "DeepDOC", "deepdoc"])
def test_company_defaults_and_existing_server_selections_use_client(monkeypatch, selection):
    monkeypatch.setenv("LIG_CLIENT_OCR_ONLY", "true")
    config = {"layout_recognize": selection, "chunk_token_num": 321}
    result = client_ocr.normalize_parser_config(config)
    assert result == {"layout_recognize": "Client-DeepDOC", "chunk_token_num": 321}
    assert config["layout_recognize"] == selection


def test_ocr_policy_preserves_non_company_and_explicit_parser_choices(monkeypatch):
    monkeypatch.delenv("LIG_CLIENT_OCR_ONLY", raising=False)
    assert client_ocr.ocr_policy() == {"client_only": False, "default_parser": "DeepDOC"}
    assert client_ocr.normalize_parser_config({}) == {}
    monkeypatch.setenv("LIG_CLIENT_OCR_ONLY", "true")
    assert client_ocr.ocr_policy() == {"client_only": True, "default_parser": "Client-DeepDOC"}
    for choice in ["Client-DeepDOC", "Client-PaddleOCR-VL", "Plain Text"]:
        assert client_ocr.normalize_parser_config({"layout_recognize": choice})["layout_recognize"] == choice
    assert client_ocr.normalize_parser_config({}, "table") == {}


def test_company_old_pdf_uses_its_uploader_and_canonical_config(monkeypatch):
    monkeypatch.setenv("LIG_CLIENT_OCR_ONLY", "true")
    @contextmanager
    def connection():
        yield
    monkeypatch.setitem(sys.modules, "api.db.db_models", types.SimpleNamespace(
        DB=types.SimpleNamespace(connection_context=connection),
        Document=types.SimpleNamespace(get_by_id=lambda _: types.SimpleNamespace(created_by="uploader")),
    ))
    config = {"layout_recognize": "DeepDOC"}
    owner, selection = client_ocr.run_document_chunker(
        lambda *a, **kw: (client_ocr._OWNER.get(), kw["parser_config"]["layout_recognize"]),
        "old.pdf", document_id="doc", parser_config=config,
    )
    assert (owner, selection) == ("uploader", "Client-DeepDOC")
    assert config["layout_recognize"] == "DeepDOC"
    assert client_ocr._OWNER.get() is None


def test_policy_route_is_public_non_secret_and_not_cached(monkeypatch):
    import asyncio

    from quart import Quart
    monkeypatch.setenv("LIG_CLIENT_OCR_ONLY", "true")
    monkeypatch.setitem(sys.modules, "api.apps", types.SimpleNamespace(current_user=None, login_required=lambda fn: fn))
    app = Quart("policy-test")
    client_ocr.register_routes(app)
    async def check():
        response = await app.test_client().get("/v1/client_ocr/policy")
        assert response.status_code == 200
        assert "no-store" in response.headers["Cache-Control"]
        assert (await response.get_json())["data"] == {"client_only": True, "default_parser": "Client-DeepDOC"}
    asyncio.run(check())


def test_forged_owner_json_never_authorizes_remote_parsing():
    with pytest.raises(ValueError, match="소유자"):
        client_ocr.parse_on_device("x.pdf", b"PDF", layout_recognizer="Client-DeepDOC", parser_config={"_lig_client_owner": "alice"})


def test_durable_device_secrets_survive_key_rotation_without_redis(monkeypatch):
    import base64

    old = base64.b64encode(b"a" * 32).decode()
    new = base64.b64encode(b"b" * 32).decode()
    monkeypatch.setenv("LIG_DOCUMENT_PASSWORD_KEY", old)
    monkeypatch.setenv("LIG_DOCUMENT_PASSWORD_KEY_ID", "old")
    monkeypatch.delenv("LIG_DOCUMENT_PASSWORD_PREVIOUS_KEYS", raising=False)
    sealed = client_ocr._cipher().encrypt(b"private device credential")
    monkeypatch.setenv("LIG_DOCUMENT_PASSWORD_KEY", new)
    monkeypatch.setenv("LIG_DOCUMENT_PASSWORD_KEY_ID", "new")
    monkeypatch.setenv("LIG_DOCUMENT_PASSWORD_PREVIOUS_KEYS", "old:" + old)
    assert client_ocr._cipher().decrypt(sealed) == b"private device credential"


def test_vl_client_uses_layout_endpoint_and_actual_parser_preserves_korean(gateway, monkeypatch):
    from io import BytesIO

    from lig_runtime.company_ocr import convert_response
    from pypdf import PdfWriter

    monkeypatch.setattr(gateway, "ENGINE", "paddleocr-vl")
    writer = PdfWriter()
    writer.add_blank_page(200, 300)
    buffer = BytesIO()
    writer.write(buffer)
    result = convert_response({"data": {"text": {"bbox": [10, 20, 100, 80], "label": "text", "data": [{"text": "개인 OCR 한국어 시험", "bbox": [10, 20, 100, 80]}]}}})
    sent = []
    def post(url, **kwargs):
        assert url == "http://paddleocr-vl-api:8080/layout-parsing"
        assert kwargs["json"]["fileType"] == 1
        assert kwargs["json"]["file"]
        assert "Authorization" not in kwargs["headers"]
        sent.append(url)
        return types.SimpleNamespace(status_code=200, json=lambda: {"errorCode": 0, "result": result})
    with patch("deepdoc.parser.paddleocr_parser.requests.post", side_effect=post):
        response = client_ocr._decode(gateway.parse_pdf(buffer.getvalue(), lambda *a, **kw: None))
    assert len(sent) == 1
    assert response["sections"][0][0] == "개인 OCR 한국어 시험"
    assert response["page_images"][0].size == (200, 300)


@pytest.mark.parametrize("tls_failure", [False, True])
def test_offline_wait_is_cancelable_and_bad_tls_never_sends_pdf(monkeypatch, tls_failure):
    import requests
    from lig_runtime import pdf_range

    monkeypatch.setitem(sys.modules, "deepdoc.parser.pdf_parser", types.SimpleNamespace(RAGFlowPdfParser=object))
    monkeypatch.setattr(pdf_range, "slice_pdf", lambda data, first, last: data)
    device = {"url": "https://192.168.1.5:42320"}
    monkeypatch.setattr(client_ocr, "load_device", lambda *args: device)
    error = requests.exceptions.SSLError("wrong certificate") if tls_failure else requests.ConnectionError("offline")
    monkeypatch.setattr(client_ocr, "check_device", lambda *args: (_ for _ in ()).throw(error))
    submitted = []
    @contextmanager
    def session(config):
        yield types.SimpleNamespace(put=lambda *a, **kw: submitted.append(True))
    monkeypatch.setattr(client_ocr, "device_session", session)
    def canceled(*args, **kwargs):
        raise RuntimeError("test cancellation")
    token = client_ocr._OWNER.set("alice")
    try:
        with pytest.raises((RuntimeError, ValueError), match="인증서|cancellation"):
            client_ocr.parse_on_device("x.pdf", b"PDF", callback=canceled, layout_recognizer="Client-DeepDOC")
    finally:
        client_ocr._OWNER.reset(token)
    assert submitted == []


def test_client_parse_completion_does_not_mark_server_task_complete(gateway, monkeypatch):
    import threading

    canceled = threading.Event()
    gateway.jobs["test"] = {"state": "running", "updated": 0, "cancel": canceled}
    def parse(source, callback):
        callback(1.0, "OCR complete")
        return {"sections": []}
    monkeypatch.setattr(gateway, "parse_pdf", parse)
    gateway.run_job("test", b"PDF", canceled)
    assert gateway.jobs["test"]["state"] == "done"
    assert gateway.jobs["test"]["progress"] < 1


def test_expiry_removes_finished_results_but_never_a_long_running_pdf(gateway):
    import time

    gateway.jobs["done"] = {"state": "done", "updated": time.monotonic() - 4000}
    gateway.jobs["long-pdf"] = {"state": "running", "updated": time.monotonic() - 4000}
    gateway.expire_finished()
    assert "done" not in gateway.jobs and "long-pdf" in gateway.jobs


def test_canceled_worker_cannot_fail_a_replacement_job(gateway, monkeypatch):
    import threading

    old = threading.Event()
    new = threading.Event()
    gateway.jobs["same"] = {"state": "running", "cancel": old}
    def parse(source, callback):
        old.set()
        gateway.jobs["same"] = {"state": "running", "cancel": new}
        callback(0.5, "stale work")
    monkeypatch.setattr(gateway, "parse_pdf", parse)
    gateway.run_job("same", b"PDF", old)
    assert gateway.jobs["same"]["state"] == "running"
    assert "message" not in gateway.jobs["same"]


def test_paddle_pipeline_dns_alias_matches_offline_image_contract():
    import yaml

    compose = yaml.safe_load((Path(__file__).parents[2] / "LIG-OCR-Client/compose.yml").read_text())
    assert "paddleocr-vlm-server" in compose["services"]["paddleocr-vl-vlm"]["networks"]["ocr"]["aliases"]
    assert "gpus" not in compose["services"]["paddleocr-vl-api"]


def test_existing_client_certificate_validates_key_san_and_token(tmp_path):
    spec = importlib.util.spec_from_file_location("review_cert", Path(__file__).parents[2] / "LIG-OCR-Client/certificates.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    first, second = tmp_path / "first", tmp_path / "second"
    fingerprint = module.create(first, "192.168.10.5")
    module.create(second, "192.168.10.6")
    assert module.validate(first, "192.168.10.5") == fingerprint
    with pytest.raises(ValueError, match="SAN"):
        module.validate(first, "192.168.10.6")
    saved_key = (first / "tls.key").read_bytes()
    (first / "tls.key").write_bytes((second / "tls.key").read_bytes())
    with pytest.raises(ValueError, match="private key"):
        module.validate(first, "192.168.10.5")
    (first / "tls.key").write_bytes(saved_key)
    (first / "device.token").unlink()
    with pytest.raises(FileNotFoundError):
        module.validate(first, "192.168.10.5")


@pytest.mark.parametrize("case", ["ack-loss", "upload-disconnected", "revoked-before-send", "revoked-after-reply"])
def test_upload_recovery_cleanup_and_revocation(monkeypatch, case):
    import requests
    from lig_runtime import pdf_range

    monkeypatch.setitem(sys.modules, "deepdoc.parser.pdf_parser", types.SimpleNamespace(RAGFlowPdfParser=type("ModelFreeParser", (), {})))
    monkeypatch.setattr(pdf_range, "slice_pdf", lambda data, first, last: data)
    device = {"url": "https://192.168.10.5:42320"}
    changed = False
    def load(*args):
        return {**device, "changed": True} if changed else device
    def health(*args):
        nonlocal changed
        changed = case == "revoked-before-send"
    monkeypatch.setattr(client_ocr, "load_device", load)
    monkeypatch.setattr(client_ocr, "check_device", health)
    calls = []
    class Session:
        def put(self, *args, **kwargs):
            calls.append("put")
            if case in {"ack-loss", "upload-disconnected"}:
                raise requests.Timeout("lost acknowledgement")
            return types.SimpleNamespace(status_code=202)
        def get(self, *args, **kwargs):
            nonlocal changed
            calls.append("get")
            if case == "upload-disconnected":
                raise requests.ConnectionError("disconnected")
            changed = case == "revoked-after-reply"
            return types.SimpleNamespace(status_code=200, json=lambda: {"state": "done", "result": {"sections": [], "tables": [], "page_images": []}})
        def delete(self, *args, **kwargs):
            calls.append("delete")
    @contextmanager
    def session(*args):
        yield Session()
    monkeypatch.setattr(client_ocr, "device_session", session)
    token = client_ocr._OWNER.set("alice")
    try:
        if case == "ack-loss":
            client_ocr.parse_on_device("x.pdf", b"PDF", layout_recognizer="Client-DeepDOC")
        else:
            with pytest.raises((ValueError, requests.RequestException, client_ocr.ClientOcrPending)):
                client_ocr.parse_on_device("x.pdf", b"PDF", layout_recognizer="Client-DeepDOC")
    finally:
        client_ocr._OWNER.reset(token)
    assert calls.count("put") == (0 if case == "revoked-before-send" else 1)
    assert calls.count("delete") == (0 if case in {"revoked-before-send", "upload-disconnected"} else 1)


def test_changed_client_token_is_not_treated_as_an_offline_pc(monkeypatch):
    @contextmanager
    def session(*args):
        yield types.SimpleNamespace(get=lambda *a, **kw: types.SimpleNamespace(status_code=401))
    monkeypatch.setattr(client_ocr, "device_session", session)
    with pytest.raises(ValueError, match="토큰"):
        client_ocr.check_device({"url": "https://192.168.10.5:42320"}, "deepdoc")


def test_vl_readiness_requires_the_gpu_model_not_only_the_cpu_api(gateway, monkeypatch):
    import asyncio

    import requests

    monkeypatch.setattr(gateway, "ENGINE", "paddleocr-vl")
    def health(url, **kwargs):
        if "paddleocr-vlm-server" in url:
            raise requests.ConnectionError("GPU model restarting")
        return types.SimpleNamespace(status_code=200)
    async def check():
        client = gateway.app.test_client()
        response = await client.get("/health", headers={"Authorization": "Bearer " + gateway.TOKEN})
        assert (await response.get_json())["ready"] is False
    with patch("requests.get", side_effect=health):
        asyncio.run(check())


def test_parallel_paddle_jobs_protect_native_rendering_but_not_ocr_requests(monkeypatch):
    import threading
    from concurrent.futures import ThreadPoolExecutor
    from io import BytesIO

    import pdfplumber.page
    from deepdoc.parser.paddleocr_parser import PaddleOCRParser
    from lig_runtime.company_ocr import convert_response
    from lig_runtime.pdf_range import _PDFIUM_LOCK
    from pypdf import PdfWriter

    writer = PdfWriter()
    writer.add_blank_page(200, 300)
    buffer = BytesIO()
    writer.write(buffer)
    original = pdfplumber.page.Page.to_image
    def render(page, *args, **kwargs):
        assert _PDFIUM_LOCK.locked(), "PDFium rendering must be protected"
        return original(page, *args, **kwargs)
    monkeypatch.setattr(pdfplumber.page.Page, "to_image", render)
    rendezvous = threading.Barrier(2)
    response = convert_response({"data": {"t": {"bbox": [1, 1, 50, 30], "label": "text", "data": [{"text": "동시 OCR", "bbox": [1, 1, 50, 30]}]}}})
    def post(*args, **kwargs):
        # Both requests must arrive concurrently; a lock around the entire OCR
        # would leave the second rendering blocked and break this barrier.
        rendezvous.wait(timeout=10)
        return types.SimpleNamespace(status_code=200, json=lambda: {"result": response})
    def parse(_):
        parser = PaddleOCRParser(base_url="http://paddleocr-vl-api:8080/layout-parsing", api_mode="direct-image", direct_workers=1)
        return parser.parse_pdf("test.pdf", binary=buffer.getvalue())[0][0][0]
    with patch("deepdoc.parser.paddleocr_parser.requests.post", side_effect=post), ThreadPoolExecutor(max_workers=2) as pool:
        assert list(pool.map(parse, [0, 1])) == ["동시 OCR", "동시 OCR"]


def test_client_only_server_rejects_deepdoc_model_loading_outside_document_tasks(monkeypatch):
    from deepdoc.parser.pdf_parser import RAGFlowPdfParser

    monkeypatch.setenv("LIG_CLIENT_OCR_ONLY", "true")
    with pytest.raises(ValueError, match="개인 PC OCR"):
        RAGFlowPdfParser()
