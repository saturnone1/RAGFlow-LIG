"""Shell-free RAGFlow container supervisor for the LIG deployment."""

from __future__ import annotations

import argparse
import hashlib
import importlib.util
import os
import re
import shutil
import signal
import socket
import subprocess
import sys
import threading
import time
import uuid
from pathlib import Path

ROOT = Path("/ragflow")
PYTHON = str(ROOT / ".venv/bin/python")
STOP = threading.Event()
CHILDREN: list[subprocess.Popen] = []
CHILDREN_LOCK = threading.Lock()


def render_configuration() -> None:
    template = (ROOT / "conf/service_conf.yaml.template").read_text(encoding="utf-8")

    def default_value(match: re.Match[str]) -> str:
        return os.environ.get(match.group(1)) or match.group(2)

    rendered = re.sub(r"\$\{([^}:]+):-([^}]*)}", default_value, template)
    rendered = re.sub(
        r"\$\{([^}]+)}", lambda match: os.environ.get(match.group(1), ""), rendered
    )
    (ROOT / "conf/service_conf.yaml").write_text(rendered, encoding="utf-8")


def configure_nginx() -> None:
    scheme = os.environ.get("API_PROXY_SCHEME", "python").lower()
    source_name = {"hybrid": "ragflow.conf.hybrid", "go": "ragflow.conf.golang"}.get(
        scheme, "ragflow.conf.python"
    )
    shutil.copyfile(
        Path("/etc/nginx/conf.d") / source_name, "/etc/nginx/conf.d/ragflow.conf"
    )
    from lig_runtime.web_cache import configure_assets
    target = Path("/etc/nginx/conf.d/ragflow.conf")
    target.write_text(configure_assets(target.read_text()), encoding="utf-8")
    if os.environ.get("LIG_HTTPS_ENABLED", "false").lower() == "true":
        from lig_runtime.tls_config import enable_tls
        target = Path("/etc/nginx/conf.d/ragflow.conf")
        target.write_text(enable_tls(target.read_text(), os.environ.get("LIG_PUBLIC_HOST", "ragflow.mits3.internal"), Path("/ragflow/tls/tls.crt"), Path("/ragflow/tls/tls.key")), encoding="utf-8")
        subprocess.run(["/usr/sbin/nginx", "-t"], check=True)


def ensure_docling() -> None:
    if os.environ.get(
        "USE_DOCLING", "false"
    ).lower() != "true" or importlib.util.find_spec("docling"):
        return
    version = os.environ.get("DOCLING_VERSION", "==2.71.0")
    raise RuntimeError(
        f"USE_DOCLING=true requires docling{version} to be preinstalled in the image. "
        "Runtime package downloads are disabled so air-gapped startup remains deterministic."
    )


def initialize_database() -> None:
    from api.db.db_models import DB, init_database_tables
    from lig_runtime.client_ocr import initialize_registry

    init_database_tables()
    with DB.connection_context():
        initialize_registry()


def revoke_legacy_shared_mcp_token() -> None:
    token = os.environ.get("LIG_LEGACY_MCP_API_KEY", "").strip()
    if not token or "replace-with" in token:
        return
    from api.db.db_models import APIToken

    deleted = APIToken.delete().where(APIToken.token == token).execute()
    if deleted:
        print("Revoked the legacy shared MCP tenant token.", flush=True)


def spawn(
    command: list[str], *, environment: dict[str, str] | None = None
) -> subprocess.Popen:
    if (
        "rag/svr/task_executor.py" in command
        or "lig_runtime.embedding_transition" in command
    ):
        environment = dict(environment or os.environ)
        environment["LIG_WORKER_BOOT_ID"] = uuid.uuid4().hex
    process = subprocess.Popen(
        command, cwd=ROOT, env=environment, start_new_session=True
    )
    with CHILDREN_LOCK:
        CHILDREN.append(process)
    return process


def unregister(process: subprocess.Popen) -> None:
    with CHILDREN_LOCK:
        if process in CHILDREN:
            CHILDREN.remove(process)


def terminate_tree(process: subprocess.Popen, *, force: bool = False) -> None:
    if os.name == "posix" and isinstance(process.pid, int):
        try:
            os.killpg(process.pid, signal.SIGKILL if force else signal.SIGTERM)
        except ProcessLookupError:
            pass
    elif force:
        process.kill()
    else:
        process.terminate()


