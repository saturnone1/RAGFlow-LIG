"""Private OCR device registry and authenticated, certificate-verified transport."""

from __future__ import annotations

import base64
import hashlib
import ipaddress
import json
import logging
import math
import os
import tempfile
import time
import uuid
from contextlib import contextmanager
from contextvars import ContextVar
from functools import lru_cache
from io import BytesIO
from pathlib import Path
from urllib.parse import urlsplit

import requests
from cryptography import x509
from cryptography.fernet import Fernet, MultiFernet
from cryptography.hazmat.primitives.serialization import Encoding
from PIL import Image

ENGINES = {"Client-PaddleOCR-VL": "paddleocr-vl", "Client-DeepDOC": "deepdoc"}
_OWNER = ContextVar("lig_client_ocr_document_owner", default=None)
_JOB = ContextVar("lig_client_ocr_task", default=None)


def ocr_policy():
    private_only = os.environ.get("LIG_CLIENT_OCR_ONLY", "false").lower() == "true"
    return {"client_only": private_only, "default_parser": "Client-DeepDOC" if private_only else "DeepDOC"}


def normalize_parser_config(config, chunk_method="naive"):
    """Move default/old server OCR selections to the personal path in company mode."""
    result = dict(config or {})
    if (ocr_policy()["client_only"]
            and chunk_method in {"naive", "manual", "paper", "book", "laws", "presentation", "one"}
            and result.get("layout_recognize") in (None, "", "DeepDOC", "deepdoc")):
        result["layout_recognize"] = "Client-DeepDOC"
    return result


def run_document_chunker(chunker, filename, *, document_id, task_id=None, **kwargs):
    """Bind trusted document ownership inside the parser thread, never in JSON."""
    config = kwargs.get("parser_config") or {}
    if filename.lower().endswith(".pdf"):
        config = normalize_parser_config(config)
        kwargs["parser_config"] = config
    selection = config.get("layout_recognize", "DeepDOC")
    if (os.environ.get("LIG_CLIENT_OCR_ONLY", "false").lower() == "true"
            and filename.lower().endswith(".pdf")
            and selection not in {*ENGINES, "Plain Text", "plaintext"}):
        raise ValueError("이 서버는 개인 PC OCR 전용입니다. PDF 파서를 '내 PC · PaddleOCR-VL' 또는 '내 PC · DeepDOC'으로 선택하십시오. 텍스트 PDF는 Plain Text도 가능합니다.")
    owner = None
    if selection in ENGINES:
        from api.db.db_models import DB, Document

        with DB.connection_context():
            owner = Document.get_by_id(document_id).created_by
    token = _OWNER.set(owner)
    job_token = _JOB.set(task_id or uuid.uuid4().hex)
    try:
        return chunker(filename, **kwargs)
    finally:
        _OWNER.reset(token)
        _JOB.reset(job_token)


class DeviceUnavailable(RuntimeError):
    pass


class ClientOcrPending(RuntimeError):
    """Leave the durable queue message pending without occupying a parser slot."""


def validate_endpoint(url):
    if not isinstance(url, str):
        raise ValueError("OCR URL must be a string")  # noqa: TRY004 -- user configuration validation
    parsed = urlsplit(url)
    try:
        address = ipaddress.ip_address(parsed.hostname or "")
    except ValueError as exc:
        raise ValueError("OCR 주소에는 클라이언트 PC의 고정 IP를 사용하십시오.") from exc
    if (parsed.scheme != "https" or parsed.port != 42320 or parsed.username
            or parsed.password or parsed.path not in {"", "/"} or parsed.query or parsed.fragment):
        raise ValueError("OCR 주소 형식은 https://클라이언트IP:42320 입니다.")
    networks = os.environ.get("LIG_CLIENT_OCR_NETWORKS", "10.0.0.0/8,172.16.0.0/12,192.168.0.0/16")
    if (address.is_loopback or address.is_link_local or address.is_multicast or address.is_unspecified
            or not any(address in ipaddress.ip_network(n.strip()) for n in networks.split(",") if n.strip())):
        raise ValueError("관리자가 허용한 클라이언트 OCR 네트워크가 아닙니다.")
    return url.rstrip("/")


