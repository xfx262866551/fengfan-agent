"""Unit tests for fail-closed MCP_ALLOWED_UPLOAD_DIRS enforcement (PROD-P1-14)."""

from __future__ import annotations

import os
from pathlib import Path
import sys
import tempfile
import unittest

MCP_SERVER_DIR = Path(__file__).resolve().parents[1]
if str(MCP_SERVER_DIR) not in sys.path:
    sys.path.insert(0, str(MCP_SERVER_DIR))

from upload_paths import (  # noqa: E402
    clear_active_transport,
    resolve_upload_file_path,
    set_active_transport,
)

EXPECTED_DISABLED_MSG = (
    "local file upload is disabled: configure MCP_ALLOWED_UPLOAD_DIRS to enable create_knowledge_from_file"
)


class UploadPathsFailClosedTests(unittest.TestCase):
    def setUp(self) -> None:
        self._old_cwd = os.getcwd()
        self._old_transport = os.environ.get("MCP_TRANSPORT")
        self._old_roots = os.environ.get("MCP_ALLOWED_UPLOAD_DIRS")
        os.environ.pop("MCP_TRANSPORT", None)
        os.environ.pop("MCP_ALLOWED_UPLOAD_DIRS", None)

    def tearDown(self) -> None:
        clear_active_transport()
        os.chdir(self._old_cwd)
        if self._old_transport is None:
            os.environ.pop("MCP_TRANSPORT", None)
        else:
            os.environ["MCP_TRANSPORT"] = self._old_transport
        if self._old_roots is None:
            os.environ.pop("MCP_ALLOWED_UPLOAD_DIRS", None)
        else:
            os.environ["MCP_ALLOWED_UPLOAD_DIRS"] = self._old_roots

    def test_unset_or_empty_allowed_dirs_fails_closed_even_inside_cwd(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            os.chdir(tmp)
            try:
                candidate = os.path.join(tmp, "note.txt")
                with open(candidate, "w", encoding="utf-8") as handle:
                    handle.write("secret-in-cwd")

                for transport in ("stdio", "http", "sse"):
                    set_active_transport(transport)
                    for raw_env in (None, "", "   ", " , , "):
                        if raw_env is None:
                            os.environ.pop("MCP_ALLOWED_UPLOAD_DIRS", None)
                        else:
                            os.environ["MCP_ALLOWED_UPLOAD_DIRS"] = raw_env
                        with self.assertRaises(ValueError) as ctx:
                            resolve_upload_file_path(candidate)
                        self.assertEqual(str(ctx.exception), EXPECTED_DISABLED_MSG)
            finally:
                os.chdir(self._old_cwd)

    def test_explicit_allowed_roots_permit_in_root_and_reject_outside(self) -> None:
        with tempfile.TemporaryDirectory() as allowed_dir, tempfile.TemporaryDirectory() as outside_dir:
            os.environ["MCP_ALLOWED_UPLOAD_DIRS"] = allowed_dir
            in_root = os.path.join(allowed_dir, "doc.md")
            with open(in_root, "w", encoding="utf-8") as handle:
                handle.write("ok")
            out_root = os.path.join(outside_dir, "secret.txt")
            with open(out_root, "w", encoding="utf-8") as handle:
                handle.write("denied")

            self.assertEqual(resolve_upload_file_path(in_root), os.path.realpath(in_root))

            with self.assertRaises(ValueError) as ctx:
                resolve_upload_file_path(out_root)
            self.assertIn("outside allowed upload directories", str(ctx.exception))


if __name__ == "__main__":
    unittest.main()
