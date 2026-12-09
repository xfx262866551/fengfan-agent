"""Unit tests for scripts/supply-chain-manifest.py (P3-02 / ADR-0001)."""

from __future__ import annotations

import importlib.util
import json
import shutil
import tempfile
import unittest
from pathlib import Path

SCRIPT_PATH = Path(__file__).resolve().parent / "supply-chain-manifest.py"
REPO_ROOT = Path(__file__).resolve().parents[1]

_SPEC = importlib.util.spec_from_file_location("supply_chain_manifest", SCRIPT_PATH)
assert _SPEC is not None and _SPEC.loader is not None
SCM = importlib.util.module_from_spec(_SPEC)
_SPEC.loader.exec_module(SCM)


class TestSupplyChainManifest(unittest.TestCase):
    def _stage_tracked_repo(self, tmp_root: Path) -> Path:
        for rel in SCM.TRACKED_FILES:
            src = REPO_ROOT / rel
            dst = tmp_root / rel
            dst.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(src, dst)
        return tmp_root

    def test_live_repo_manifest_verifies_cleanly(self):
        errors = SCM.verify_manifest(REPO_ROOT, REPO_ROOT / "supply-chain-checksums.json")
        self.assertEqual([], errors)

    def test_detects_checksum_drift_and_lf_bytes_tampering(self):
        with tempfile.TemporaryDirectory() as td:
            root = self._stage_tracked_repo(Path(td))
            manifest_path = root / "supply-chain-checksums.json"
            self.assertEqual(0, SCM.main(["--generate", "--repo-root", str(root), "--manifest", str(manifest_path)]))
            self.assertEqual([], SCM.verify_manifest(root, manifest_path))

            # Tamper with a tracked file -> checksum + lf_bytes fail
            go_mod = root / "go.mod"
            go_mod.write_bytes(go_mod.read_bytes() + b"\n// tampered\n")
            errors = SCM.verify_manifest(root, manifest_path)
            self.assertTrue(any("checksum drift for go.mod" in e for e in errors), errors)
            self.assertTrue(any("lf_bytes mismatch for go.mod" in e for e in errors), errors)

    def test_rejects_malformed_null_manifest_entry(self):
        with tempfile.TemporaryDirectory() as td:
            root = self._stage_tracked_repo(Path(td))
            manifest_path = root / "supply-chain-checksums.json"
            self.assertEqual(0, SCM.main(["--generate", "--repo-root", str(root), "--manifest", str(manifest_path)]))

            data = json.loads(manifest_path.read_text(encoding="utf-8"))
            data["files"]["go.mod"] = None
            manifest_path.write_text(json.dumps(data), encoding="utf-8")

            errors = SCM.verify_manifest(root, manifest_path)
            self.assertTrue(any("go.mod must be a JSON object" in e for e in errors), errors)

    def test_rejects_floating_latest_and_mirror_drift(self):
        with tempfile.TemporaryDirectory() as td:
            root = self._stage_tracked_repo(Path(td))
            manifest_path = root / "supply-chain-checksums.json"

            # Inject floating :latest into Dockerfile.docreader
            df = root / "docker/Dockerfile.docreader"
            df.write_text('ARG PYTHON_IMAGE="python:latest"\n' + df.read_text(encoding="utf-8"), encoding="utf-8")
            # Break mirror sync
            mirror = root / SCM.MIRROR_VECTORS
            mirror.write_bytes(mirror.read_bytes() + b"\n")

            self.assertEqual(1, SCM.main(["--generate", "--repo-root", str(root), "--manifest", str(manifest_path)]))
            self.assertFalse(manifest_path.exists(), "policy failure must not write a manifest")
            policy_errors = SCM.check_supply_chain_policies(root)
            self.assertTrue(any("floating :latest" in e for e in policy_errors), policy_errors)
            self.assertTrue(any("mirror mismatch" in e for e in policy_errors), policy_errors)


class TestPolicyIgnoresComments(unittest.TestCase):
    def test_commented_locked_install_does_not_satisfy_policy(self):
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            for rel in SCM.TRACKED_FILES:
                dst = root / rel
                dst.parent.mkdir(parents=True, exist_ok=True)
                shutil.copy2(REPO_ROOT / rel, dst)
            df = root / "docker/Dockerfile.docreader"
            text = df.read_text(encoding="utf-8").replace("uv sync --locked", "uv sync")
            df.write_text("# uv sync --locked\n" + text, encoding="utf-8")
            errors = SCM.check_supply_chain_policies(root)
            self.assertTrue(any("uv sync --locked" in e for e in errors), errors)


if __name__ == "__main__":
    unittest.main()
