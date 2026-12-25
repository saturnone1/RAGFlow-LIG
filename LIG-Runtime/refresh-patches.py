"""Mechanically rebuild pinned patch metadata after editing a prepared tree.

Run apply-runtime-patches.py against an upstream temporary copy, edit that copy,
then run this tool with its path. The checked-in upstream tree is never edited.
"""

import difflib
import hashlib
import json
import sys
from pathlib import Path

root = Path(__file__).resolve().parent
upstream = root.parent / "RAGFlow"
prepared = Path(sys.argv[1]).resolve()
manifest = json.loads((root / "patches/manifest.json").read_text(encoding="utf-8"))
diff = []
for relative, spec in manifest["files"].items():
    source = (upstream / relative).read_bytes().replace(b"\r\n", b"\n")
    if hashlib.sha256(source).hexdigest() != spec["source_sha256"]:
        raise ValueError(f"Upstream source drift: {relative}")
    output = (prepared / relative).read_bytes().replace(b"\r\n", b"\n")
    compile(output, relative, "exec")
    before, after = source.decode().splitlines(keepends=True), output.decode().splitlines(keepends=True)
    spec["output_sha256"] = hashlib.sha256(output).hexdigest()
    spec["edits"] = [
        {"start": i, "end": j, "lines": after[a:b]}
        for op, i, j, a, b in difflib.SequenceMatcher(None, before, after, autojunk=False).get_opcodes()
        if op != "equal"
    ]
    diff.extend(difflib.unified_diff(before, after, fromfile="a/" + relative, tofile="b/" + relative))
(root / "patches/manifest.json").write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
(root / "patches/changes.patch").write_text("".join(diff), encoding="utf-8")
