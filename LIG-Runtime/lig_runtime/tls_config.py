"""Enable the existing nginx listener with an operator-provided TLS identity."""

import re
from datetime import UTC, datetime
from pathlib import Path


def validate_identity(hostname: str, certificate: Path, private_key: Path) -> None:
    from cryptography import x509
    from cryptography.hazmat.primitives import serialization

    cert = x509.load_pem_x509_certificate(certificate.read_bytes())
    key = serialization.load_pem_private_key(private_key.read_bytes(), password=None)
    encoding = (serialization.Encoding.DER, serialization.PublicFormat.SubjectPublicKeyInfo)
    if cert.public_key().public_bytes(*encoding) != key.public_key().public_bytes(*encoding):
        raise ValueError("HTTPS certificate and private key do not match")
    now = datetime.now(UTC)
    if not cert.not_valid_before_utc <= now <= cert.not_valid_after_utc:
        raise ValueError("HTTPS certificate is expired or not yet valid")
    names = cert.extensions.get_extension_for_class(x509.SubjectAlternativeName).value.get_values_for_type(x509.DNSName)
    hostname = hostname.lower()
    valid = any(name.lower() == hostname or (name.startswith("*.") and hostname.count(".") == name.count(".") and hostname.endswith(name[1:].lower())) for name in names)
    if not valid:
        raise ValueError("HTTPS certificate SAN does not cover the configured hostname")


def enable_tls(configuration: str, hostname: str, certificate: Path, private_key: Path) -> str:
    if not re.fullmatch(r"(?=.{1,253}$)[A-Za-z0-9](?:[A-Za-z0-9.-]*[A-Za-z0-9])?", hostname):
        raise ValueError("Invalid HTTPS hostname")
    if not certificate.is_file() or not private_key.is_file():
        raise ValueError("HTTPS requires tls.crt (full chain) and tls.key in the configured TLS directory")
    validate_identity(hostname, certificate, private_key)
    identity = f"listen 80;\n    listen 443 ssl;\n    ssl_certificate {certificate};\n    ssl_certificate_key {private_key};\n    ssl_protocols TLSv1.2 TLSv1.3;"
    if configuration.count("listen 80;") != 1:
        raise ValueError("Unsupported nginx listener configuration")
    return configuration.replace("listen 80;", identity).replace("server_name _;", f"server_name {hostname};")
