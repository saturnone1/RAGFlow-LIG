"""Deterministic HTTP fixture: hashes text, never imports or loads model weights."""
import hashlib
import json
import os
import re
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class Endpoint(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        if self.path.rstrip('/') in ('/models', '/v1/models'):
            encoded = json.dumps({'object': 'list', 'data': [
                {'id': name, 'object': 'model'} for name in ('chat-fixture', 'chat-fixture-delay190', 'hash-fixture')
            ]}).encode()
            self.send_response(200)
            self.send_header('Content-Type', 'application/json')
            self.send_header('Content-Length', str(len(encoded)))
            self.end_headers()
            self.wfile.write(encoded)
        else:
            self.send_error(404)

    def do_POST(self):
        if self.path.startswith("/slow"):
            time.sleep(0.12)
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        model = str(body.get("model", "hash-fixture"))
        delay = re.fullmatch(r'chat-fixture-delay(\d+)', model)
        if not delay:
            inputs = body.get('input', body.get('inputs', []))
            inputs = inputs if isinstance(inputs, list) else [inputs]
            messages = [entry.get('content', '') for entry in body.get('messages', [])]
            delay = next((match for value in inputs + messages
                          if isinstance(value, str)
                          and (match := re.fullmatch(r'public-fixture-delay(\d+)', value))), None)
        if delay:
            time.sleep(min(int(delay.group(1)), 360))
        if "rebuild-slow" in model:
            time.sleep(2)
        if "rebuild-fail" in model:
            self.send_response(503)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(b'{"error":"public fixture intentionally unavailable"}')
            return
        if "messages" in body:
            content_type = "application/json"
            if body.get("stream"):
                content_type = "text/event-stream"
                chunks = [{"id": "fixture", "object": "chat.completion.chunk", "choices": [{"index": 0, "delta": {"role": "assistant", "content": "Fixture response; no language model was executed."}, "finish_reason": None}]}, {"id": "fixture", "object": "chat.completion.chunk", "choices": [{"index": 0, "delta": {}, "finish_reason": "stop"}]}]
                encoded = ("".join("data: " + json.dumps(chunk) + "\n\n" for chunk in chunks) + "data: [DONE]\n\n").encode()
            else:
                encoded = json.dumps({"id": "fixture", "object": "chat.completion", "model": "chat-fixture", "choices": [{"index": 0, "message": {"role": "assistant", "content": "Fixture response; no language model was executed."}, "finish_reason": "stop"}], "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}}).encode()
            self.send_response(200)
            self.send_header("Content-Type", content_type)
            self.send_header("Content-Length", str(len(encoded)))
            self.end_headers()
            self.wfile.write(encoded)
            return
        texts = body.get("inputs", body.get("input", []))
        texts = texts if isinstance(texts, list) else [texts]
        dimensions = 12 if "rebuild-12" in model else 8
        vectors = [[(value + 1) / 256 for value in hashlib.sha256((model + text if "rebuild" in model else text).encode()).digest()[:dimensions]] for text in texts]
        response = vectors
        if "input" in body or os.environ.get("EMBEDDING_RESPONSE_FORMAT") == "openai":
            response = {"object": "list", "model": "hash-fixture", "data": [{"object": "embedding", "index": index, "embedding": vector} for index, vector in enumerate(vectors)], "usage": {"prompt_tokens": len(texts), "total_tokens": len(texts)}}
        encoded = json.dumps(response).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(encoded)))
        self.end_headers()
        self.wfile.write(encoded)


if __name__ == "__main__":
    ThreadingHTTPServer(("0.0.0.0", 8080), Endpoint).serve_forever()