def restart_forever(
    command: list[str], *, environment: dict[str, str] | None = None
) -> None:
    retry_delay = 1.0
    while not STOP.is_set():
        started_at = time.monotonic()
        try:
            process = spawn(command, environment=environment)
        except OSError as exc:
            print(
                f"Failed to start child process {command[0]}: {exc}",
                file=sys.stderr,
                flush=True,
            )
            if STOP.wait(retry_delay):
                return
            retry_delay = min(retry_delay * 2, 30.0)
            continue
        try:
            probe_at = started_at + 180
            missed_probes = 0
            while process.poll() is None and not STOP.wait(1):
                if time.monotonic() < probe_at:
                    continue
                from lig_runtime.process_watchdog import responsive

                probe_at = time.monotonic() + 15
                missed_probes = (
                    0 if responsive(command, process.pid) else missed_probes + 1
                )
                if missed_probes >= 3:
                    print(
                        f"Unresponsive child {process.pid}; restarting {command[0]}",
                        file=sys.stderr,
                        flush=True,
                    )
                    terminate_tree(process)
                    try:
                        process.wait(timeout=5)
                    except subprocess.TimeoutExpired:
                        terminate_tree(process, force=True)
                        process.wait()
                    break
            if STOP.is_set() and process.poll() is None:
                try:
                    terminate_tree(process)
                except OSError:
                    pass
        finally:
            if process.poll() is not None:
                # Native parser descendants must not survive executor recycle.
                terminate_tree(process, force=True)
            unregister(process)
        if STOP.is_set():
            return
        if time.monotonic() - started_at >= 60:
            retry_delay = 1.0
        if STOP.wait(retry_delay):
            return
        retry_delay = min(retry_delay * 2, 30.0)


def start_loop(
    command: list[str], *, environment: dict[str, str] | None = None
) -> None:
    threading.Thread(
        target=restart_forever,
        args=(command,),
        kwargs={"environment": environment},
        daemon=True,
    ).start()


def worker_environment() -> dict[str, str]:
    environment = os.environ.copy()
    for candidate in (
        Path("/usr/lib/x86_64-linux-gnu/libjemalloc.so.2"),
        Path("/usr/lib64/libjemalloc.so.2"),
    ):
        if candidate.is_file():
            environment["LD_PRELOAD"] = str(candidate)
            break
    return environment


def parse_arguments() -> argparse.Namespace:
    parser = argparse.ArgumentParser()
    parser.add_argument("--disable-webserver", action="store_true")
    parser.add_argument("--disable-taskexecutor", action="store_true")
    parser.add_argument("--disable-datasync", action="store_true")
    parser.add_argument("--enable-mcpserver", action="store_true")
    parser.add_argument("--enable-adminserver", action="store_true")
    parser.add_argument("--init-model-provider-tables", action="store_true")
    parser.add_argument("--migrate-only", action="store_true")
    parser.add_argument("--skip-database-initialization", action="store_true")
    parser.add_argument("--init-superuser", action="store_true")
    parser.add_argument("--workers", type=int, default=1)
    parser.add_argument("--consumer-no-beg", type=int, default=0)
    parser.add_argument("--consumer-no-end", type=int, default=0)
    parser.add_argument("--host-id")
    parser.add_argument("--mcp-host", default="127.0.0.1")
    parser.add_argument("--mcp-port", type=int, default=9382)
    parser.add_argument("--mcp-base-url", default="http://127.0.0.1:9380")
    parser.add_argument("--mcp-mode", default="host")
    parser.add_argument("--mcp-script-path", default="/ragflow/mcp/server/server.py")
    parser.add_argument("--no-transport-sse-enabled", action="store_true")
    parser.add_argument("--no-transport-streamable-http-enabled", action="store_true")
    parser.add_argument("--no-json-response", action="store_true")
    args = parser.parse_args()
    if args.workers < 1 or args.consumer_no_beg < 0 or args.consumer_no_end < 0:
        parser.error("worker and consumer values must be positive")
    return args


