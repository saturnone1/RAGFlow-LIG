"""Isolated browser-review proxy: configurable delay/failures, never log bodies or credentials."""

import http.client
import json
import os
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import urlsplit

LOCK = threading.Lock()
RULES = []
EVENTS = []
UPSTREAM = urlsplit(os.environ.get("REVIEW_UPSTREAM", "http://api:9380"))
HOP = {"connection", "transfer-encoding", "keep-alive", "proxy-authenticate",
       "proxy-authorization", "te", "trailer", "upgrade", "content-length"}


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *_):
        pass

    def body(self):
        if self.headers.get("Transfer-Encoding", "").lower() == "chunked":
            parts = []
            while True:
                size = int(self.rfile.readline().split(b";", 1)[0], 16)
                if not size:
                    while self.rfile.readline().strip():
                        pass
                    return b"".join(parts)
                parts.append(self.rfile.read(size))
                self.rfile.read(2)
        return self.rfile.read(int(self.headers.get("Content-Length", 0)))

    def reply(self, status, data):
        encoded = json.dumps(data).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(encoded)))
        self.end_headers()
        self.wfile.write(encoded)

    def handle_request(self):
        global RULES
        started = time.monotonic()
        path = urlsplit(self.path).path
        body = self.body()
        if path == "/__review__/config":
            with LOCK:
                if self.command == "PUT":
                    config = json.loads(body)
                    RULES = config.get("rules", [])
                    EVENTS.clear()
                result = {"rules": RULES, "events": EVENTS[-250:]}
                self.reply(200, result)
            return
        delay, failure = 0, 0
        with LOCK:
            for rule in RULES:
                if path.startswith(rule.get("prefix", "/")) and self.command == rule.get("method", self.command):
                    delay = max(delay, min(float(rule.get("delay", 0)), 40))
                    if rule.get("fail_next", 0) > 0:
                        rule["fail_next"] -= 1
                        failure = int(rule.get("status", 503))
        time.sleep(delay)
        status = failure or 502
        sent = False
        try:
            if failure:
                self.reply(failure, {"code": failure, "message": "Browser review injected failure"})
                return
            connection = http.client.HTTPConnection(UPSTREAM.hostname, UPSTREAM.port or 80, timeout=3600)
            try:
                headers = {key: value for key, value in self.headers.items() if key.lower() not in HOP}
                connection.request(self.command, self.path, body=body, headers=headers)
                response = connection.getresponse()
                status = response.status
                self.send_response(status)
                for key, value in response.getheaders():
                    if key.lower() not in HOP:
                        self.send_header(key, value)
                self.send_header("Connection", "close")
                self.end_headers()
                sent = True
                self.close_connection = True
                while chunk := response.read(64 * 1024):
                    self.wfile.write(chunk)
                    self.wfile.flush()
            finally:
                connection.close()
        except (OSError, http.client.HTTPException):
            self.close_connection = True
            if not sent:
                try:
                    self.reply(502, {"code": 502, "message": "Browser review upstream unavailable"})
                except OSError:
                    pass
        finally:
            with LOCK:
                EVENTS.append({"method": self.command, "path": path, "status": status,
                               "seconds": round(time.monotonic() - started, 3), "bytes_in": len(body)})
                del EVENTS[:-1000]

    do_GET = do_POST = do_PUT = do_DELETE = do_PATCH = do_OPTIONS = handle_request


if __name__ == "__main__":
    ThreadingHTTPServer(("0.0.0.0", 8080), Handler).serve_forever()
