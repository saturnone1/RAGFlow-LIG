import tempfile
import unittest
from datetime import datetime, timedelta, timezone
from pathlib import Path

from lig_runtime.tls_config import enable_tls, validate_identity


class TlsConfigTests(unittest.TestCase):
    def setUp(self):
        from cryptography import x509
        from cryptography.hazmat.primitives import hashes, serialization
        from cryptography.hazmat.primitives.asymmetric import rsa
        from cryptography.x509.oid import NameOID

        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.cert = Path(self.directory.name) / "tls.crt"
        self.key = Path(self.directory.name) / "tls.key"
        key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
        name = x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, "test-only")])
        now = datetime.now(timezone.utc)
        cert = (x509.CertificateBuilder().subject_name(name).issuer_name(name).public_key(key.public_key())
                .serial_number(x509.random_serial_number()).not_valid_before(now - timedelta(minutes=1))
                .not_valid_after(now + timedelta(days=1)).add_extension(x509.SubjectAlternativeName([x509.DNSName("ragflow.mits3.internal")]), critical=False)
                .sign(key, hashes.SHA256()))
        self.cert.write_bytes(cert.public_bytes(serialization.Encoding.PEM))
        self.key.write_bytes(key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8, serialization.NoEncryption()))

    def test_valid_identity(self):
        result = enable_tls("server {\n listen 80;\n server_name _;\n    location / { }\n}", "ragflow.mits3.internal", self.cert, self.key)
        self.assertIn("listen 443 ssl", result)
        self.assertIn("ragflow.mits3.internal", result)

    def test_wrong_hostname_rejected(self):
        with self.assertRaisesRegex(ValueError, "SAN"):
            validate_identity("wrong.internal", self.cert, self.key)

    def test_configuration_injection_rejected(self):
        with self.assertRaisesRegex(ValueError, "hostname"):
            enable_tls("listen 80;", "ragflow;return 200;", self.cert, self.key)
