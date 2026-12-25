"""Offline certificate creation; private keys never leave the owning machine."""

import argparse
import ipaddress
import os
import secrets
from datetime import UTC, datetime, timedelta
from pathlib import Path

from cryptography import x509
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import rsa
from cryptography.x509.oid import ExtendedKeyUsageOID, NameOID


def validate(directory, host):
    directory = Path(directory)
    cert = x509.load_pem_x509_certificate((directory / "tls.crt").read_bytes())
    key = serialization.load_pem_private_key((directory / "tls.key").read_bytes(), password=None)
    fmt = (serialization.Encoding.DER, serialization.PublicFormat.SubjectPublicKeyInfo)
    if cert.public_key().public_bytes(*fmt) != key.public_key().public_bytes(*fmt):
        raise ValueError("Certificate and private key do not match")
    now = datetime.now(UTC)
    if not cert.not_valid_before_utc <= now <= cert.not_valid_after_utc:
        raise ValueError("Certificate is expired or not yet valid")
    names = cert.extensions.get_extension_for_class(x509.SubjectAlternativeName).value
    try:
        matched = ipaddress.ip_address(host) in names.get_values_for_type(x509.IPAddress)
    except ValueError:
        matched = host.lower() in [n.lower() for n in names.get_values_for_type(x509.DNSName)]
    if not matched:
        raise ValueError("Certificate SAN does not match this PC address; renew and register the device")
    token = (directory / "device.token").read_text().strip()
    if not 32 <= len(token) <= 4096 or not token.isascii() or any(c.isspace() for c in token):
        raise ValueError("Device token is missing or invalid")
    return cert.fingerprint(hashes.SHA256()).hex()


def create(directory, host):
    directory = Path(directory)
    directory.mkdir(parents=True, exist_ok=True)
    outputs = [directory / n for n in ("tls.crt", "tls.key", "device.token")]
    if any(path.exists() for path in outputs):
        raise ValueError("Existing certificate/token will not be overwritten; use a new directory for renewal.")
    try:
        san = x509.IPAddress(ipaddress.ip_address(host))
    except ValueError:
        if not host or len(host) > 253 or any(c not in "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789.-" for c in host):
            raise ValueError("Expected a hostname or IP address") from None
        san = x509.DNSName(host)
    key = rsa.generate_private_key(public_exponent=65537, key_size=3072)
    name = x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, host)])
    now = datetime.now(UTC)
    cert = (x509.CertificateBuilder().subject_name(name).issuer_name(name)
            .public_key(key.public_key()).serial_number(x509.random_serial_number())
            .not_valid_before(now - timedelta(minutes=5)).not_valid_after(now + timedelta(days=365))
            .add_extension(x509.SubjectAlternativeName([san]), critical=False)
            .add_extension(x509.BasicConstraints(ca=True, path_length=0), critical=True)
            .add_extension(x509.KeyUsage(digital_signature=True, content_commitment=False,
                key_encipherment=True, data_encipherment=False, key_agreement=False,
                key_cert_sign=True, crl_sign=True, encipher_only=False, decipher_only=False), critical=True)
            .add_extension(x509.ExtendedKeyUsage([ExtendedKeyUsageOID.SERVER_AUTH]), critical=False)
            .sign(key, hashes.SHA256()))
    # Exclusive creation, owner-only permissions on POSIX. Windows ACLs are set by the installer.
    for path, data in zip(outputs, (cert.public_bytes(serialization.Encoding.PEM),
            key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8, serialization.NoEncryption()),
            secrets.token_urlsafe(48).encode())):
        descriptor = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(descriptor, "wb") as stream:
            stream.write(data)
        path.chmod(0o600)
    return cert.fingerprint(hashes.SHA256()).hex()


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--directory", default="/state")
    parser.add_argument("--host", required=True)
    parser.add_argument("--validate", action="store_true")
    args = parser.parse_args()
    print(validate(args.directory, args.host) if args.validate else create(args.directory, args.host))
