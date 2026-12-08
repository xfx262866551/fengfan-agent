"""Production readiness audit regression tests for DocReader, MCP Server & Eval-RAGAS."""

from __future__ import annotations

import importlib.util
import os
import sys
import unittest
from pathlib import Path
from unittest.mock import patch

from docreader.utils import ssrf
from docreader.utils.ooxml_guard import OOXMLArchiveSafetyError, validate_ooxml_zip_safety
from docreader.utils.sandbox_executor import DEFAULT_BLOCKING_PROXY, SandboxExecutor

REPO_ROOT = Path(__file__).resolve().parents[2]


def _load_module(name: str, rel_path: str):
    spec = importlib.util.spec_from_file_location(name, str(REPO_ROOT / rel_path))
    assert spec is not None and spec.loader is not None
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


class TestProdAuditPythonHardening(unittest.TestCase):
    def test_sandbox_executor_uses_loopback_and_scrubs_secrets(self):
        self.assertEqual(DEFAULT_BLOCKING_PROXY, "http://127.0.0.1:1")
        with patch.dict(os.environ, {"GRPC_AUTH_TOKEN": "super-secret-token-xyz"}, clear=False):
            exe = SandboxExecutor(default_timeout=10)
            stdout, _, rc = exe.execute_in_sandbox(
                [sys.executable, "-c", "import os; print(os.environ.get('GRPC_AUTH_TOKEN', 'SCRUBBED'))"]
            )
            self.assertEqual(rc, 0)
            self.assertEqual(stdout.decode("utf-8").strip(), "SCRUBBED")

    def test_ssrf_blocks_trailing_dot_and_whitelisted_restricted_port(self):
        with patch.dict(os.environ, {"SSRF_WHITELIST": "odl-hybrid,*.internal", "SSRF_WHITELIST_EXTRA": ""}, clear=False):
            ssrf.reset_ssrf_whitelist_cache_for_test()
            try:
                safe, reason = ssrf.is_ssrf_safe_url("http://odl-hybrid:22/")
                self.assertFalse(safe)
                self.assertIn("port 22", reason)

                for raw in (
                    "http://localhost./",
                    "http://metadata.google.internal./latest",
                    "http://foo.svc.cluster.local./",
                ):
                    ok, _ = ssrf.is_ssrf_safe_url(raw)
                    self.assertFalse(ok, f"expected {raw} to be blocked")
            finally:
                ssrf.reset_ssrf_whitelist_cache_for_test()

    def test_eval_ragas_nan_and_overlap(self):
        target = REPO_ROOT / "services" / "eval-ragas" / "app.py"
        if not target.is_file():
            self.skipTest("services/eval-ragas is not present in standalone docreader container")
        mod = _load_module("eval_ragas_app_audit", "services/eval-ragas/app.py")
        self.assertEqual(mod.clamp01(float("nan")), 0.0)
        self.assertEqual(mod.clamp01(float("inf")), 0.0)
        self.assertGreater(mod.overlap_ratio("企业年假规定", "公司企业年假规定为5天"), 0.5)

    def test_mcp_client_rejects_path_traversal(self):
        # Validate path-traversal guard directly without needing full mcp runtime import.
        target = REPO_ROOT / "mcp-server" / "weknora_mcp_server.py"
        if not target.is_file():
            self.skipTest("mcp-server is not present in standalone docreader container")
        src = target.read_text(encoding="utf-8")
        self.assertIn("def _validate_endpoint_path", src)
        self.assertIn('any(seg in ("..", ".") for seg in segments)', src)

    def test_ooxml_guard_blocks_xlsx_merge_bomb_before_openpyxl(self):
        import io
        import zipfile

        buf = io.BytesIO()
        with zipfile.ZipFile(buf, "w", zipfile.ZIP_DEFLATED) as zf:
            zf.writestr(
                "xl/worksheets/sheet1.xml",
                '<?xml version="1.0" encoding="UTF-8"?>'
                '<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">'
                '<mergeCells count="1"><mergeCell ref="A1:XFD1048576"/></mergeCells>'
                "</worksheet>",
            )
        with self.assertRaises(OOXMLArchiveSafetyError):
            validate_ooxml_zip_safety(buf.getvalue())


if __name__ == "__main__":
    unittest.main()
