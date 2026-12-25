"""Private-network image test fixture. No real model or external service is used."""

import base64
import json
import os
import ssl
import struct
import subprocess
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

STATE = Path("/state")
RECOVERY = os.environ.get("TEST_RECOVERY") == "1"
registrations = 0
temporary_failure_sent = False
JOB = "a" * 64
KEY = "personal-ocr-image-fixture-key"
lock = threading.Lock()
job_sent = False
page_calls = 0
lease = ""
instance = ""


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def reply(self, data=None, status=200, raw=False):
        content = data if raw else json.dumps({"code": 0, "data": data}).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/pdf" if raw else "application/json")
        self.send_header("Content-Length", str(len(content)))
        self.end_headers()
        self.wfile.write(content)

    def do_GET(self):
        if self.path == "/health":
            return self.reply({"healthy": True})
        if self.headers.get("Authorization") != "Bearer " + KEY:
            return self.reply(status=401)
        if self.path == f"/v1/client_ocr/jobs/{JOB}/input":
            return self.reply(Path("/input.pdf").read_bytes(), raw=True)
        return self.reply(status=404)

    def do_POST(self):
        global job_sent, page_calls, lease, instance, registrations, temporary_failure_sent
        try:
            payload = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            if self.path == "/layout-parsing":
                if self.headers.get("Authorization"):
                    raise ValueError("RAGFlow credentials leaked into local OCR request")
                if RECOVERY and not temporary_failure_sent:
                    temporary_failure_sent = True
                    return self.reply(status=503)
                image = base64.b64decode(payload["file"], validate=True)
                if payload["fileType"] != 1 or not image.startswith(b"\x89PNG\r\n\x1a\n"):
                    raise ValueError("local OCR did not receive a rendered PNG page")
                width, height = struct.unpack(">II", image[16:24])
                with lock:
                    page_calls += 1
                    page = page_calls
                result = {"result": {"layoutParsingResults": [{"markdown": {"text": f"한국어 이미지 검사 {page}"}}]}}
                content = json.dumps(result).encode()
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(content)))
                self.end_headers()
                self.wfile.write(content)
                (STATE / f"page-{page}.json").write_text(json.dumps({"width": width, "height": height}))
                return
            if self.headers.get("Authorization") != "Bearer " + KEY:
                return self.reply(status=401)
            if self.path == "/v1/client_ocr/devices":
                registrations += 1
                if RECOVERY and registrations == 1:
                    return self.reply(status=404)
                if payload["engine"] != "paddleocr-vl" or payload["instance_id"] != self.headers.get("X-OCR-Instance"):
                    raise ValueError("registration contract mismatch")
                instance = payload["instance_id"]
                return self.reply({"engine": "paddleocr-vl", "protocol": 2, "transport": "pull"})
            if self.path.endswith("/claim"):
                with lock:
                    if job_sent:
                        return self.reply()
                    job_sent = True
                    lease = payload["claim_id"]
                base = f"/v1/client_ocr/jobs/{JOB}"
                return self.reply({"id": JOB, "engine": "paddleocr-vl", "lease": lease, "lease_seconds": 90,
                                   "page_count": 3, **{name + "_path": base + "/" + name for name in ("input", "result", "renew", "failure")}})
            if self.path.endswith("/failure"):
                if RECOVERY and temporary_failure_sent and payload.get("code") == "ENGINE_NOT_READY":
                    with lock:
                        job_sent = False
                    (STATE / "recovery.json").write_text(json.dumps({"registrations": registrations, "failureCode": payload["code"]}))
                    return self.reply()
                raise ValueError("client reported parse failure")
            if self.path.endswith(("/heartbeat", "/disconnect", "/renew")):
                return self.reply()
            return self.reply(status=404)
        except Exception as error:
            (STATE / "failure.txt").write_text(str(error))
            return self.reply(status=500)

    def do_PUT(self):
        try:
            if self.path != f"/v1/client_ocr/jobs/{JOB}/result" or self.headers.get("Authorization") != "Bearer " + KEY:
                return self.reply(status=401)
            if self.headers.get("X-OCR-Lease") != lease or self.headers.get("X-OCR-Instance") != instance:
                raise ValueError("result lease or instance mismatch")
            result = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            pending = STATE / "result.partial"
            pending.write_text(json.dumps(result, ensure_ascii=False), encoding="utf-8")
            pending.replace(STATE / "result.json")
            return self.reply()
        except Exception as error:
            (STATE / "failure.txt").write_text(str(error))
            return self.reply(status=500)


subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
                "-subj", "/CN=localhost", "-addext", "subjectAltName=DNS:localhost,IP:127.0.0.1",
                "-addext", "basicConstraints=critical,CA:TRUE", "-addext", "keyUsage=critical,digitalSignature,keyCertSign",
                "-keyout", str(STATE / "server-key.pem"), "-out", str(STATE / "server-ca.crt")],
               check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
context.load_cert_chain(STATE / "server-ca.crt", STATE / "server-key.pem")
server = ThreadingHTTPServer(("127.0.0.1", 8843), Handler)
server.socket = context.wrap_socket(server.socket, server_side=True)
local = ThreadingHTTPServer(("127.0.0.1", 8800), Handler)
threading.Thread(target=local.serve_forever, daemon=True).start()
plain = ThreadingHTTPServer(("127.0.0.1", 8844), Handler)
threading.Thread(target=plain.serve_forever, daemon=True).start()
(STATE / "fixture-ready").touch()
server.serve_forever()
