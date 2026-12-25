"""Probe process liveness without treating an unavailable dependency as a hang."""

import time
from pathlib import Path
from urllib.request import urlopen


def responsive(command: list[str], pid: int) -> bool:
    if (
        "rag/svr/task_executor.py" in command
        or "lig_runtime.embedding_transition" in command
    ):
        try:
            environment = (
                (Path("/proc") / str(pid) / "environ").read_bytes().split(b"\0")
            )
            boot = next(
                item.split(b"=", 1)[1].decode("ascii")
                for item in environment
                if item.startswith(b"LIG_WORKER_BOOT_ID=")
            )
            coordinator = "lig_runtime.embedding_transition" in command
            heartbeat = Path(
                "/tmp/lig-embedding-heartbeats"
                if coordinator
                else "/tmp/lig-worker-heartbeats"
            ) / str(pid)
            stale_seconds = 900 if coordinator else 120
            return (
                bool(boot)
                and heartbeat.read_text(encoding="ascii").strip() == boot
                and 0 <= time.time() - heartbeat.stat().st_mtime < stale_seconds
            )
        except (OSError, StopIteration, UnicodeError):
            return False
    if "api/ragflow_server.py" in command:
        try:
            with urlopen(
                "http://127.0.0.1:9380/api/v1/system/ping", timeout=5
            ) as response:
                return response.status == 200 and response.read(16) == b"pong"
        except (OSError, ValueError):
            return False
    return True
