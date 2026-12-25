"""Prepare independently extractable Naver-sized volumes; never upload or send mail."""

import argparse
import hashlib
import json
import math
import os
import shutil
import subprocess
import tempfile
from pathlib import Path

PART_BYTES = 1_800_000_000
NAVER_FILE_LIMIT = 2_000_000_000
COMPONENTS = (
    ("server", "서버 · Kubernetes"),
    ("clients/deepdoc-cpu", "개인 PC · DeepDOC CPU"),
    ("clients/paddleocr-vl", "개인 PC · PaddleOCR-VL"),
)


def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def snapshot(root):
    result = {}
    for path in sorted(root.rglob("*")):
        if path.is_symlink():
            raise ValueError("Release input must not contain linked files")
        if path.is_file():
            stat = path.stat()
            result[path.relative_to(root).as_posix()] = (stat.st_size, stat.st_mtime_ns)
    return result


def create(source, output, archiver):
    source, output, archiver = source.resolve(), output.resolve(), archiver.resolve()
    if output.exists() or source == output or source in output.parents or output in source.parents:
        raise ValueError("Use a new output directory separate from the source release")
    if not archiver.is_file():
        raise ValueError("A working Bandizip console executable is required")
    release = json.loads((source / "manifest.json").read_text(encoding="utf-8"))
    if not release.get("imageArchivesVerified"):
        raise ValueError("Use a completed, verified release")
    before = snapshot(source)
    for name, entry in release["files"].items():
        if name not in before or before[name][0] != entry["bytes"]:
            raise ValueError("Release file missing or changed: " + name)
    total = sum(size for size, _ in before.values())
    output.parent.mkdir(parents=True, exist_ok=True)
    if shutil.disk_usage(output.parent).free < total + 1024**3:
        raise ValueError("Not enough output-drive space; no Docker export is needed")
    output.mkdir()
    records = {}
    known_hashes = {}

    with tempfile.TemporaryDirectory(prefix="lig-mail-", dir=output.parent) as temporary:
        environment = dict(os.environ, TEMP=temporary, TMP=temporary)
        for relative, title in COMPONENTS:
            folder = source / relative
            target = output / relative
            target.mkdir(parents=True)
            prefix = "LIG-RAGFlow-1.0.0-" + relative.replace("/", "-")
            archive = target / (prefix + ".7z")
            print("Creating: " + title, flush=True)
            subprocess.run([str(archiver), "c", "-fmt:7z", "-l:0", f"-v:{PART_BYTES}",
                            "-r", str(archive), folder.name, str(source / "README.ko.md")],
                           cwd=folder.parent, env=environment, check=True)
            parts = sorted(target.glob(prefix + ".7z.*"))
            if not parts and archive.is_file():
                parts = [archive]
            if not parts or (parts[0] != archive and [int(p.suffix[1:]) for p in parts] != list(range(1, len(parts) + 1))):
                raise RuntimeError("Incomplete volume sequence: " + relative)
            if any(not 0 < p.stat().st_size <= PART_BYTES for p in parts):
                raise RuntimeError("Invalid or oversized volume")
            subprocess.run([str(archiver), "t", str(parts[0])], cwd=target,
                           env=environment, check=True)
            entries = []
            for path in parts:
                record = {"name": path.name, "bytes": path.stat().st_size, "sha256": digest(path)}
                entries.append(record)
                known_hashes[path.relative_to(output).as_posix()] = record["sha256"]
            batches = [[p["name"] for p in entries[offset:offset + 10]]
                       for offset in range(0, len(entries), 10)]
            metadata = {"source_release": release["version"], "component": relative,
                        "source_component_manifest_sha256": digest(folder / "manifest.json"),
                        "part_limit_bytes": PART_BYTES, "archive_integrity_test": "passed",
                        "parts": entries, "mail_batches": batches}
            (target / "manifest.json").write_text(json.dumps(metadata, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
            (target / "SHA256SUMS.txt").write_text("".join(
                f'{p["sha256"]}  {p["name"]}\n' for p in entries), encoding="utf-8")
            guide = f"""{title} — 네이버 메일용 분할 압축

파일 수: {len(entries)} / 메일 수: {len(batches)}
파일당 최대: 1,800,000,000바이트 (1.8GB, 네이버 파일당 2GB 미만)

1. 아래 메일별 목록의 분할 파일을 빠짐없이 첨부합니다.
2. 받는 PC에서 같은 묶음의 파일을 모두 한 폴더에 저장합니다.
3. 이름/확장자를 바꾸지 말고 {parts[0].name} 파일을 반디집 또는 7-Zip으로 엽니다.
4. 빈 폴더에 압축 해제합니다. 분할 파일을 각각 따로 해제하거나 번호를 섞지 마십시오.
5. 압축 해제된 {folder.name}/ 폴더의 설치 설명서를 따릅니다.
   서버는 server/kubernetes/README.ko.md, 개인 PC는 해당 폴더의 README.ko.md입니다.

다른 클라이언트 묶음과 합칠 필요가 없습니다. 필요한 클라이언트 구성 하나만 선택합니다.
서버 묶음은 2GB보다 작아 .7z 한 파일인 것이 정상입니다.
SHA256SUMS.txt/manifest.json은 전송 손상 확인용이며 디지털 서명이 아닙니다.
대용량 첨부는 업로드 후 30일/100회 다운로드 제한이 있으므로 즉시 내려받으십시오.
첨부 한도/발송 가능 횟수는 실제 계정 화면에서도 확인합니다. 메일 발송은 자동으로 하지 않습니다.
네이버 공식 안내: https://help.naver.com/service/30029/contents/21295

"""
            for index, batch in enumerate(batches, 1):
                guide += f"메일 {index}/{len(batches)}\n" + "\n".join(batch) + "\n\n"
            (target / "메일전송-압축해제.txt").write_text(guide, encoding="utf-8-sig")
            records[relative] = metadata
            print(f"VERIFIED: {relative}: {len(parts)} parts, {math.ceil(len(parts) / 10)} mail(s)", flush=True)

    if snapshot(source) != before:
        raise RuntimeError("Original release changed during splitting")
    overview = """LIG AI Knowledge Hub 1.0.0 — 네이버 메일용

원본 번들은 변경하지 않았습니다. 이 폴더는 업로드/발송 없이 분할 압축만 준비한 결과입니다.
서버는 server/, 개인 PC는 clients/ 아래의 필요한 구성 하나를 사용합니다.
각 묶음의 메일전송-압축해제.txt에 첨부 순서/해제 방법이 있습니다.
파일당 최대 1.8GB이며 메일 한 통당 대용량 파일은 최대 10개로 나눴습니다.
첨부 1일 발송 횟수와 다운로드 기간/횟수는 네이버 계정의 현재 정책을 확인하십시오.
공식 기준: https://help.naver.com/service/30029/contents/21295

"""
    for relative, metadata in records.items():
        size = sum(p["bytes"] for p in metadata["parts"])
        overview += f'{relative}: {len(metadata["parts"])}개, {size / 1024**3:.2f}GiB, 메일 {len(metadata["mail_batches"])}통\n'
    (output / "먼저읽기.txt").write_text(overview, encoding="utf-8-sig")
    files = {}
    for path in sorted(output.rglob("*")):
        if path.is_file():
            relative = path.relative_to(output).as_posix()
            files[relative] = {"bytes": path.stat().st_size,
                               "sha256": known_hashes.get(relative) or digest(path)}
    result = {"source_release": release["version"], "source_manifest_sha256": digest(source / "manifest.json"),
              "volume_bytes": PART_BYTES, "naver_file_limit_bytes": NAVER_FILE_LIMIT,
              "all_archives_tested": True, "source_unchanged": True, "mail_sent": False,
              "components": records, "files": files}
    (output / "manifest.json").write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print("COMPLETE: " + str(output), flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--archiver", type=Path, default=Path("C:/Program Files/Bandizip/bz.exe"))
    args = parser.parse_args()
    create(args.source, args.output, args.archiver)
