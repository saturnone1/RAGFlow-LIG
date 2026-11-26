"""HTTPS protocol fixture with controllable readiness, no OCR/parser model."""
import importlib.util
import json
import os
import socket
import ssl
from pathlib import Path
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

spec = importlib.util.spec_from_file_location("certificates", "/review/LIG-OCR-Client/certificates.py")
certificates = importlib.util.module_from_spec(spec)
spec.loader.exec_module(certificates)
ip = socket.gethostbyname(socket.gethostname())
if Path("/tmp/ocr-state/tls.crt").is_file():
    certificates.validate("/tmp/ocr-state", ip)
else:
    certificates.create("/tmp/ocr-state", ip)
state = {"ready": True, "submissions": 0}


class Endpoint(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def reply(self, body):
        encoded = json.dumps(body).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(encoded)))
        self.end_headers()
        self.wfile.write(encoded)

    def do_GET(self):
        if self.path == "/health":
            self.reply({"engine": os.environ.get("OCR_ENGINE", "deepdoc"), "protocol": 1, **state})
        elif state.pop("forget_once", False):
            self.send_response(404)
            self.send_header("Content-Length", "0")
            self.end_headers()
        elif state.pop("truncate_once", False):
            payload = b'{"state":"done","result":'
            self.send_response(200)
            self.send_header("Content-Length", str(len(payload) + 100))
            self.end_headers()
            self.wfile.write(payload)
            self.close_connection = True
        else:
            self.reply({"state": "done", "result": {"sections": [["Lightweight personal OCR fixture for queue recovery", ""]], "tables": [], "page_images": []}})

    def do_POST(self):
        control = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        state["ready"] = control["ready"]
        if "forget_once" in control:
            state["forget_once"] = bool(control["forget_once"])
        if "truncate_once" in control:
            state["truncate_once"] = bool(control["truncate_once"])
        self.reply(state)

    def do_PUT(self):
        self.rfile.read(int(self.headers["Content-Length"]))
        state["submissions"] += 1
        self.reply({"accepted": True})

    def do_DELETE(self):
        self.reply({"deleted": True})


server = ThreadingHTTPServer(("0.0.0.0", 42320), Endpoint)
context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
context.load_cert_chain("/tmp/ocr-state/tls.crt", "/tmp/ocr-state/tls.key")
server.socket = context.wrap_socket(server.socket, server_side=True)
server.serve_forever()
