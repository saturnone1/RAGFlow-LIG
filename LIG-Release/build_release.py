"""Developer-only image packaging. Never installs services or applies manifests."""

import argparse
import gzip
import hashlib
import importlib.util
import json
import os
import shutil
import subprocess
import tarfile
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
SOURCE = ROOT / "LIG-Release"
RELEASE = json.loads((SOURCE / "release.json").read_text(encoding="utf-8"))


def run(*args, capture=False):
    print("+ " + " ".join(map(str, args)), flush=True)
    return subprocess.run(list(map(str, args)), cwd=ROOT, check=True,
                          capture_output=capture, text=capture,
                          encoding="utf-8" if capture else None).stdout


def verify_client_sources():
    review = load_artifact_review()
    expected = review["binarySha256"]
    for key in ("runner", "deepdoc"):
        actual = run("docker", "run", "--rm", "--network", "none", "--entrypoint", "sha256sum",
                     RELEASE["client"][key], "/ragflow/bin/ragflow_server", capture=True).split()[0]
        if actual != expected:
            raise RuntimeError("Personal OCR image has a different Go binary: " + key)
    weights = review["deepdocModelSha256"]
    if set(weights) != {"det.ort", "rec.ort", "layout.ort", "tsr.ort", "ocr.res"}:
        raise RuntimeError("DeepDOC model inventory is incomplete")
    actual = run("docker", "run", "--rm", "--network", "none", "--entrypoint", "sha256sum",
                 RELEASE["client"]["deepdoc"], *("/models/deepdoc/" + name for name in weights), capture=True)
    if {Path(line.split()[1]).name: line.split()[0] for line in actual.splitlines()} != weights:
        raise RuntimeError("DeepDOC image does not contain the reviewed model weights")
    return {"binarySha256": expected, "deepdocModelSha256": weights}


def load_artifact_review():
    path = SOURCE / "artifacts.json"
    if not path.is_file():
        raise RuntimeError("Current source/image validation is missing; do not package old images")
    return json.loads(path.read_text(encoding="utf-8"))


def verify_server_sources(review):
    files = review.get("serverFilesSha256", {})
    required = {"/ragflow/bin/ragflow_server", "/ragflow/web/dist/index.html",
                "/ragflow/conf/models/paddleocr_local.json",
                "/ragflow/internal/rag/res/ner.json", "/ragflow/internal/rag/res/synonym.json"}
    if not required.issubset(files) or files["/ragflow/bin/ragflow_server"] != review.get("binarySha256"):
        raise RuntimeError("Server runtime file validation is incomplete")
    for name in files:
        if (".." in name.split("/") or not (name in required or
                name.startswith("/ragflow/conf/models/") and name.endswith(".json") or
                name.startswith("/ragflow/web/dist/"))):
            raise RuntimeError("Invalid server runtime validation path")
    actual = {}
    names = sorted(files)
    # Keep Windows CreateProcess arguments below its command-line length limit.
    for start in range(0, len(names), 100):
        output = run("docker", "run", "--rm", "--network", "none", "--entrypoint", "sha256sum",
                     RELEASE["server"]["ragflow"], *names[start:start + 100], capture=True)
        actual.update({line.split(maxsplit=1)[1].strip(): line.split()[0] for line in output.splitlines()})
    if actual != files:
        raise RuntimeError("Server image does not contain the reviewed binary, UI or provider catalogs")
    run("docker", "run", "--rm", "--network", "none", "--entrypoint", "test",
        RELEASE["server"]["ragflow"], "!", "-e", "/ragflow/internal/rag/res/deepdoc")


def verify_artifacts():
    review = load_artifact_review()
    if review.get("schemaVersion") != 1 or review.get("version") != RELEASE["version"]:
        raise RuntimeError("Artifact validation schema or release version does not match")
    if review.get("sourceSha256") != source_inventory():
        raise RuntimeError("Sources changed after artifact validation")
    expected_images = set(RELEASE["server"].values()) | set(RELEASE["client"].values())
    if set(review.get("imageIds", {})) != expected_images:
        raise RuntimeError("Validated images differ from release.json")
    for image, expected in review["imageIds"].items():
        actual = json.loads(run("docker", "image", "inspect", image, capture=True))[0]["Id"]
        if actual != expected:
            raise RuntimeError("Image changed after artifact validation: " + image)
    verify_server_sources(review)
    required = {"go", "frontend-typecheck", "frontend-tests", "frontend-build", "image-smoke",
                "pdf-integration", "large-upload-integration", "personal-ocr-integration", "settings-propagation",
                "account-isolation", "restart-recovery", "shadow-reembedding"}
    results = review.get("testResults", {})
    if not required.issubset(results):
        raise RuntimeError("Artifact validation is missing required test results")
    for name, result in results.items():
        log = Path(result["log"])
        if result.get("exitCode") != 0 or not result.get("command") or not log.is_file() or sha256(log) != result.get("sha256"):
            raise RuntimeError("Missing, failed or changed validation evidence: " + name)
    return review


