"""Pause one isolated executor and verify supervisor recovery; no shell required."""
import os
import signal
import time
from pathlib import Path


def workers():
    result = {}
    for path in Path("/proc").glob("[0-9]*/cmdline"):
        try:
            if b"rag/svr/task_executor.py" in path.read_bytes():
                pid = int(path.parent.name)
                environment = (path.parent / "environ").read_bytes()
                if b"LIG_WORKER_BOOT_ID=" in environment:
                    result[pid] = environment
        except OSError:
            pass
    return result


original = workers()
assert original, "No isolated executor found"
pid = min(original)
try:
    os.kill(pid, signal.SIGSTOP)
    heartbeat = Path("/tmp/lig-worker-heartbeats") / str(pid)
    os.utime(heartbeat, (0, 0))
    print("Paused executor and made its heartbeat stale:", pid, flush=True)
    deadline = time.monotonic() + 75
    while time.monotonic() < deadline:
        current = workers()
        if pid not in current and len(current) >= len(original):
            print("PASS stalled executor was replaced; sibling executors remained running", flush=True)
            break
        time.sleep(1)
    else:
        raise AssertionError("Supervisor did not replace the stalled executor")
finally:
    if workers().get(pid) == original[pid]:
        os.kill(pid, signal.SIGCONT)
