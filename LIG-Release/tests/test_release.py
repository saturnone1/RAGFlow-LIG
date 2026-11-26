import gzip
import hashlib
import importlib.util
import io
import json
import tarfile
import tempfile
import unittest
from unittest.mock import patch
from pathlib import Path

import yaml

spec = importlib.util.spec_from_file_location("build_release", Path(__file__).resolve().parents[1] / "build_release.py")
release = importlib.util.module_from_spec(spec)
spec.loader.exec_module(release)


class ReleaseTests(unittest.TestCase):
    def test_mail_components_match_supported_release_variants(self):
        spec = importlib.util.spec_from_file_location("split_mail", release.SOURCE / "split_mail.py")
        mail = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(mail)
        self.assertEqual([name for name, _ in mail.COMPONENTS],
                         ["server", "clients/deepdoc-cpu", "clients/paddleocr-vl"])

    def test_source_inventory_covers_native_pdf_serialization(self):
        inventory = release.source_inventory()
        header = "LIG-Migration/v1.0.0/overlay/internal/deepdoc/parser/pdf/pdfium/pdf_buffer.h"
        self.assertIn(header, inventory)
        self.assertEqual(inventory[header], release.sha256(release.ROOT / header))

    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.root = Path(self.temp.name)

    def tearDown(self):
        self.temp.cleanup()

    def test_company_render_is_complete_without_optional_models(self):
        target = self.root / "server"
        release.make_server(target)
        self.assertIn("Exact POST URL", (target / "OCR-GATEWAY-SETTINGS.ko.txt").read_text(encoding="utf-8"))
        docs = list(yaml.safe_load_all((target / "ragflow.yaml").read_text(encoding="utf-8")))
        kinds = [d["kind"] for d in docs]
        self.assertEqual(kinds.count("StatefulSet"), 5)
        self.assertEqual(kinds.count("Deployment"), 5)
        self.assertNotIn("Secret", kinds)
        self.assertNotIn("Ingress", kinds)
        self.assertEqual(kinds.count("Namespace"), 1)
        for doc in docs:
            if doc["kind"] != "Namespace":
                self.assertEqual(doc["metadata"]["namespace"], "lig-ragflow")
        controllers = [d for d in docs if d["kind"] in {"Deployment", "StatefulSet"}]
        images = {c["image"] for d in controllers for c in d["spec"]["template"]["spec"]["containers"]}
        self.assertEqual(images, set(release.RELEASE["server"].values()))
        for doc in controllers:
            for container in doc["spec"]["template"]["spec"]["containers"]:
                self.assertNotIn("limits", container.get("resources", {}))
                self.assertEqual(container["imagePullPolicy"], "Never")
        for mode in ("api", "admin", "worker"):
            pod = next(d for d in controllers if d["metadata"]["name"] == "lig-ragflow-" + mode)
            container = pod["spec"]["template"]["spec"]["containers"][0]
            env = {e["name"]: e for e in container["env"]}
            self.assertEqual(env["LIG_CLIENT_OCR_ONLY"]["value"], "true")
            self.assertEqual(env["MAX_DOCUMENT_UPLOAD_SIZE"]["value"], "0")
            self.assertEqual(env["MAX_MULTIPART_CONTENT_LENGTH"]["value"], "0")
            self.assertEqual(env["LIG_DOCUMENT_PASSWORD_KEY"]["valueFrom"]["secretKeyRef"]["name"], "lig-ragflow-secrets")
            self.assertTrue(env["LIG_DOCUMENT_PASSWORD_KEY"]["valueFrom"]["secretKeyRef"]["optional"])
            self.assertTrue(env["RAGFLOW_SECRET_KEY"]["valueFrom"]["secretKeyRef"]["optional"])
            self.assertEqual(pod["spec"]["template"]["spec"]["volumes"][0]["secret"]["secretName"], "lig-ragflow-secrets")
        self.assertIn("NetworkPolicy", kinds)
        job = yaml.safe_load((target / "migrate.yaml").read_text(encoding="utf-8"))
        self.assertIn("--migrate", job["spec"]["template"]["spec"]["containers"][0]["args"])
        self.assertEqual(job["spec"]["template"]["metadata"]["labels"]["app"], "lig-ragflow")
        self.assertEqual(job["spec"]["template"]["metadata"]["labels"]["component"], "migrate")
        self.assertNotIn("isolated-v1-test-only", (target / "ragflow.yaml").read_text(encoding="utf-8"))
        self.assertNotIn("AAAAAAAAAAAA", (target / "secrets.example.yaml").read_text(encoding="utf-8"))
        secret = yaml.safe_load((target / "secrets.example.yaml").read_text(encoding="utf-8"))["stringData"]
        self.assertNotIn("LIG_DOCUMENT_PASSWORD_KEY", secret)
        self.assertNotIn("RAGFLOW_SECRET_KEY", secret)
        ingresses = list(yaml.safe_load_all((target / "access/ingress.yaml").read_text(encoding="utf-8")))
        self.assertEqual(len(ingresses), 2)
        for ingress in ingresses:
            self.assertEqual(ingress["spec"]["ingressClassName"], "nginx")
            self.assertNotIn("tls", ingress["spec"])
            self.assertEqual(ingress["metadata"]["annotations"]["nginx.ingress.kubernetes.io/ssl-redirect"], "false")
            self.assertEqual(ingress["metadata"]["annotations"]["nginx.ingress.kubernetes.io/force-ssl-redirect"], "false")

    def test_client_variants_do_not_cross_load_gpu_or_models(self):
        for name, engine, count in (("cpu", "deepdoc", 1), ("vl", "paddleocr-vl", 3)):
            with self.subTest(name=name):
                target = self.root / name
                release.make_client(target, engine)
                doc = yaml.safe_load((target / "compose.yaml").read_text(encoding="utf-8"))
                services = doc["services"]
                active = [s for s in services.values() if not s.get("profiles")]
                self.assertEqual(len(active), count)
                self.assertEqual(services["ocr"]["command"], ["--personal-ocr", "--config", "/state/client.json"])
                self.assertNotIn("gpus", services["ocr"])
                self.assertNotIn("register", services)
                self.assertNotIn("certificates", services)
                self.assertNotIn("extra_hosts", services["ocr"])
                self.assertTrue(services["ocr"]["read_only"])
                self.assertTrue(services["ocr"]["volumes"][0]["read_only"])
                self.assertFalse(services["ocr"]["volumes"][0]["bind"]["create_host_path"])
                config = json.loads((target / "client.example.json").read_text(encoding="utf-8"))
                self.assertEqual(config["engine"], engine)
                self.assertEqual(config["server_url"], "https://ragflow.mits3.internal")
                self.assertNotIn("ca_file", config)
                self.assertEqual(config["api_key_file"], "api-key.txt")
                self.assertEqual(config["cpu_cores"], 12 if engine == "deepdoc" else 0)
                self.assertEqual(config["inference_concurrency"], 1)
                self.assertEqual(config["page_concurrency"], 2)
                self.assertNotIn("state", [p.name for p in target.iterdir()])
                self.assertTrue(all(s["pull_policy"] == "never" for s in services.values()))
                for service in services.values():
                    self.assertNotIn("ports", service)
                    if engine == "deepdoc":
                        self.assertEqual(service["cpus"], 12)
                        self.assertEqual(service["mem_limit"], "24g")
                    else:
                        self.assertNotIn("cpus", service)
                        self.assertNotIn("mem_limit", service)
                if engine == "paddleocr-vl":
                    self.assertIn("gpus", services["paddleocr-vl-vlm"])
                    self.assertNotIn("gpus", services["paddleocr-vl-api"])
                self.assertFalse(list(target.glob("*.ps1")))

    def test_client_engines_have_distinct_compose_project_names(self):
        projects, examples = set(), set()
        for engine in ("deepdoc", "paddleocr-vl"):
            target = self.root / engine
            release.make_client(target, engine)
            doc = yaml.safe_load((target / "compose.yaml").read_text(encoding="utf-8"))
            projects.add(doc["name"])
            example = (target / ".env.example").read_text(encoding="utf-8")
            examples.add(next(line for line in example.splitlines() if line.startswith("OCR_PROJECT_NAME=")))
        self.assertEqual(len(projects), 2)
        self.assertEqual(len(examples), 2)

    def test_personal_client_rejects_server_gpu_deepdoc_variant(self):
        with self.assertRaises(ValueError):
            release.make_client(self.root / "invalid", "deepdoc-gpu")

    def test_packaging_rejects_sources_without_current_artifact_review(self):
        with patch.object(release, "SOURCE", self.root):
            with self.assertRaisesRegex(RuntimeError, "validation is missing"):
                release.verify_artifacts()

    def test_packaging_rejects_stale_artifact_sources(self):
        review = {"schemaVersion": 1, "version": release.RELEASE["version"], "sourceSha256": {}}
        with patch.object(release, "load_artifact_review", return_value=review):
            with self.assertRaisesRegex(RuntimeError, "Sources changed"):
                release.verify_artifacts()

    def test_artifact_review_binds_image_identity_and_test_logs(self):
        source = {"source": "hash"}
        images = set(release.RELEASE["server"].values()) | set(release.RELEASE["client"].values())
        log = self.root / "passed.log"
        log.write_text("Test passed", encoding="utf-8")
        result = {"command": "test-command", "exitCode": 0, "log": str(log), "sha256": release.sha256(log)}
        review = {"schemaVersion": 1, "version": release.RELEASE["version"], "sourceSha256": source,
                  "imageIds": {image: "sha256:tested" for image in images},
                  "testResults": {name: dict(result) for name in
                                  ("go", "frontend-typecheck", "frontend-tests", "frontend-build", "image-smoke",
                                   "pdf-integration", "large-upload-integration", "personal-ocr-integration", "settings-propagation",
                                   "account-isolation", "restart-recovery", "shadow-reembedding")}}
        with (patch.object(release, "load_artifact_review", return_value=review),
              patch.object(release, "source_inventory", return_value=source),
              patch.object(release, "verify_server_sources"),
              patch.object(release, "run", return_value='[{"Id":"sha256:tested"}]')):
            self.assertEqual(release.verify_artifacts(), review)
            shadow = review["testResults"].pop("shadow-reembedding")
            with self.assertRaisesRegex(RuntimeError, "missing required test"):
                release.verify_artifacts()
            review["testResults"]["shadow-reembedding"] = shadow
            log.write_text("Changed evidence", encoding="utf-8")
            with self.assertRaisesRegex(RuntimeError, "validation evidence"):
                release.verify_artifacts()
            log.write_text("Test passed", encoding="utf-8")
            review["testResults"]["go"]["exitCode"] = 1
            with self.assertRaisesRegex(RuntimeError, "validation evidence"):
                release.verify_artifacts()
            review["testResults"]["go"]["exitCode"] = 0
            review["imageIds"][next(iter(images))] = "sha256:changed"
            with self.assertRaisesRegex(RuntimeError, "Image changed"):
                release.verify_artifacts()

    def test_server_runtime_files_must_match_binary_ui_and_provider_catalog(self):
        files = {"/ragflow/bin/ragflow_server": "binary", "/ragflow/web/dist/index.html": "ui",
                 "/ragflow/conf/models/paddleocr_local.json": "catalog",
                 "/ragflow/internal/rag/res/ner.json": "ner", "/ragflow/internal/rag/res/synonym.json": "synonym"}
        review = {"serverFilesSha256": files, "binarySha256": "binary"}
        output = "\n".join(f"{digest}  {name}" for name, digest in files.items())
        with patch.object(release, "run", return_value=output):
            release.verify_server_sources(review)
        with patch.object(release, "run", return_value=output.replace("catalog", "old-catalog")):
            with self.assertRaisesRegex(RuntimeError, "provider catalogs"):
                release.verify_server_sources(review)
        del files["/ragflow/conf/models/paddleocr_local.json"]
        with self.assertRaisesRegex(RuntimeError, "incomplete"):
            release.verify_server_sources(review)

    def test_server_file_verification_batches_large_ui_inventory(self):
        files = {"/ragflow/bin/ragflow_server": "binary", "/ragflow/web/dist/index.html": "ui",
                 "/ragflow/conf/models/paddleocr_local.json": "catalog",
                 "/ragflow/internal/rag/res/ner.json": "ner", "/ragflow/internal/rag/res/synonym.json": "synonym"}
        files.update({f"/ragflow/web/dist/chunk/{index}.js": str(index) for index in range(205)})
        batches = []
        def execute(*args, **_kwargs):
            if args[6] != "sha256sum":
                return ""
            names = args[8:]
            batches.append(names)
            return "\n".join(f"{files[name]}  {name}" for name in names)
        with patch.object(release, "run", side_effect=execute):
            release.verify_server_sources({"serverFilesSha256": files, "binarySha256": "binary"})
        self.assertEqual(len(batches), 3)
        self.assertTrue(all(len(batch) <= 100 for batch in batches))

    def test_ingress_and_effective_web_config_preserve_ocr_routes_and_uploads(self):
        target = self.root / "server"
        release.make_server(target)
        ingresses = list(yaml.safe_load_all((target / "access/ingress.yaml").read_text(encoding="utf-8")))
        for ingress in ingresses:
            annotations = ingress["metadata"]["annotations"]
            for name, expected in (("proxy-body-size", "0"), ("proxy-buffering", "off"),
                                   ("proxy-request-buffering", "off"), ("proxy-read-timeout", "3600"),
                                   ("proxy-send-timeout", "3600")):
                self.assertEqual(annotations["nginx.ingress.kubernetes.io/" + name], expected)
        docs = list(yaml.safe_load_all((target / "ragflow.yaml").read_text(encoding="utf-8")))
        config = next(d for d in docs if d["kind"] == "ConfigMap")
        nginx = config["data"]["nginx.conf"]
        self.assertIn("location ^~ /v1/client_ocr/", nginx)
        self.assertIn("location /api/", nginx)
        self.assertIn("location /v1/", nginx)
        self.assertIn("client_max_body_size 0;", nginx)
        self.assertNotIn("127.0.0.1:9380", nginx)
        self.assertNotIn("localhost:9380", nginx)
        self.assertEqual(nginx.count("proxy_pass http://ragflow_api;"), 3)
        self.assertEqual(nginx.count("proxy_request_buffering off;"), 3)
        self.assertEqual(nginx.count("proxy_buffering off;"), 3)
        self.assertEqual(nginx.count("proxy_send_timeout 3600s;"), 3)
        self.assertEqual(nginx.count("proxy_read_timeout 3600s;"), 3)
        self.assertIn("server lig-ragflow-api.lig-ragflow.svc.cluster.local:9380 resolve;", nginx)
        self.assertIn("resolver kube-dns.kube-system.svc.cluster.local valid=10s ipv6=off;", nginx)
        self.assertIn("zone ragflow_api 64k;", nginx)
        web = next(d for d in docs if d["kind"] == "Deployment" and d["metadata"]["name"] == "lig-ragflow-web")
        pod = web["spec"]["template"]["spec"]
        command = pod["containers"][0]
        self.assertEqual(command["command"], ["nginx"])
        self.assertEqual(command["args"], ["-c", "/etc/nginx/lig.conf", "-g", "daemon off;"])
        self.assertEqual(command["volumeMounts"][0]["mountPath"], "/etc/nginx/lig.conf")
        self.assertEqual(pod["volumes"][0]["configMap"]["name"], config["metadata"]["name"])

    def test_company_ingress_preserves_nginx_edge_tls_and_namespace_scope(self):
        target = self.root / "server"
        release.make_server(target)
        docs = list(yaml.safe_load_all((target / "access/ingress-company.yaml").read_text(encoding="utf-8")))
        self.assertEqual(len(docs), 2)
        for ingress, component, host in zip(docs, ("web", "mcp"),
                                           ("ragflow.mits3.internal", "ragflow-mcp.mits3.internal")):
            self.assertEqual(ingress["kind"], "Ingress")
            self.assertEqual(ingress["metadata"]["namespace"], "lig-ragflow")
            self.assertEqual(ingress["metadata"]["name"], f"lig-ragflow-{component}-edge")
            self.assertEqual(ingress["spec"]["ingressClassName"], "nginx")
            self.assertEqual(ingress["spec"]["tls"], [{"hosts": [host], "secretName": "internal-wildcard-tls"}])
            self.assertEqual(ingress["spec"]["rules"][0]["host"], host)
            backend = ingress["spec"]["rules"][0]["http"]["paths"][0]["backend"]["service"]
            self.assertEqual(backend["name"], f"lig-ragflow-{component}")
            for key, value in (("proxy-body-size", "0"), ("proxy-request-buffering", "off"),
                               ("proxy-buffering", "off"), ("proxy-read-timeout", "3600"),
                               ("proxy-send-timeout", "3600")):
                self.assertEqual(ingress["metadata"]["annotations"]["nginx.ingress.kubernetes.io/" + key], value)

    def test_image_archive_tags_and_corruption(self):
        archive = self.root / "images.tar.gz"
        with tarfile.open(archive, "w:gz") as output:
            data = json.dumps([{"RepoTags": ["test/image:v1"]}]).encode()
            entry = tarfile.TarInfo("manifest.json")
            entry.size = len(data)
            output.addfile(entry, io.BytesIO(data))
        release.verify_archive(archive, ["test/image:v1"])
        with self.assertRaises(RuntimeError):
            release.verify_archive(archive, ["wrong/image:v1"])
        corrupted = bytearray(archive.read_bytes())
        corrupted[-8] ^= 1
        archive.write_bytes(corrupted)
        with self.assertRaises((gzip.BadGzipFile, EOFError, tarfile.TarError)):
            release.verify_archive(archive, ["test/image:v1"])

    def test_source_checkout_cannot_be_used_as_output(self):
        with self.assertRaises(ValueError):
            release.package(release.ROOT)
        with self.assertRaises(ValueError):
            release.package(release.ROOT / "new-artifacts")

    def test_saved_image_identity_is_verified_not_just_mutable_tag(self):
        path = self.root / "image.tar.gz"
        config = b'{"architecture":"amd64","rootfs":{"type":"layers","diff_ids":[]}}'
        digest = hashlib.sha256(config).hexdigest()
        with tarfile.open(path, "w:gz") as archive:
            for name, content in ((digest + ".json", config), ("manifest.json", json.dumps([
                {"RepoTags": ["test:v1"], "Config": digest + ".json"}]).encode())):
                item = tarfile.TarInfo(name)
                item.size = len(content)
                archive.addfile(item, io.BytesIO(content))
        release.verify_archive(path, ["test:v1"], {"test:v1": "sha256:" + digest})
        with self.assertRaises(RuntimeError):
            release.verify_archive(path, ["test:v1"], {"test:v1": "sha256:wrong"})

    def test_complete_release_cannot_be_resumed_or_overwritten(self):
        (self.root / "manifest.json").write_text("{}", encoding="utf-8")
        with self.assertRaises(ValueError):
            release.package(self.root, resume=True)

    def test_component_metadata_is_independent_and_has_no_self_hash(self):
        folder = self.root / "clients/cpu"
        folder.mkdir(parents=True)
        manifest = {"imageIds": {"test:v1": "sha256:test"}, "files": {
            "clients/cpu/compose.yaml": {"sha256": "test", "bytes": 1},
            "server/other": {"sha256": "other", "bytes": 2},
        }}
        for _ in range(2):
            release.write_manifests(self.root, manifest, {"clients/cpu": ["test:v1"]})
            local = json.loads((folder / "manifest.json").read_text(encoding="utf-8"))
            self.assertEqual(set(local["files"]), {"compose.yaml"})
            self.assertEqual(local["imageIds"], {"test:v1": "sha256:test"})
            self.assertNotIn("server/other", local["files"])


if __name__ == "__main__":
    unittest.main()
