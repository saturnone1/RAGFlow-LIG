"""Container health probe for isolated task executors without a shell."""

from __future__ import annotations

import os
import time
from pathlib import Path


def process_counts(proc_root: Path = Path("/proc"), heartbeat_root: Path = Path("/tmp/lig-worker-heartbeats")) -> tuple[int, int]:
    python_workers = 0
    go_workers = 0
    for cmdline_path in proc_root.glob("[0-9]*/cmdline"):
        try:
            command = cmdline_path.read_bytes().replace(b"\0", b" ")
        except OSError:
            continue
        if b"rag/svr/task_executor.py" in command:
            try:
                heartbeat = heartbeat_root / cmdline_path.parent.name
                environment = (cmdline_path.parent / "environ").read_bytes().split(b"\0")
                boot_id = next(value.split(b"=", 1)[1].decode("ascii") for value in environment if value.startswith(b"LIG_WORKER_BOOT_ID="))
                if not boot_id or heartbeat.read_text(encoding="ascii").strip() != boot_id:
                    continue
                heartbeat_age = time.time() - heartbeat.stat().st_mtime
            except (OSError, StopIteration, UnicodeError):
                continue
            if 0 <= heartbeat_age < 120:
                python_workers += 1
        if b"bin/ragflow_server" in command and b"--ingestor" in command:
            go_workers += 1
    return python_workers, go_workers


def main() -> int:
    try:
        expected = int(os.environ.get("TASK_EXECUTOR_WORKERS", "1"))
    except ValueError:
        return 1
    if expected < 1:
        return 1

    scheme = os.environ.get("API_PROXY_SCHEME", "python").lower()
    python_workers, go_workers = process_counts()
    python_ready = scheme not in {"python", "hybrid"} or python_workers >= expected
    go_ready = scheme not in {"go", "hybrid"} or go_workers >= expected
    return 0 if python_ready and go_ready else 1


if __name__ == "__main__":
    raise SystemExit(main())