def stop_children(*_args) -> None:
    STOP.set()
    with CHILDREN_LOCK:
        processes = list(CHILDREN)
    for process in processes:
        try:
            if process.poll() is None:
                terminate_tree(process)
        except OSError:
            pass


def main() -> int:
    args = parse_arguments()
    signal.signal(signal.SIGTERM, stop_children)
    signal.signal(signal.SIGINT, stop_children)
    render_configuration()
    if not args.skip_database_initialization:
        initialize_database()

    if args.init_model_provider_tables:
        subprocess.run(
            [
                PYTHON,
                "tools/scripts/mysql_migration.py",
                "--stages",
                "tenant_model_provider,tenant_model_instance,tenant_model,model_id_config",
                "--config",
                "conf/service_conf.yaml",
                "--execute",
                "--database-version",
                "v0.26.1",
                "--mark-database-version-on-success",
            ],
            cwd=ROOT,
            check=True,
        )
        subprocess.run(
            [
                PYTHON,
                "tools/scripts/mysql_migration.py",
                "--stages",
                "model_type_merge,tenant_model_id_migration",
                "--config",
                "conf/service_conf.yaml",
                "--execute",
                "--database-version",
                "v0.27.2",
                "--mark-database-version-on-success",
            ],
            cwd=ROOT,
            check=True,
        )

    revoke_legacy_shared_mcp_token()

    if args.migrate_only:
        subprocess.run([PYTHON, "-m", "lig_runtime.sync_ocr_profiles"], cwd=ROOT, check=True)
        return 0

    configure_nginx()
    ensure_docling()

    scheme = os.environ.get("API_PROXY_SCHEME", "python").lower()
    python_enabled = scheme in {"python", "hybrid"}
    go_enabled = scheme in {"go", "hybrid"}

    if args.enable_adminserver:
        if python_enabled:
            start_loop([PYTHON, "admin/server/admin_server.py"])
        if go_enabled:
            start_loop(["bin/ragflow_server", "--admin"])

    if not args.disable_webserver:
        start_loop(["/usr/sbin/nginx", "-g", "daemon off;"])
        if python_enabled:
            command = [PYTHON, "api/ragflow_server.py"]
            if args.init_superuser:
                command.append("--init-superuser")
            start_loop(command)
            start_loop([PYTHON, "-m", "lig_runtime.embedding_transition"])
        if go_enabled:
            start_loop(["bin/ragflow_server", "--api"])

    if not args.disable_datasync:
        start_loop([PYTHON, "rag/svr/sync_data_source.py"])

    if args.enable_mcpserver:
        command = [
            PYTHON,
            args.mcp_script_path,
            f"--host={args.mcp_host}",
            f"--port={args.mcp_port}",
            f"--base-url={args.mcp_base_url}",
            f"--mode={args.mcp_mode}",
            "--no-transport-sse-enabled"
            if args.no_transport_sse_enabled
            else "--transport-sse-enabled",
            "--no-transport-streamable-http-enabled"
            if args.no_transport_streamable_http_enabled
            else "--transport-streamable-http-enabled",
            "--no-json-response" if args.no_json_response else "--json-response",
        ]
        start_loop(command)

    if not args.disable_taskexecutor:
        hostname = socket.gethostname()
        default_host_id = (
            hostname
            if len(hostname) <= 32
            else hashlib.md5(hostname.encode(), usedforsecurity=False).hexdigest()
        )
        host_id = args.host_id or default_host_id
        begin, end = (
            (args.consumer_no_beg, args.consumer_no_end)
            if args.consumer_no_end > args.consumer_no_beg
            else (0, args.workers)
        )
        for consumer_id in range(begin, end):
            if python_enabled:
                start_loop(
                    [
                        PYTHON,
                        "rag/svr/task_executor.py",
                        "-i",
                        f"{host_id}_{consumer_id}",
                        "-t",
                        "common",
                    ],
                    environment=worker_environment(),
                )
            if go_enabled:
                start_loop(["bin/ragflow_server", "--ingestor"])
            time.sleep(1)

    while not STOP.wait(1):
        pass
    with CHILDREN_LOCK:
        processes = list(CHILDREN)
    for process in processes:
        try:
            process.wait(timeout=10)
        except subprocess.TimeoutExpired:
            terminate_tree(process, force=True)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
