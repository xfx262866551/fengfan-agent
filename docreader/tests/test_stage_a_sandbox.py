"""Stage A (Task 211 / A117) unit tests for docreader SandboxExecutor & LibreOffice converters."""

from __future__ import annotations

import os
import sys
import unittest
from unittest.mock import patch

from docreader.parser import excel_convert, ppt_convert
from docreader.parser.doc_parser import SandboxExecutor as ReExportedSandboxExecutor
from docreader.utils.sandbox_executor import DEFAULT_BLOCKING_PROXY, SandboxExecutor


class TestStageASandboxExecutor(unittest.TestCase):
    def test_reexport_and_blocking_proxy_clears_no_proxy(self):
        self.assertIs(ReExportedSandboxExecutor, SandboxExecutor)
        with patch.dict(
            os.environ,
            {
                "NO_PROXY": "localhost,127.0.0.1,postgres,redis,minio",
                "no_proxy": "localhost,127.0.0.1",
            },
            clear=False,
        ):
            exe = SandboxExecutor(proxy=None, default_timeout=10)
            self.assertEqual(exe.proxy, DEFAULT_BLOCKING_PROXY)
            stdout, _, rc = exe.execute_in_sandbox(
                [
                    sys.executable,
                    "-c",
                    "import os; print(os.environ.get('http_proxy',''), repr(os.environ.get('NO_PROXY','')), repr(os.environ.get('no_proxy','')))",
                ]
            )
            self.assertEqual(rc, 0)
            out = stdout.decode("utf-8", errors="replace").strip()
            self.assertIn(DEFAULT_BLOCKING_PROXY, out)
            self.assertIn("'' ''", out)

    def test_kills_timed_out_child(self):
        exe = SandboxExecutor(default_timeout=1)
        with self.assertRaisesRegex(RuntimeError, "All sandbox methods failed"):
            exe.execute_in_sandbox([sys.executable, "-c", "import time; time.sleep(10)"])

    def test_ppt_and_excel_converters_route_through_sandbox_executor(self):
        calls: list[list[str]] = []

        def fake_execute(_self, cmd):
            calls.append(cmd)
            outdir = cmd[cmd.index("--outdir") + 1]
            fmt = cmd[cmd.index("--convert-to") + 1]
            out_file = os.path.join(outdir, f"input.{fmt}")
            with open(out_file, "wb") as fh:
                fh.write(b"PK\x03\x04converted-" + fmt.encode("ascii"))
            return b"ok", b"", 0

        with (
            patch.object(excel_convert, "find_soffice", return_value="/usr/bin/soffice"),
            patch.object(ppt_convert, "find_soffice", return_value="/usr/bin/soffice"),
            patch.object(SandboxExecutor, "execute_in_sandbox", fake_execute),
        ):
            pptx_out = ppt_convert.convert_ppt_to_pptx_bytes(b"\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1ppt", ".ppt")
            xlsx_out = excel_convert.convert_excel_to_xlsx_bytes(b"\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1xls", ".xls")

        self.assertEqual(pptx_out, b"PK\x03\x04converted-pptx")
        self.assertEqual(xlsx_out, b"PK\x03\x04converted-xlsx")
        self.assertEqual(len(calls), 2)
        self.assertEqual(calls[0][0], "/usr/bin/soffice")
        self.assertEqual(calls[1][0], "/usr/bin/soffice")

    def test_find_soffice_falls_back_to_shutil_which_without_name_error(self):
        with (
            patch.object(excel_convert.os.path, "exists", return_value=False),
            patch.object(excel_convert.shutil, "which", return_value="/opt/libreoffice/bin/soffice") as mock_which,
        ):
            self.assertEqual(excel_convert.find_soffice(), "/opt/libreoffice/bin/soffice")
            mock_which.assert_called_once_with("soffice")
        with (
            patch.object(excel_convert.os.path, "exists", return_value=False),
            patch.object(excel_convert.shutil, "which", return_value=None),
        ):
            self.assertIsNone(excel_convert.find_soffice())


if __name__ == "__main__":
    unittest.main()
