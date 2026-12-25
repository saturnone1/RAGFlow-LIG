"""Disposable nginx HTTPS test; does not modify Windows hosts or trust stores."""
import json
import socket
import ssl
import subprocess
import sys
import tempfile
import time
from datetime import datetime, timedelta, timezone
from pathlib import Path

from cryptography import x509
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import rsa
from cryptography.x509.oid import NameOID

from lig_runtime.tls_config import enable_tls
from lig_runtime.web_cache import configure_assets

image = sys.argv[1] if len(sys.argv) > 1 else "lig/ragflow-ui:v0.27.2-2"
name = "lig-company-https-test"
host = "ragflow.mits3.internal"
port = 42443

with tempfile.TemporaryDirectory(prefix="lig-https-test-") as directory:
    root = Path(directory)
    key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
    identity = x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, host)])
    now = datetime.now(timezone.utc)
    cert = (x509.CertificateBuilder().subject_name(identity).issuer_name(identity).public_key(key.public_key())
            .serial_number(x509.random_serial_number()).not_valid_before(now - timedelta(minutes=1))
            .not_valid_after(now + timedelta(days=1)).add_extension(x509.SubjectAlternativeName([x509.DNSName(host)]), critical=False)
            .sign(key, hashes.SHA256()))
    certificate, private_key = root / "tls.crt", root / "tls.key"
    certificate.write_bytes(cert.public_bytes(serialization.Encoding.PEM))
    private_key.write_bytes(key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8, serialization.NoEncryption()))
    server = 'server {\n listen 80;\n server_name _;\n root /ragflow/web/dist;\n    location / { try_files $uri $uri/ /index.html; }\n}'
    server = configure_assets(enable_tls(server, host, certificate, private_key))
    server = server.replace(str(certificate), "/test/tls.crt").replace(str(private_key), "/test/tls.key")
    (root / "nginx.conf").write_text('user root;\nevents {}\nhttp { include /etc/nginx/mime.types;\n' + server + '\n}', encoding="utf-8")
    subprocess.run(["docker", "run", "-d", "--name", name, "-p", f"127.0.0.1:{port}:443", "--mount", f"type=bind,source={root},target=/test,readonly",
                    "--entrypoint", "/usr/sbin/nginx", image, "-c", "/test/nginx.conf", "-g", "daemon off;"], check=True, stdout=subprocess.DEVNULL)
    try:
        context = ssl.create_default_context(cafile=str(certificate))
        for attempt in range(30):
            try:
                with socket.create_connection(("127.0.0.1", port), timeout=3) as tcp:
                    with context.wrap_socket(tcp, server_hostname=host) as tls:
                        tls.sendall(f"GET /index.html HTTP/1.1\r\nHost: {host}\r\nConnection: close\r\n\r\n".encode())
                        response = b""
                        while data := tls.recv(65536):
                            response += data
                assert b"200 OK" in response.split(b"\r\n", 1)[0]
                assert b"no-store" in response and b"LIG AI Knowledge Hub" in response
                print(json.dumps({"https": "PASS", "hostname": host, "trusted_test_certificate": True, "html_no_store": True}))
                break
            except OSError:
                if attempt == 29:
                    raise
                time.sleep(1)
    finally:
        subprocess.run(["docker", "rm", "-f", name], check=True, stdout=subprocess.DEVNULL)