def validate_certificate(pem):
    if not isinstance(pem, str) or len(pem) > 16384 or "PRIVATE KEY" in pem:
        raise ValueError("공개 인증서만 등록하십시오.")
    certificate = x509.load_pem_x509_certificate(pem.encode("ascii"))
    return hashlib.sha256(certificate.public_bytes(Encoding.DER)).hexdigest()


def _cipher():
    from lig_runtime.document_password import _keyring

    # The persistent deployment keyring survives Redis replacement and supports
    # operator key rotation. Never encrypt durable settings with Redis session keys.
    active, keys = _keyring()
    ordered = [keys[active], *(key for identity, key in keys.items() if identity != active)]
    return MultiFernet([Fernet(base64.urlsafe_b64encode(hashlib.sha256(key + b"/lig-client-ocr/v1").digest())) for key in ordered])


@lru_cache(maxsize=1)
def device_model():
    from api.db.db_models import DataBaseModel
    from peewee import CharField, TextField

    class ClientOCRDevice(DataBaseModel):
        id = CharField(max_length=32, primary_key=True)
        owner_id = CharField(max_length=32)
        engine = CharField(max_length=32)
        config = TextField()

        class Meta:
            table_name = "lig_client_ocr_device"
            indexes = ((("owner_id", "engine"), True),)

    return ClientOCRDevice


def initialize_registry():
    model = device_model()
    model.create_table(safe=True)


def load_device(owner_id, engine):
    model = device_model()
    row = model.get_or_none(owner_id=owner_id, engine=engine)
    if row is None:
        raise ValueError("문서 업로더의 개인 OCR 장치가 등록되지 않았습니다. 다른 사용자의 장치로 우회하지 않습니다.")
    config = json.loads(_cipher().decrypt(row.config.encode()))
    config["url"] = validate_endpoint(config["url"])
    return config


@contextmanager
def device_session(config):
    # Per-device trust is shared through the DB, including every API/worker pod.
    # Never mutate machine-wide trust, disable verification, use proxies or redirect.
    with tempfile.TemporaryDirectory(prefix="lig-ocr-ca-") as directory:
        ca = os.path.join(directory, "device.crt")
        with open(ca, "w", encoding="ascii") as output:
            output.write(config["certificate"])
        with requests.Session() as session:
            session.trust_env = False
            session.verify = ca
            session.headers["Authorization"] = "Bearer " + config["token"]
            yield session


def check_device(config, engine):
    with device_session(config) as session:
        response = session.get(config["url"] + "/health", timeout=(5, 10), allow_redirects=False)
        if response.status_code != 200:
            if response.status_code < 500:
                raise ValueError("개인 OCR 토큰 또는 주소가 변경되었습니다. 장치를 재등록하십시오.")
            raise DeviceUnavailable("개인 OCR 장치가 준비되지 않았습니다.")
        try:
            body = response.json()
        except requests.exceptions.JSONDecodeError:
            raise ValueError("개인 OCR health 응답 형식이 올바르지 않습니다.") from None
        if not isinstance(body, dict):
            raise ValueError("개인 OCR health 응답은 JSON 객체여야 합니다.")  # noqa: TRY004 -- remote protocol validation
        if body.get("engine") != engine or body.get("protocol") != 1:
            raise ValueError("장치의 OCR 종류 또는 프로토콜이 일치하지 않습니다.")
        if not body.get("ready"):
            raise DeviceUnavailable("개인 OCR 모델 시작을 기다립니다.")
        return body


def _decode(value):
    if isinstance(value, dict):
        if set(value) == {"png"}:
            image = Image.open(BytesIO(base64.b64decode(value["png"], validate=True)))
            image.load()
            return image.convert("RGB")
        return {k: _decode(v) for k, v in value.items()}
    if isinstance(value, list):
        return [_decode(v) for v in value]
    return value


