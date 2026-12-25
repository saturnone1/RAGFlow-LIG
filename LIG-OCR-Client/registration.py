"""Register this PC's OCR device; never change host services or trust stores."""

import argparse
import getpass
import ipaddress
from pathlib import Path
from urllib.parse import urlsplit

import requests
from certificates import validate


def register(server_url, client_ip, engine, directory, ca_file, api_key):
    server = urlsplit(server_url)
    if (server.scheme != "https" or not server.hostname or server.username
            or server.password or server.query or server.fragment
            or server.path not in {"", "/"}):
        raise ValueError("Use the RAGFlow HTTPS base URL without a path or credentials")
    address = ipaddress.ip_address(client_ip)
    if (address.version != 4 or not address.is_private or address.is_loopback
            or address.is_link_local or address.is_unspecified or address.is_multicast):
        raise ValueError("Use this PC's private LAN IPv4 address")
    if engine not in {"deepdoc", "paddleocr-vl"}:
        raise ValueError("Unknown OCR engine")
    if not api_key or any(c.isspace() for c in api_key) or not api_key.isascii():
        raise ValueError("Invalid personal RAGFlow API key")
    directory = Path(directory)
    ca_file = Path(ca_file)
    if not ca_file.is_file():
        raise ValueError("Copy the verified server CA/public certificate to the supplied CA file")
    fingerprint = validate(directory, client_ip)
    payload = {
        "engine": engine,
        "url": f"https://{client_ip}:42320",
        "certificate": (directory / "tls.crt").read_text(encoding="ascii"),
        "token": (directory / "device.token").read_text(encoding="ascii").strip(),
    }
    with requests.Session() as session:
        session.trust_env = False
        session.headers["Authorization"] = "Bearer " + api_key
        response = session.post(
            server_url.rstrip("/") + "/v1/client_ocr/devices", json=payload,
            verify=str(ca_file), allow_redirects=False, timeout=(10, 120),
        )
        if response.status_code != 200:
            raise ValueError(f"Device registration failed (HTTP {response.status_code}); check TLS, API key and OCR readiness")
        result = response.json()
        if not isinstance(result, dict) or result.get("code") != 0:
            raise ValueError("Server rejected device registration; check device readiness and account ownership")
        data = result.get("data")
        registered = data.get("certificate_sha256") if isinstance(data, dict) else None
        if registered != fingerprint:
            raise ValueError("Registered certificate fingerprint does not match this PC")
    return fingerprint


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--server-url", required=True)
    parser.add_argument("--client-ip", required=True)
    parser.add_argument("--engine", required=True, choices=("deepdoc", "paddleocr-vl"))
    parser.add_argument("--directory", default="/state")
    parser.add_argument("--ca-file", default="/state/server-ca.crt")
    args = parser.parse_args()
    api_key = getpass.getpass("Personal RAGFlow API key: ").strip()
    try:
        fingerprint = register(args.server_url, args.client_ip, args.engine,
                               args.directory, args.ca_file, api_key)
    except (ValueError, OSError, requests.RequestException):
        parser.exit(1, "Registration failed. Check IP/SAN, verified CA, personal API key and OCR readiness. Credentials are not logged.\n")
    finally:
        api_key = None
    print("Device registered. Certificate SHA-256: " + fingerprint)


if __name__ == "__main__":
    main()
