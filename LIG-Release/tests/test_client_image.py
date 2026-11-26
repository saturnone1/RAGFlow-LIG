"""Opt-in built-image checks: python -m unittest discover -s LIG-Release/tests -p test_client_image.py."""

import hashlib
import json
import os
import subprocess
import tempfile
import time
import unittest
import uuid
from pathlib import Path

WORK = Path(os.environ.get("LIG_MIGRATION_WORK", "F:/LIG-RAGFlow-Migration/v1.0.0/work"))
ROOT = Path(__file__).resolve().parents[2]
RELEASE = json.loads((ROOT / "LIG-Release/release.json").read_text(encoding="utf-8"))


def docker(*args):
    result = subprocess.run(["docker", *map(str, args)], check=True, capture_output=True, text=True, encoding="utf-8")
    return result.stdout + (result.stderr if args[0] == "logs" else "")


class PersonalOCRImageTests(unittest.TestCase):
    def test_mcp_default_workspace_is_writable_without_running_as_root(self):
        image = RELEASE["server"]["mcp"]
        metadata = json.loads(docker("image", "inspect", image))[0]
        self.assertEqual(metadata["Config"]["User"], "app")
        docker("run", "--rm", "--network", "none", "--entrypoint", "test", image, "-w", "/app/mcp-files")
        mode = docker("run", "--rm", "--network", "none", "--entrypoint", "stat", image, "-c", "%a", "/app/mcp-files").strip()
        self.assertEqual(mode, "700")

    def test_information_flags_work_without_configuration_or_models(self):
        for image in (RELEASE["server"]["ragflow"], RELEASE["client"]["runner"], RELEASE["client"]["deepdoc"]):
            for flag, expected in (("--help", "Usage:"), ("--version", "RAGFlow version:")):
                result = subprocess.run(["docker", "run", "--rm", "--network", "none", "--entrypoint", "/ragflow/bin/ragflow_server", image, flag], capture_output=True, text=True, encoding="utf-8")
                self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                self.assertIn(expected, result.stdout + result.stderr)
                self.assertNotIn("initialize configuration", result.stdout + result.stderr)

    def test_vl_images_match_pinned_bases_wrapper_sources_and_offline_models(self):
        for key, filename, target in (("vlm", "Dockerfile.vlm", "run_vlm.py"),
                                      ("pipeline", "Dockerfile.pipeline-cpu", "run_pipeline.py")):
            with self.subTest(image=key):
                image = RELEASE["client"][key]
                definition = (ROOT / "LIG-PaddleOCR-VL" / filename).read_text(encoding="utf-8")
                base = definition.splitlines()[0].split("=", 1)[1]
                self.assertIn("@sha256:", base)
                base_layers = json.loads(docker("image", "inspect", base))[0]["RootFS"]["Layers"]
                layers = json.loads(docker("image", "inspect", image))[0]["RootFS"]["Layers"]
                self.assertEqual(layers[:len(base_layers)], base_layers)
                actual = docker("run", "--rm", "--network", "none", "--entrypoint", "sha256sum", image,
                                "/opt/lig-paddleocr-vl/" + target).split()[0]
                self.assertEqual(actual, hashlib.sha256((ROOT / "LIG-PaddleOCR-VL" / target).read_bytes()).hexdigest())
        script = (
            "import importlib.metadata as m,json,pathlib; from packaging.requirements import Requirement; "
            "root=pathlib.Path('/home/paddleocr/.paddlex/official_models'); "
            "reqs=[Requirement(r) for r in m.requires('paddlex') if r.startswith(('vllm','torch==')) and 'genai-vllm-server' in r]; "
            "print(json.dumps({'matchesDependencies':all(m.version(r.name) in r.specifier for r in reqs) and len(reqs)==2, "
            "'assets':{str(p.relative_to(root)):p.stat().st_size for p in root.rglob('*') if p.is_file() and p.suffix in ('.safetensors','.pdiparams','.json')}, "
            "'packages':{n:m.version(n) for n in ('paddleocr','paddlex','vllm','torch','xformers','flash-attn')}}))"
        )
        report = json.loads(docker("run", "--rm", "--network", "none", "--entrypoint", "python3",
                                   RELEASE["client"]["vlm"], "-c", script))
        self.assertTrue(report["matchesDependencies"], report["packages"])
        self.assertGreater(report["assets"]["PaddleOCR-VL-1.6/model.safetensors"], 1000000000)
        self.assertIn("PaddleOCR-VL-1.6/config.json", report["assets"])
        script = (
            "import importlib.metadata as m,json,pathlib,yaml; "
            "root=pathlib.Path('/home/paddleocr/.paddlex/official_models'); "
            "print(json.dumps({'cpuVersion':m.version('paddlepaddle'), "
            "'cudaPackage':any(d.metadata['Name']=='paddlepaddle-gpu' for d in m.distributions()), "
            "'layoutWeights':(root/'PP-DocLayoutV3/inference.pdiparams').stat().st_size, "
            "'pipeline':yaml.safe_load(pathlib.Path('/home/paddleocr/pipeline_config_vllm.yaml').read_text())}))"
        )
        report = json.loads(docker("run", "--rm", "--network", "none", "--entrypoint", "python",
                                   RELEASE["client"]["pipeline"], "-c", script))
        self.assertEqual(report["cpuVersion"], "3.2.1")
        self.assertFalse(report["cudaPackage"])
        self.assertGreater(report["layoutWeights"], 0)
        self.assertEqual(report["pipeline"]["pipeline_name"], "PaddleOCR-VL-1.6")
        recognition = report["pipeline"]["SubModules"]["VLRecognition"]
        self.assertEqual(recognition["model_name"], "PaddleOCR-VL-1.6-0.9B")
        self.assertEqual(recognition["genai_config"]["server_url"], "http://paddleocr-vlm-server:8080/v1")

    def test_deepdoc_weights_are_readable_by_image_user_and_match_build_inputs(self):
        names = ("det.ort", "rec.ort", "layout.ort", "tsr.ort", "ocr.res")
        image = RELEASE["client"]["deepdoc"]
        output = docker("run", "--rm", "--network", "none", "--read-only", "--entrypoint", "sha256sum", image,
                        *("/models/deepdoc/" + name for name in names))
        actual = {Path(line.split()[1]).name: line.split()[0] for line in output.splitlines()}
        for name in names:
            with (WORK / "deps/huggingface.co/InfiniFlow/deepdoc" / name).open("rb") as stream:
                self.assertEqual(actual[name], hashlib.file_digest(stream, "sha256").hexdigest())
        metadata = json.loads(docker("image", "inspect", image))[0]
        self.assertEqual(metadata["Config"]["User"], "10001:10001")
        for key in ("runner", "deepdoc"):
            for path in ("/ragflow/web", "/ragflow/internal/rag/res/deepdoc"):
                docker("run", "--rm", "--network", "none", "--entrypoint", "test",
                       RELEASE["client"][key], "!", "-e", path)

    def test_runner_untrusted_https_pull_native_render_and_result_without_ca_or_models(self):
        self.check_runner_pull("https://localhost:8843")

    def test_runner_http_pull_native_render_and_result_without_certificates_or_models(self):
        self.check_runner_pull("http://127.0.0.1:8844")

    def test_runner_recovers_registration_404_and_ocr_503_without_restart(self):
        self.check_runner_pull("http://127.0.0.1:8844", recovery=True)

    def check_runner_pull(self, server_url, recovery=False):
        identifier = uuid.uuid4().hex[:12]
        fixture, client = "lig-ocr-fixture-" + identifier, "lig-ocr-client-" + identifier
        with tempfile.TemporaryDirectory(prefix="lig-ocr-image-") as temporary:
            state = Path(temporary)
            client_state = state / "client"
            client_state.mkdir()
            config = {"server_url": server_url, "api_key_file": "api-key.txt",
                      "engine": "paddleocr-vl", "name": "Image fixture", "paddle_url": "http://127.0.0.1:8800/layout-parsing"}
            (client_state / "client.json").write_text(json.dumps(config), encoding="utf-8")
            key = "personal-ocr-image-fixture-key"
            (client_state / "api-key.txt").write_text(key, encoding="utf-8")
            try:
                docker("run", "-d", "--name", fixture, "--network", "none", "--entrypoint", "python3",
                       "-e", "TEST_RECOVERY=" + ("1" if recovery else "0"),
                       "-v", f"{state}:/state", "-v", f"{Path(__file__).with_name('personal_ocr_fixture.py')}:/fixture.py:ro",
                       "-v", f"{WORK / 'internal/deepdoc/parser/pdf/pdfium/testdata/page_sizes.pdf'}:/input.pdf:ro",
                       "infiniflow/github_action_runner:latest", "/fixture.py")
                self.wait_for(state / "fixture-ready", fixture, timeout=20)
                docker("run", "-d", "--name", client, "--network", "container:" + fixture,
                       "--read-only", "--tmpfs", "/tmp:mode=1777", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
                       "-v", f"{client_state}:/state:ro", RELEASE["client"]["runner"])
                self.wait_for(state / "result.json", client, timeout=40)
                result = json.loads((state / "result.json").read_text(encoding="utf-8"))
                self.assertEqual(result["protocol"], 2)
                self.assertEqual(len(result["items"]), 3)
                self.assertEqual(len(list(state.glob("page-*.json"))), 3)
                self.assertEqual(json.loads((state / "page-1.json").read_text()), {"width": 1191, "height": 1684})
                self.assertEqual(json.loads((state / "page-3.json").read_text()), {"width": 600, "height": 800})
                self.assertIn("한국어 이미지 검사", json.dumps(result, ensure_ascii=False))
                if recovery:
                    evidence = json.loads((state / "recovery.json").read_text(encoding="utf-8"))
                    self.assertEqual(evidence, {"registrations": 2, "failureCode": "ENGINE_NOT_READY"})
                    self.assertNotIn("restart_required", docker("logs", client))
                metadata = json.loads(docker("inspect", client))[0]
                self.assertFalse(metadata["HostConfig"].get("PortBindings"))
                self.assertTrue(metadata["HostConfig"]["ReadonlyRootfs"])
                self.assertEqual(metadata["HostConfig"]["Memory"], 0)
                self.assertEqual(metadata["HostConfig"]["NanoCpus"], 0)
                self.assertEqual(metadata["Config"]["User"], "10001:10001")
                logs = docker("logs", client)
                self.assertNotIn(key, logs)
                self.assertNotIn("server-key", logs)
            finally:
                for name in (client, fixture):
                    subprocess.run(["docker", "rm", "-f", name], capture_output=True, check=False)

    def wait_for(self, path, container, timeout):
        expires = time.monotonic() + timeout
        while time.monotonic() < expires:
            failure = path.parent / "failure.txt"
            if failure.exists():
                self.fail(failure.read_text(encoding="utf-8") + "\n" + docker("logs", container))
            if path.exists():
                return
            state = json.loads(docker("inspect", container))[0]["State"]
            if not state["Running"]:
                self.fail("Container exited: " + docker("logs", container))
            time.sleep(0.2)
        self.fail("Timed out waiting for " + path.name + "\n" + docker("logs", container))


if __name__ == "__main__":
    unittest.main()
