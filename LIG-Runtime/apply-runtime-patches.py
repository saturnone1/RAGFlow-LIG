"""Apply hash-pinned LIG runtime changes to official RAGFlow v0.27.2."""

from __future__ import annotations

import hashlib
import json
import sys
from pathlib import Path


def apply(root: Path, patch_directory: Path | None = None) -> None:
    root = root.resolve(strict=True)
    directory = patch_directory or Path(__file__).parent / "patches"
    manifest = json.loads((directory / "manifest.json").read_text(encoding="utf-8"))
    if manifest["version"] != "v0.27.2":
        raise ValueError("Unsupported runtime patch version")
    prepared = []
    for relative, specification in manifest["files"].items():
        path = (root / relative).resolve(strict=True)
        if not path.is_relative_to(root):
            raise ValueError(f"Patch path escapes source root: {relative}")
        original = path.read_bytes().replace(b"\r\n", b"\n")
        digest = hashlib.sha256(original).hexdigest()
        if digest != specification["source_sha256"]:
            raise ValueError(f"Unsupported RAGFlow v0.27.2 source: {relative}: {digest}")
        lines = original.decode("utf-8").splitlines(keepends=True)
        for edit in reversed(specification["edits"]):
            lines[edit["start"]:edit["end"]] = edit["lines"]
        output = "".join(lines).encode("utf-8")
        if hashlib.sha256(output).hexdigest() != specification["output_sha256"]:
            raise ValueError(f"Invalid runtime patch output: {relative}")
        compile(output, relative, "exec")
        prepared.append((path, output))
    # Validate every file before changing any source file.
    for path, output in prepared:
        path.write_bytes(output)
    print(f"Applied {len(prepared)} verified runtime patches for v0.27.2")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: apply-runtime-patches.py <ragflow-root>")
    apply(Path(sys.argv[1]))