def make_server(destination):
    spec = importlib.util.spec_from_file_location("server_manifests", SOURCE / "server_manifests.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    module.render(RELEASE["server"], destination)
    shutil.copyfile(SOURCE / "secrets.example.yaml", destination / "secrets.example.yaml")
    shutil.copyfile(SOURCE / "SERVER.ko.md", destination / "README.ko.md")
    shutil.copyfile(ROOT / "LIG-Migration/v1.0.0/OCR-GATEWAY-SETTINGS.ko.txt",
                    destination / "OCR-GATEWAY-SETTINGS.ko.txt")


def make_client(destination, engine):
    spec = importlib.util.spec_from_file_location("client_manifests", SOURCE / "client_manifests.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    module.render(RELEASE["client"], destination, engine)
    shutil.copyfile(SOURCE / "CLIENT.ko.md", destination / "README.ko.md")
    shutil.copyfile(SOURCE / "OCR-RUNTIMES.ko.txt", destination / "OCR-RUNTIMES.ko.txt")


def export_images(path, images, image_ids):
    if os.name == "nt":
        # Docker save stages uncompressed layers on the Windows system drive.
        required = sum(json.loads(run("docker", "image", "inspect", image, capture=True))[0]["Size"]
                       for image in images) + 4 * 1024**3
        if shutil.disk_usage(os.environ["SystemDrive"] + "\\").free < required:
            raise RuntimeError("Insufficient system-drive space for Docker export; reuse a verified archive or free space first")
    print("Exporting " + str(path), flush=True)
    # A single export at a time avoids parallel Docker temporary disk expansion.
    # No raw tar is stored on the Windows system drive.
    partial = path.with_name(path.name + ".partial")
    if partial.exists():
        if partial.is_symlink():
            raise ValueError("Refuse linked export file")
        partial.unlink()
    with (partial.open("xb") as output,
          gzip.GzipFile(fileobj=output, mode="wb", compresslevel=6, mtime=0) as packed,
          subprocess.Popen(["docker", "save", *images], stdout=subprocess.PIPE) as process):
        try:
            shutil.copyfileobj(process.stdout, packed, length=4 * 1024 * 1024)
        except BaseException:
            process.terminate()
            process.wait()
            raise
        if process.wait() != 0:
            raise RuntimeError("Docker image export failed")
    verify_archive(partial, images, image_ids)
    partial.rename(path)


def sha256(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def verify_archive(path, expected, image_ids=None):
    # Stream through gzip+tar, checking both gzip CRC and actual saved image tags.
    found = set()
    saved = []
    config_digests = {}
    with gzip.open(path, "rb") as packed:
        with tarfile.open(fileobj=packed, mode="r|") as archive:
            for item in archive:
                if item.name == "manifest.json":
                    saved = json.load(archive.extractfile(item))
                    found.update(tag for entry in saved for tag in entry.get("RepoTags", []))
                elif item.isfile() and item.size < 8 * 1024 * 1024 and image_ids:
                    config_digests[item.name] = hashlib.sha256(archive.extractfile(item).read()).hexdigest()
        while packed.read(4 * 1024 * 1024):
            pass
    if found != set(expected):
        raise RuntimeError(f"Saved image manifest mismatch: expected {expected}, got {found}")
    if image_ids:
        for entry in saved:
            for tag in entry.get("RepoTags", []):
                if "sha256:" + config_digests.get(entry["Config"], "") != image_ids[tag]:
                    raise RuntimeError("Saved image ID does not match: " + tag)


def source_inventory():
    paths = [ROOT / "README.md"]
    for folder in ("LIG-Release", "LIG-Migration/v1.0.0", "LIG-OCR-Client", "LIG-PaddleOCR-VL", "LIG-UI/overlay", "RAGFlow-MCP-LIG"):
        for path in (ROOT / folder).rglob("*"):
            if (path.is_file() and not any(part in {".git", "__pycache__", "state", "bin", "obj", "node_modules", "dist"}
                                           for part in path.relative_to(ROOT).parts)
                    and (path.suffix in {".py", ".json", ".yaml", ".yml", ".mjs", ".cjs", ".tsx", ".ts", ".go", ".h", ".hpp", ".c", ".cc", ".cpp", ".conf", ".txt", ".md", ".cs", ".csproj", ".css", ".woff2", ".woff", ".ttf", ".mp4", ".webp", ".png", ".svg", ".jpg", ".html"}
                         or path.name.startswith("Dockerfile") or path.name == ".dockerignore")
                    and path.name not in {".env.secret", ".env.operator", "artifacts.json"}):
                paths.append(path)
    return {str(path.relative_to(ROOT)).replace("\\", "/"): sha256(path) for path in sorted(set(paths))}


def write_manifests(output, manifest, image_sets):
    """Write independent component metadata and the final release completion marker."""
    for folder, images in image_sets.items():
        prefix = folder + "/"
        component = {
            "version": RELEASE["version"], "platform": RELEASE["platform"],
            "imageIds": {image: manifest["imageIds"][image] for image in images},
            "files": {name[len(prefix):]: record for name, record in manifest["files"].items()
                      if name.startswith(prefix) and name != folder + "/manifest.json"},
        }
        local_manifest = output / folder / "manifest.json"
        local_manifest.write_text(json.dumps(component, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        manifest["files"][folder + "/manifest.json"] = {
            "bytes": local_manifest.stat().st_size, "sha256": sha256(local_manifest)}
    (output / "manifest.json").write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


def package(output, resume=False):
    output = output.resolve()
    if output.exists() and (not resume or (output / "manifest.json").exists()):
        raise ValueError("Use a new output directory; existing files are never overwritten")
    if ROOT == output or ROOT in output.parents:
        raise ValueError("Export outside the source checkout")
    review = verify_artifacts()
    client_sources = verify_client_sources()
    output.mkdir(parents=True, exist_ok=True)
    before = source_inventory()
    make_server(output / "server/kubernetes")
    verification = output / "server/verification"
    verification.mkdir(exist_ok=True)
    shutil.copyfile(SOURCE / "artifacts.json", verification / "artifacts.json")
    shutil.copyfile(SOURCE / "RECOVERY-RESULT.ko.md", verification / "RECOVERY-RESULT.ko.md")
    shutil.copyfile(SOURCE / "REVIEW-20261124.ko.txt", verification / "REVIEW-20261124.ko.txt")
    shutil.copyfile(SOURCE / "REVIEW-20261124-4.ko.txt", verification / "REVIEW-20261124-4.ko.txt")
    shutil.copyfile(ROOT / "LIG-Migration/v1.0.0/tests/BROWSER-FIX-20261124.txt",
                    verification / "BROWSER-FIX-20261124.txt")
    logs = verification / "logs"
    logs.mkdir(exist_ok=True)
    for name, result in review["testResults"].items():
        if not name.replace("-", "").isalnum():
            raise RuntimeError("Invalid validation result name")
        shutil.copyfile(result["log"], logs / (name + ".log"))
    for name, engine in (("deepdoc-cpu", "deepdoc"), ("paddleocr-vl", "paddleocr-vl")):
        make_client(output / "clients" / name, engine)
    shutil.copyfile(SOURCE / "README.ko.md", output / "README.ko.md")
    image_sets = {
        "server": list(RELEASE["server"].values()),
        "clients/deepdoc-cpu": [RELEASE["client"]["deepdoc"]],
        "clients/paddleocr-vl": [RELEASE["client"][key] for key in ("runner", "vlm", "pipeline")],
    }
    identities = {}
    for folder, images in image_sets.items():
        for image in images:
            metadata = json.loads(run("docker", "image", "inspect", image, capture=True))[0]
            if metadata["Os"] != "linux" or metadata["Architecture"] != "amd64":
                raise ValueError("Only verified linux/amd64 images may be packaged")
            identities[image] = metadata["Id"]
        archives = [("images.tar.gz", images)]
        for filename, archived_images in archives:
            path = output / folder / filename
            if path.is_symlink():
                raise ValueError("Refuse linked image archive")
            partial = path.with_name(path.name + ".partial")
            if partial.exists():
                if partial.is_symlink():
                    raise ValueError("Refuse linked partial archive")
                partial.unlink()
            if resume and path.exists() and path.stat().st_size == 0:
                path.unlink()
            if resume and path.exists():
                verify_archive(path, archived_images, identities)
                print("Reused verified archive: " + str(path), flush=True)
            else:
                export_images(path, archived_images, identities)
        for image in images:
            if json.loads(run("docker", "image", "inspect", image, capture=True))[0]["Id"] != identities[image]:
                raise RuntimeError("Image changed during packaging: " + image)
        print("Verified image archive: " + folder, flush=True)
    if source_inventory() != before:
        raise RuntimeError("Sources changed during packaging; refuse to publish a mixed release")
    manifest = {"version": RELEASE["version"], "ragflow": RELEASE["ragflow"],
                "platform": RELEASE["platform"], "imageIds": identities,
                "sourceSha256": before, "gitHead": run("git", "rev-parse", "HEAD", capture=True).strip(),
                "gitWorkingTreeDirty": bool(run("git", "status", "--porcelain", capture=True).strip()),
                "createdAtUnix": int(time.time()), "imageArchivesVerified": True,
                "hostControlScriptsIncluded": False, "llmOrEmbeddingModelsIncluded": False,
                "existingUserDataIncluded": False, "personalOCRArtifacts": client_sources,
                "files": {}}
    for path in sorted(output.rglob("*")):
        if not path.is_file():
            continue
        if path.suffix.lower() in {".ps1", ".sh", ".bat", ".cmd", ".exe"}:
            raise RuntimeError("Host control scripts must never enter this release")
        manifest["files"][str(path.relative_to(output)).replace("\\", "/")] = {
            "bytes": path.stat().st_size, "sha256": sha256(path)}
    write_manifests(output, manifest, image_sets)
    print("COMPLETE: " + str(output), flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--resume", action="store_true", help="Resume an unpublished output; verify image IDs before reuse")
    args = parser.parse_args()
    package(args.output, args.resume)