def parse_on_device(filename, binary=None, from_page=0, to_page=1000000, callback=None, **kwargs):
    from deepdoc.parser.pdf_parser import RAGFlowPdfParser

    from lig_runtime.pdf_range import slice_pdf

    engine = ENGINES.get(kwargs.get("layout_recognizer"))
    owner_id = _OWNER.get()
    if not owner_id or not engine:
        raise ValueError("개인 OCR에는 검증된 문서 소유자와 OCR 종류가 필요합니다.")
    device = load_device(owner_id, engine)
    source = binary if binary is not None else Path(filename).read_bytes()
    source = slice_pdf(source, from_page, to_page)
    report = callback or (lambda *args, **kw: None)
    # A retry after a lost connection probes the same job, not a second OCR run.
    request_id = hashlib.sha256(owner_id.encode() + engine.encode() + (_JOB.get() or uuid.uuid4().hex).encode() + source).hexdigest()[:32]
    job_url = device["url"] + "/jobs/" + request_id
    with device_session(device) as session:
        # A switched-off client must never cause fallback to another person's PC.
        if load_device(owner_id, engine) != device:
            raise ValueError("개인 OCR 등록이 변경되었습니다. 문서 처리를 재실행하십시오.")
        try:
            check_device(device, engine)
        except requests.exceptions.SSLError:
            raise ValueError("개인 OCR 인증서 검증 실패: 재등록 또는 인증서 갱신이 필요합니다.") from None
        except (requests.RequestException, DeviceUnavailable):
            report(0.1, "[개인 OCR] 본인 PC의 OCR 실행을 대기열에서 기다립니다.")
            raise ClientOcrPending("본인 PC의 OCR 실행을 기다리는 중입니다. 실행 슬롯을 반환하고 자동으로 재시도합니다.") from None
        attempted = False
        deferred = False
        last_progress = 0.1
        try:
            report(last_progress, "[개인 OCR] 본인 PC에 작업을 접수합니다.")
            if load_device(owner_id, engine) != device:
                raise ValueError("개인 OCR 등록이 변경되어 전송을 중단합니다.")
            attempted = True
            try:
                response = session.put(job_url, data=source, headers={"Content-Type": "application/pdf"}, timeout=(5, 60), allow_redirects=False)
                if response.status_code not in {200, 202}:
                    raise RuntimeError("개인 OCR 작업 접수 실패")
            except requests.exceptions.SSLError:
                raise
            except requests.RequestException:
                # A lost acknowledgement does not mean the client rejected the
                # PDF. Probe the same ID; never submit a second OCR operation.
                try:
                    response = session.get(job_url, timeout=(5, 30), allow_redirects=False)
                except requests.exceptions.SSLError:
                    raise
                except requests.RequestException:
                    raise ClientOcrPending("개인 OCR 접수 확인을 대기열에서 재시도합니다.") from None
                if response.status_code != 200:
                    raise RuntimeError("개인 OCR 접수 응답을 확인하지 못했습니다. 문서 처리를 재실행하십시오.") from None
            while True:
                if load_device(owner_id, engine) != device:
                    raise ValueError("개인 OCR 등록이 해제되거나 변경되어 처리를 중단합니다.")
                try:
                    response = session.get(job_url, timeout=(5, 30), allow_redirects=False)
                except requests.exceptions.SSLError:
                    raise
                except requests.RequestException:
                    raise ClientOcrPending("개인 OCR 연결 복구를 대기열에서 기다립니다. 다른 장치로 전송하지 않습니다.") from None
                if response.status_code == 404:
                    raise RuntimeError("개인 OCR이 재시작되어 작업이 사라졌습니다. 문서 처리를 재실행하십시오.")
                if response.status_code != 200:
                    raise RuntimeError("개인 OCR 작업 조회 실패")
                body = response.json()
                if load_device(owner_id, engine) != device:
                    raise ValueError("개인 OCR 등록이 변경되어 결과를 사용하지 않습니다.")
                if body["state"] == "failed":
                    raise RuntimeError("개인 OCR 분석 실패: 클라이언트 Docker 로그를 확인하십시오.")
                if body["state"] == "done":
                    result = _decode(body["result"])
                    break
                value = float(body.get("progress", 0))
                if math.isfinite(value):
                    last_progress = max(last_progress, 0.1 + 0.65 * max(0, min(0.99, value)))
                report(last_progress, "[개인 OCR] " + str(body.get("message") or "본인 PC에서 문서 분석 중입니다."))
                time.sleep(2)
        except ClientOcrPending:
            deferred = True
            raise
        finally:
            if attempted and not deferred:
                try:
                    session.delete(job_url, timeout=(3, 5), allow_redirects=False)
                except requests.RequestException:
                    pass
    # Do not construct RAGFlowPdfParser: its initializer loads OCR/layout/TSR models.
    if engine == "paddleocr-vl":
        from deepdoc.parser.paddleocr_parser import PaddleOCRParser

        parser = PaddleOCRParser.__new__(PaddleOCRParser)
        parser.logger = logging.getLogger("lig.client_ocr.paddleocr")
    else:
        parser = RAGFlowPdfParser.__new__(RAGFlowPdfParser)
    parser.page_images = result["page_images"]
    parser.page_from = from_page
    parser.outlines = result.get("outlines", [])
    sections = result["sections"]
    tables = result["tables"]
    # The client sees only a sliced PDF. Restore absolute table page positions.
    for table in tables:
        for position in table[1]:
            position[0] += from_page
    report(0.75, "[개인 OCR] 분석 완료. 서버에서 청킹·임베딩을 계속합니다.")
    return sections, tables, parser


