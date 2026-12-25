import importlib.util
import json
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[2]
SPEC = importlib.util.spec_from_file_location("runtime_patch_builder", ROOT / "LIG-Runtime/apply-runtime-patches.py")
BUILDER = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(BUILDER)
MANIFEST = json.loads((ROOT / "LIG-Runtime/patches/manifest.json").read_text(encoding="utf-8"))


class RuntimePatchContractTests(unittest.TestCase):
    def prepare_source(self, directory):
        root = Path(directory)
        for relative in MANIFEST["files"]:
            target = root / relative
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes((ROOT / "RAGFlow" / relative).read_bytes())
        return root

    def test_pinned_upstream_applies_and_compiles_every_runtime_patch(self):
        with tempfile.TemporaryDirectory() as directory:
            root = self.prepare_source(directory)
            BUILDER.apply(root)
            dataset = (root / "api/apps/services/dataset_api_service.py").read_text(encoding="utf-8")
            self.assertIn("with DB.atomic():", dataset)
            self.assertIn("preserve_document_password_state(document.parser_config", dataset)
            tenant = (root / "api/apps/restful_apis/tenant_api.py").read_text(encoding="utf-8")
            self.assertNotIn("send_invite_email", tenant)
            self.assertIn("Registered active user not found.", tenant)
            self.assertIn('current_user.id != tenant_id', tenant)

    def test_drift_fails_before_any_file_is_modified(self):
        with tempfile.TemporaryDirectory() as directory:
            root = self.prepare_source(directory)
            relative = list(MANIFEST["files"])[-1]
            target = root / relative
            target.write_bytes(target.read_bytes() + b"# unexpected drift\n")
            snapshot = {name: (root / name).read_bytes() for name in MANIFEST["files"]}
            with self.assertRaisesRegex(ValueError, "Unsupported RAGFlow"):
                BUILDER.apply(root)
            self.assertEqual(snapshot, {name: (root / name).read_bytes() for name in MANIFEST["files"]})

    def test_windows_line_endings_are_normalized(self):
        with tempfile.TemporaryDirectory() as directory:
            root = self.prepare_source(directory)
            for relative in MANIFEST["files"]:
                target = root / relative
                target.write_bytes(target.read_bytes().replace(b"\r\n", b"\n").replace(b"\n", b"\r\n"))
            BUILDER.apply(root)


if __name__ == "__main__":
    unittest.main()
