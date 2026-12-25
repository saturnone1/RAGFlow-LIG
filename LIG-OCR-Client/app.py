"""Single-owner HTTPS OCR gateway; no RAGFlow database or cloud model access."""

import asyncio
import base64
import hmac
import json
import logging
import math
import os
import re
import threading
import time
from concurrent.futures import ThreadPoolExecutor
from io import BytesIO
from pathlib import Path

from PIL import Image
from quart import Quart, jsonify, request

ENGINE = os.environ.get("OCR_ENGINE", "deepdoc")
if ENGINE not in {"deepdoc", "paddleocr-vl"}:
    raise ValueError("Unknown OCR_ENGINE")
TOKEN = Path(os.environ.get("OCR_TOKEN_FILE", "/state/device.token")).read_text().strip()
if len(TOKEN) < 32:
    raise ValueError("A private device token is required")

app = Quart(__name__)
app.config.update(MAX_CONTENT_LENGTH=None, BODY_TIMEOUT=None, RESPONSE_TIMEOUT=None)
jobs = {}
lock = threading.Lock()
executor = ThreadPoolExecutor(max_workers=int(os.environ.get("OCR_WORKERS", "1")))


def encode(value):
    if isinstance(value, Image.Image):
        out = BytesIO()
        value.save(out, format="PNG")
        return {"png": base64.b64encode(out.getvalue()).decode()}
    if isinstance(value, dict):
        return {key: encode(item) for key, item in value.items()}
    if isinstance(value, (list, tuple)):
        return [encode(item) for item in value]
    if hasattr(value, "tolist"):
        return encode(value.tolist())
    return value


def parse_pdf(source, callback):
    if ENGINE == "deepdoc":
        from rag.app.naive import Pdf

        parser = Pdf()
        sections, tables = parser(source, callback=callback)
    else:
        from deepdoc.parser.paddleocr_parser import PaddleOCRParser

        parser = PaddleOCRParser(
            base_url="http://paddleocr-vl-api:8080/layout-parsing", access_token="",
            algorithm="PaddleOCR-VL-1.6", api_mode="direct-image", request_timeout=0,
        )
        sections, tables = parser.parse_pdf("document.pdf", binary=source, callback=callback)
    return encode({"sections": sections, "tables": tables,
                   "page_images": parser.page_images, "outlines": getattr(parser, "outlines", [])})


def run_job(identity, source, canceled):
    def progress(*args, **kwargs):
        if canceled.is_set():
            raise RuntimeError("OCR job canceled")
        value = args[0] if args and isinstance(args[0], (int, float)) else None
        message = kwargs.get("msg") or (args[1] if len(args) > 1 else None)
        with lock:
            record = jobs.get(identity)
            if record and record.get("cancel") is canceled:
                if value is not None and math.isfinite(value):
                    record["progress"] = max(record.get("progress", 0), min(0.99, max(0, value)))
                if message:
                    record["message"] = str(message)

    try:
        result = parse_pdf(source, progress)
        with lock:
            if identity in jobs and jobs[identity].get("cancel") is canceled and not canceled.is_set():
                jobs[identity].update(state="done", result=result, updated=time.monotonic())
    except Exception:
        logging.getLogger(__name__).exception("Private OCR job failed: %s", identity)
        with lock:
            if identity in jobs and jobs[identity].get("cancel") is canceled:
                jobs[identity].update(state="failed", updated=time.monotonic())


def expire_finished():
    # Expire only finished jobs. A long-running large PDF must not lose its lease.
    with lock:
        for identity, job in list(jobs.items()):
            if job["state"] in {"done", "failed"} and time.monotonic() - job["updated"] > 3600:
                jobs.pop(identity)


@app.while_serving
async def expire_loop():
    async def sweep():
        while True:
            await asyncio.sleep(60)
            expire_finished()
    task = asyncio.create_task(sweep())
    yield
    task.cancel()
    await asyncio.gather(task, return_exceptions=True)


@app.before_request
async def authorize():
    if not hmac.compare_digest(request.headers.get("Authorization", ""), "Bearer " + TOKEN):
        return jsonify(error="unauthorized"), 401
    expire_finished()


@app.get("/health")
async def health():
    ready = True
    if ENGINE == "paddleocr-vl":
        import requests

        try:
            responses = await asyncio.gather(*(
                asyncio.to_thread(requests.get, url, timeout=3)
                for url in ("http://paddleocr-vl-api:8080/health", "http://paddleocr-vlm-server:8080/health")
            ))
            ready = all(response.status_code == 200 for response in responses)
        except requests.RequestException:
            ready = False
    return jsonify(engine=ENGINE, ready=ready, protocol=1)


@app.route("/jobs/<identity>", methods=["PUT", "GET", "DELETE"])
async def job(identity):
    if not re.fullmatch(r"[a-f0-9]{32}", identity):
        return jsonify(error="invalid job ID"), 400
    if request.method == "DELETE":
        with lock:
            record = jobs.pop(identity, None)
            if record:
                record["cancel"].set()
                record["future"].cancel()
        return jsonify(deleted=True)
    if request.method == "PUT":
        source = await request.get_data()
        if not source.startswith(b"%PDF-"):
            return jsonify(error="expected PDF"), 400
        with lock:
            if identity not in jobs:
                canceled = threading.Event()
                jobs[identity] = {"state": "running", "cancel": canceled, "updated": time.monotonic()}
                jobs[identity]["future"] = executor.submit(run_job, identity, source, canceled)
        return jsonify(accepted=True), 202
    with lock:
        record = jobs.get(identity)
        if not record:
            return jsonify(error="not found"), 404
        result = {key: record[key] for key in ("state", "result", "progress", "message") if key in record}
    # Standard JSON only, never pickle/untrusted Python deserialization.
    payload = await asyncio.to_thread(json.dumps, result, ensure_ascii=False)
    return app.response_class(payload, mimetype="application/json")


if __name__ == "__main__":
    from hypercorn.asyncio import serve
    from hypercorn.config import Config

    config = Config()
    config.bind = ["0.0.0.0:42320"]
    config.certfile = "/state/tls.crt"
    config.keyfile = "/state/tls.key"
    config.read_timeout = None
    asyncio.run(serve(app, config))
