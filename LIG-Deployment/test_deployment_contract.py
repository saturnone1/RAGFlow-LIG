import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

FAKE_KUBECTL = '''import os, sys
args = sys.argv[1:]
with open(os.environ["FAKE_KUBECTL_LOG"], "a") as log:
    log.write(" ".join(args) + "\\n")
if "get" in args and "secret" in args:
    mode = os.environ["FAKE_SECRET_GET"]
    if mode == "notfound":
        sys.stderr.write('Error from server (NotFound): secrets "lig-ragflow-secrets" not found\\n')
        sys.exit(1)
    if mode == "forbidden":
        sys.stderr.write('Error from server (Forbidden): secrets is forbidden\\n')
        sys.exit(1)
    sys.stdout.write("c2VjcmV0")
if "create" in args and "-f" in args:
    sys.stdin.read()
'''


class DeploymentContractTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.repository = Path(__file__).resolve().parents[1]
        cls.compose = (cls.repository / "LIG-Deployment/docker-compose.lig.yml").read_text(encoding="utf-8")
        cls.launcher = (cls.repository / "LIG-Deployment/lig-ragflow.ps1").read_text(encoding="utf-8-sig")
        cls.airgap_export = (cls.repository / "LIG-Deployment/airgap-export.ps1").read_text(encoding="utf-8-sig")
        cls.airgap_import = (cls.repository / "LIG-Deployment/airgap-import.ps1").read_text(encoding="utf-8-sig")

    def test_server_uses_the_official_go_entrypoint(self) -> None:
        for forbidden in ("/ragflow/.venv", "lig_runtime", "--migrate-only", "--enable-adminserver", "--disable-taskexecutor", "ragflow-worker-cpu"):
            self.assertNotIn(forbidden, self.compose)
            self.assertNotIn(forbidden, self.launcher)
        self.assertNotIn("entrypoint:", self.compose)

    def test_document_password_key_is_optional_and_vl_ocr_is_wired(self) -> None:
        self.assertIn("DOCUMENT_PASSWORD_KEY: ${DOCUMENT_PASSWORD_KEY:-}", self.compose)
        self.assertIn("LIG_DOCUMENT_PASSWORD_KEY: ${LIG_DOCUMENT_PASSWORD_KEY:-}", self.compose)
        self.assertNotIn("DOCUMENT_PASSWORD_KEY=$(New-RandomSecret)", self.launcher)
        self.assertNotIn("LIG_DOCUMENT_PASSWORD_KEY=$(New-RandomSecret)", self.launcher)
        self.assertIn("PADDLEOCR_VL_BASE_URL: http://paddleocr-vl:8080", self.compose)
        self.assertIn("PADDLEOCR_VL_ACCESS_TOKEN: ${PADDLEOCR_VL_INTERNAL_TOKEN:-}", self.compose)

    def test_database_migration_is_a_one_shot_dependency(self) -> None:
        self.assertIn("ragflow-migrate:", self.compose)
        self.assertIn('command: ["--migrate"]', self.compose)
        self.assertIn("ragflow-migrate:\n        condition: service_completed_successfully", self.compose)

    def test_upstream_environment_file_is_tracked(self) -> None:
        upstream_env = self.repository / "RAGFlow/docker/.env"
        self.assertTrue(upstream_env.is_file())
        self.assertIn("RAGFLOW_IMAGE=infiniflow/ragflow:v1.1.0", upstream_env.read_text(encoding="utf-8"))

    def test_start_preserves_optional_profiles(self) -> None:
        start_block = self.launcher.split('    "start" {', 1)[1].split('    "paddleocr-start" {', 1)[0]
        self.assertNotIn("--remove-orphans", start_block)
        self.assertIn('Invoke-Compose @("up", "-d")', start_block)

    def test_management_mcp_does_not_hold_a_shared_ragflow_token(self) -> None:
        management = self.compose.split("  ragflow-mcp-lig:", 1)[1].split("  infinity:", 1)[0]
        self.assertNotIn("RAGFLOW_API_KEY:", management)
        self.assertNotIn("LIG_MCP_API_KEY:", management)

    def test_official_mcp_is_enabled_in_host_mode_on_an_internal_binding(self) -> None:
        server = self.compose.split("  ragflow-cpu:", 1)[1].split("  paddleocr-cpu:", 1)[0]
        for setting in ('RAGFLOW_MCP_ENABLED: "true"', "RAGFLOW_MCP_LAUNCH_MODE: host", 'RAGFLOW_MCP_PORT: "9382"'):
            self.assertIn(setting, server)
        self.assertNotIn("RAGFLOW_MCP_HOST_API_KEY", self.compose)
        self.assertIn("${RAGFLOW_MCP_OFFICIAL_PORT:-127.0.0.1:42303}:9382", server)

    def test_web_port_forwards_lig_v1_routes_to_the_api(self) -> None:
        for path in ("RAGFlow/docker/nginx/ragflow.conf", "LIG-Deployment/nginx/ragflow.https.conf"):
            conf = (self.repository / path).read_bytes().decode("latin-1")
            block = conf.split("location ^~ /v1/ {", 1)[1].split("}", 1)[0]
            self.assertIn("proxy_pass http://127.0.0.1:9380;", block, path)
            self.assertIn("include proxy.conf;", block, path)
        self.assertIn("client_max_body_size 1024M;", (self.repository / "RAGFlow/docker/nginx/nginx.conf").read_text(encoding="utf-8"))
        proxy = (self.repository / "RAGFlow/docker/nginx/proxy.conf").read_text(encoding="utf-8")
        self.assertIn("proxy_read_timeout 3600s;", proxy)
        self.assertIn("v1/client_ocr/policy", self.launcher)
        self.assertIn("WebV1Proxy", self.launcher)

    def test_first_administrator_password_is_per_install_and_never_the_public_default(self) -> None:
        upstream_env = (self.repository / "RAGFlow/docker/.env").read_text(encoding="utf-8")
        self.assertRegex(upstream_env, r"(?m)^ADMIN_DEFAULT_PASSWORD=$")
        self.assertIn("DEFAULT_SUPERUSER_PASSWORD: ${DEFAULT_SUPERUSER_PASSWORD:?", self.compose)
        self.assertIn('DEFAULT_SUPERUSER_PASSWORD=$(New-RandomSecret)', self.launcher)
        self.assertIn('$superuserPassword -eq "admin"', self.launcher)

    def test_kubernetes_secret_keeps_the_first_administrator_password(self) -> None:
        script = (self.repository / "LIG-Kubernetes/New-LigRagFlowSecret.ps1").read_text(encoding="utf-8-sig")
        example = (self.repository / "LIG-Kubernetes/secret.example.yaml").read_text(encoding="utf-8")
        self.assertIn("DEFAULT_SUPERUSER_PASSWORD = New-RandomValue", script)
        self.assertIn("DEFAULT_SUPERUSER_PASSWORD", example)
        # An existing Secret is patched, never regenerated.
        self.assertIn("patch secret", script)
        pod = (self.repository / "LIG-Kubernetes/templates/ragflow.yaml").read_text(encoding="utf-8")
        self.assertIn('secretRef: { name: {{ include "lig-ragflow.secret" . }} }', pod.split("containers:", 1)[1])

    def _run_secret_script(self, secret_get: str) -> tuple[int, str]:
        pwsh = shutil.which("pwsh")
        if pwsh is None:
            self.skipTest("pwsh is not installed")
        script = self.repository / "LIG-Kubernetes/New-LigRagFlowSecret.ps1"
        with tempfile.TemporaryDirectory() as tmp:
            bin_dir = Path(tmp)
            (bin_dir / "fake_kubectl.py").write_text(FAKE_KUBECTL, encoding="utf-8")
            fake = f'"{sys.executable}" "{bin_dir / "fake_kubectl.py"}"'
            if os.name == "nt":
                (bin_dir / "kubectl.cmd").write_text(f"@{fake} %*\r\n", encoding="utf-8")
            else:
                wrapper = bin_dir / "kubectl"
                wrapper.write_text(f"#!/bin/sh\nexec {fake} \"$@\"\n", encoding="utf-8")
                wrapper.chmod(0o755)
            log = bin_dir / "calls.log"
            env = dict(os.environ, PATH=str(bin_dir) + os.pathsep + os.environ["PATH"],
                       FAKE_KUBECTL_LOG=str(log), FAKE_SECRET_GET=secret_get)
            result = subprocess.run([pwsh, "-NoProfile", "-NonInteractive", "-File", str(script)],
                                    env=env, capture_output=True, text=True, timeout=120)
            return result.returncode, log.read_text(encoding="utf-8") if log.exists() else ""

    def test_kubernetes_secret_is_created_only_when_not_found(self) -> None:
        code, calls = self._run_secret_script("notfound")
        self.assertEqual(code, 0)
        self.assertIn("create -f -", calls)
        self.assertNotIn("apply", calls)

    def test_kubernetes_secret_lookup_failure_never_creates_a_new_secret(self) -> None:
        code, calls = self._run_secret_script("forbidden")
        self.assertNotEqual(code, 0)
        self.assertNotIn("create -f -", calls)
        self.assertNotIn("apply", calls)

    def test_kubernetes_secret_existing_secret_is_left_alone(self) -> None:
        code, calls = self._run_secret_script("exists")
        self.assertEqual(code, 0)
        self.assertNotIn("create -f -", calls)
        self.assertNotIn("apply", calls)

    def test_recovery_test_is_explicit(self) -> None:
        self.assertIn('"recovery-test" { Invoke-RecoveryTest }', self.launcher)
        self.assertIn('Invoke-Docker @("restart", $server)', self.launcher)
        self.assertIn('Invoke-Docker @("restart", $infinity)', self.launcher)

    def test_airgap_base_archive_excludes_embedding_and_ocr_images(self) -> None:
        base_images = self.airgap_export.split("$images = @(", 1)[1].split(")", 1)[0]
        self.assertNotIn("qwen3-embedding", base_images)
        self.assertNotIn("paddleocr-ko", base_images)
        self.assertNotIn("paddleocr-vl", base_images)
        for image in ("apache/kvrocks:2.16.0", "nats:2.14.2", "pgsty/silo:", "infinity:v0.7.5"):
            self.assertIn(image, base_images)
        self.assertNotIn("valkey", base_images)
        self.assertIn("[switch]$IncludeEmbedding", self.airgap_export)
        self.assertIn("[switch]$IncludePaddleOcr", self.airgap_export)
        self.assertIn("[switch]$IncludePaddleOcrVl", self.airgap_export)
        self.assertIn('"lig-paddleocr-images-v1.1.0-lig.1.tar.gz"', self.airgap_export)

    def test_airgap_bundle_carries_the_files_the_compose_mounts(self) -> None:
        for name in ("entrypoint.sh", "kvrocks-entrypoint.sh", "nginx\\ragflow.conf", "service_conf.yaml.template", ".env"):
            self.assertIn(name, self.airgap_export)
        self.assertIn("LIG-Deployment\\nginx\\ragflow.https.conf", self.airgap_export)

    def test_company_bundle_defaults_are_explicit_and_do_not_change_source_env(self) -> None:
        self.assertIn("[switch]$Company", self.airgap_export)
        self.assertIn("companyDeployment = [bool]$Company", self.airgap_export)
        self.assertIn("LIG_CLIENT_OCR_ONLY=true", self.airgap_export)
        self.assertIn("clientOcrOnly: true", self.airgap_export)
        self.assertIn("LIG_REMOTE_MODELS_ONLY=true", self.airgap_export)
        source_env = (self.repository / "LIG-Deployment/.env.lig").read_text(encoding="utf-8")
        self.assertNotIn("LIG_CLIENT_OCR_ONLY=true", source_env)

    def test_airgap_import_uses_current_format_without_requiring_ocr(self) -> None:
        self.assertIn("bundleFormat = 13", self.airgap_export)
        self.assertIn("$manifest.bundleFormat -ne 13", self.airgap_import)
        required_images = self.airgap_import.split("foreach ($requiredImage in", 1)[1].split(") {", 1)[0]
        self.assertIn("$manifest.uiImage", required_images)
        self.assertIn("$manifest.mcpImage", required_images)
        self.assertNotIn("$manifest.ocrImage", required_images)


    def test_document_upload_size_limit_is_disabled_in_lig_configs(self) -> None:
        env_lig = (self.repository / "LIG-Deployment/.env.lig").read_text(encoding="utf-8")
        k8s_cfg = (self.repository / "LIG-Kubernetes/templates/config.yaml").read_text(encoding="utf-8")
        for key in ("MAX_CONTENT_LENGTH=0", "MAX_MULTIPART_CONTENT_LENGTH=0", "MAX_DOCUMENT_UPLOAD_SIZE=0"):
            self.assertIn(key, env_lig)
        for key in ('MAX_CONTENT_LENGTH: "0"', 'MAX_MULTIPART_CONTENT_LENGTH: "0"', 'MAX_DOCUMENT_UPLOAD_SIZE: "0"'):
            self.assertIn(key, k8s_cfg)
        self.assertIn("client_max_body_size 0;", (self.repository / "LIG-Release/nginx.conf").read_text(encoding="utf-8"))


if __name__ == "__main__":
    unittest.main()