def register_routes(app):
    import asyncio

    from api.apps import current_user, login_required
    from peewee import IntegrityError
    from quart import Blueprint, jsonify, request

    routes = Blueprint("lig_client_ocr", __name__)

    @routes.after_request
    async def no_cache(response):
        response.headers["Cache-Control"] = "private, no-store"
        return response

    @routes.get("/policy")
    async def policy():
        # Public deployment capability only; no account/device/token information.
        return jsonify(code=0, data=ocr_policy())

    @routes.get("/devices")
    @login_required
    async def devices():
        model = device_model()
        rows = model.select().where(model.owner_id == current_user.id)
        return jsonify(code=0, data=[{"id": r.id, "engine": r.engine} for r in rows])

    @routes.post("/devices")
    @login_required
    async def register():
        body = await request.get_json()
        if not isinstance(body, dict):
            return jsonify(code=400, message="장치 설정 JSON 객체가 필요합니다."), 400
        try:
            engine = body.get("engine")
            if engine not in ENGINES.values() or not isinstance(body.get("token"), str) or not 32 <= len(body["token"]) <= 4096:
                raise ValueError("지원 OCR 종류와 32자 이상의 장치 토큰이 필요합니다.")
            certificate = body.get("certificate")
            fingerprint = validate_certificate(certificate)
            config = {"url": validate_endpoint(body.get("url", "")), "certificate": certificate, "token": body["token"]}
            await asyncio.to_thread(check_device, config, engine)
            model = device_model()
            encrypted = _cipher().encrypt(json.dumps(config).encode()).decode()
            identity = fingerprint[:32]
            with model._meta.database.atomic():
                bound = model.get_or_none(id=identity)
                if bound and bound.owner_id != current_user.id:
                    return jsonify(code=403, message="이미 다른 계정에 등록된 개인 OCR 장치입니다."), 403
                # One certificate is one person's PC. Engine switching replaces
                # that PC's old registration, rather than leaving a dead profile.
                model.delete().where((model.owner_id == current_user.id) & ((model.engine == engine) | (model.id == identity))).execute()
                model.create(id=identity, owner_id=current_user.id, engine=engine, config=encrypted)
            return jsonify(code=0, data={"engine": engine, "certificate_sha256": fingerprint})
        except IntegrityError:
            return jsonify(code=409, message="장치 등록이 동시에 변경되었습니다. 기존 등록을 확인한 뒤 다시 시도하십시오."), 409
        except (ValueError, DeviceUnavailable, requests.RequestException):
            return jsonify(code=400, message="장치 등록 실패: 주소·공개 인증서·토큰·방화벽·모델 준비 상태를 확인하십시오."), 400

    @routes.delete("/devices/<engine>")
    @login_required
    async def remove(engine):
        model = device_model()
        model.delete().where((model.owner_id == current_user.id) & (model.engine == engine)).execute()
        return jsonify(code=0, data=True)

    @routes.post("/devices/<engine>/check")
    @login_required
    async def check(engine):
        if engine not in ENGINES.values():
            return jsonify(code=400, message="지원하지 않는 OCR입니다."), 400
        try:
            config = load_device(current_user.id, engine)
            result = await asyncio.to_thread(check_device, config, engine)
            return jsonify(code=0, data=result)
        except (ValueError, DeviceUnavailable, requests.RequestException):
            return jsonify(code=503, message="본인 OCR 장치에 연결할 수 없습니다. Docker·IP·인증서·방화벽을 확인하십시오."), 503

    app.register_blueprint(routes, url_prefix="/v1/client_ocr")
