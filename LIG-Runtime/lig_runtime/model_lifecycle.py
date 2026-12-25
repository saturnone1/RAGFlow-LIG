"""Release idle GPU parser caches by recycling the isolated executor."""

import os
from threading import Event

_GPU_DEEPDOC_USED = Event()


def mark_deepdoc_models():
    if os.environ.get("DEVICE", "cpu").lower() == "gpu":
        _GPU_DEEPDOC_USED.set()


def recycle_idle_gpu_executor(active_tasks: int) -> bool:
    return active_tasks == 0 and _GPU_DEEPDOC_USED.is_set()
