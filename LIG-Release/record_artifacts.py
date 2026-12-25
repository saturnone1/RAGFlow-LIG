"""Record reviewed local build evidence. Does not build, deploy or alter services."""
import argparse
import datetime
import json
from pathlib import Path

import build_release as release


def record(work, receipt_path):
    work = work.resolve()
    receipts = json.loads(receipt_path.read_text(encoding="utf-8"))
    results = receipts["testResults"]
    for name, result in results.items():
        log = Path(result["log"])
        if result.get("exitCode") != 0 or not result.get("command") or not log.is_file():
            raise ValueError("Only actual passed commands with existing logs may be recorded: " + name)
        result["sha256"] = release.sha256(log)
        result["bundledLog"] = "logs/" + name + ".log"

    runtime = {"/ragflow/bin/ragflow_server": work / "bin/ragflow_server",
               "/ragflow/internal/rag/res/ner.json": work / "internal/rag/res/ner.json",
               "/ragflow/internal/rag/res/synonym.json": work / "internal/rag/res/synonym.json"}
    for folder in ("web/dist", "conf/models"):
        for path in sorted((work / folder).rglob("*")):
            if path.is_file():
                if path.is_symlink():
                    raise ValueError("Runtime source must not be a linked file")
                runtime["/ragflow/" + path.relative_to(work).as_posix()] = path
    files = {name: release.sha256(path) for name, path in runtime.items()}
    weights = work / "deps/huggingface.co/InfiniFlow/deepdoc"
    model_hashes = {name: release.sha256(weights / name) for name in
                    ("det.ort", "rec.ort", "layout.ort", "tsr.ort", "ocr.res")}
    images = {}
    for image in set(release.RELEASE["server"].values()) | set(release.RELEASE["client"].values()):
        actual = json.loads(release.run("docker", "image", "inspect", image, capture=True))[0]
        if actual["Os"] != "linux" or actual["Architecture"] != "amd64":
            raise ValueError("Wrong runtime platform: " + image)
        images[image] = actual["Id"]
    review = {"schemaVersion": 1, "version": release.RELEASE["version"],
              "reviewedAtUtc": datetime.datetime.now(datetime.timezone.utc).isoformat(),
              "sourceSha256": release.source_inventory(), "imageIds": images,
              "binarySha256": files["/ragflow/bin/ragflow_server"],
              "serverFilesSha256": files, "deepdocModelSha256": model_hashes,
              "realModelInference": False, "companyRuntimeValidated": False,
              "testResults": results, "scope": receipts["scope"]}
    destination = release.SOURCE / "artifacts.json"
    if destination.exists():
        raise ValueError("Do not overwrite an existing reviewed artifact record")
    destination.write_text(json.dumps(review, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    release.verify_artifacts()
    release.verify_client_sources()
    print("PASS: reviewed sources, all runtime files, image identities, client weights and test-log hashes agree")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--work", type=Path, required=True)
    parser.add_argument("--receipts", type=Path, required=True)
    args = parser.parse_args()
    record(args.work, args.receipts)
