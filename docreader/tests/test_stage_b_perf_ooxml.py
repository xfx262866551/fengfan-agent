"""Stage B (Tasks 215 & 216) unit tests for OOXML ZIP-bomb guard, batched PDF single-rasterization, and ONNX provider."""

from __future__ import annotations

import io
import struct
import unittest
import zipfile
from unittest.mock import patch

from docreader.parser import image_preprocess
from docreader.scanned_ocr_worker import ScannedOCRRunner, resolve_preferred_onnx_provider
from docreader.preprocess import PreprocessLimits
from docreader.utils.ooxml_guard import OOXMLArchiveSafetyError, validate_ooxml_zip_safety


class TestStageBDocReaderPerfAndSafety(unittest.TestCase):
    def test_ooxml_guard_allows_normal_zip_and_blocks_zip_bombs(self):
        # 1. Valid normal OOXML archive passes
        buf_ok = io.BytesIO()
        with zipfile.ZipFile(buf_ok, "w", compression=zipfile.ZIP_DEFLATED) as zf:
            zf.writestr("[Content_Types].xml", "<Types></Types>")
            zf.writestr("word/document.xml", "<w:document>正文内容</w:document>" * 50)
        validate_ooxml_zip_safety(buf_ok.getvalue())

        # 2. Byte-budget overflow is rejected
        with self.assertRaises(OOXMLArchiveSafetyError):
            validate_ooxml_zip_safety(buf_ok.getvalue(), max_uncompressed_bytes=64)

        # 3. High-ratio 20 MiB zero-filled entry (> 200:1 compression ratio) is rejected as ZIP bomb
        buf_bomb = io.BytesIO()
        with zipfile.ZipFile(buf_bomb, "w", compression=zipfile.ZIP_DEFLATED) as zf:
            zf.writestr("word/bomb.xml", b"0" * (20 * 1024 * 1024))
        raw_bomb = buf_bomb.getvalue()
        with self.assertRaises(OOXMLArchiveSafetyError):
            validate_ooxml_zip_safety(raw_bomb)

        # 4. 1-byte / SFX prefix before PK\x03\x04 must NOT bypass ZIP-bomb inspection (Audit P0-5#1)
        with self.assertRaises(OOXMLArchiveSafetyError):
            validate_ooxml_zip_safety(b" " + raw_bomb, max_uncompressed_bytes=1024)

        # 5. Spoofed `file_size=16` stream bomb (both Local File Header +22 and Central Directory +24 forged to 16)
        # must be caught by the 64 KiB streaming byte counter (Audit P0-5#2)
        buf_small = io.BytesIO()
        with zipfile.ZipFile(buf_small, "w", compression=zipfile.ZIP_DEFLATED) as zf:
            zf.writestr("word/spoof.xml", b"A" * 131072)
        raw_small = bytearray(buf_small.getvalue())
        lfh_pos = raw_small.find(b"PK\x03\x04")
        cd_pos = raw_small.find(b"PK\x01\x02")
        self.assertGreaterEqual(lfh_pos, 0)
        self.assertGreaterEqual(cd_pos, 0)
        struct.pack_into("<I", raw_small, lfh_pos + 22, 16)
        struct.pack_into("<I", raw_small, cd_pos + 24, 16)
        with self.assertRaises(OOXMLArchiveSafetyError):
            validate_ooxml_zip_safety(bytes(raw_small), max_uncompressed_bytes=4096)

        # 6. Multi-entry archive where Entry 0 has corrupt deflate / unsupported compression (Audit R2-P1-2)
        # must NEVER short-circuit before inspecting Entry 1's stream bomb!
        buf_multi = io.BytesIO()
        with zipfile.ZipFile(buf_multi, "w", compression=zipfile.ZIP_DEFLATED) as zf:
            zf.writestr("00_dummy.bin", b"dummy")
            zf.writestr("word/document.xml", b"B" * 131072)
        raw_multi = bytearray(buf_multi.getvalue())
        # Mark Entry 0 as encrypted (flag_bits |= 0x1 at LFH+6 and CD+8) so zf.open("00_dummy.bin") raises RuntimeError
        lfh0 = raw_multi.find(b"PK\x03\x04")
        cd0 = raw_multi.find(b"PK\x01\x02")
        raw_multi[lfh0 + 6] |= 0x01
        raw_multi[cd0 + 8] |= 0x01
        with self.assertRaises(OOXMLArchiveSafetyError):
            validate_ooxml_zip_safety(bytes(raw_multi), max_uncompressed_bytes=4096)

    def test_onnx_provider_auto_selection_and_engine_wiring(self):
        self.assertEqual(resolve_preferred_onnx_provider("cpu"), "CPUExecutionProvider")
        with patch.dict(
            "sys.modules",
            {"onnxruntime": type("FakeORT", (), {"get_available_providers": staticmethod(lambda: ["CANNExecutionProvider", "CPUExecutionProvider"])})},
        ):
            self.assertEqual(resolve_preferred_onnx_provider("auto"), "CANNExecutionProvider")
            self.assertEqual(resolve_preferred_onnx_provider("cann"), "CANNExecutionProvider")
            self.assertEqual(resolve_preferred_onnx_provider("cuda"), "CPUExecutionProvider")

        # Verify image_preprocess._engine() wires resolve_preferred_onnx_provider and falls back cleanly on device failure (Audit P0-3)
        calls = []

        def fake_rapid_ocr(params=None):
            calls.append(dict(params or {}))
            if params and params.get("EngineConfig.onnxruntime.use_cuda"):
                raise RuntimeError("CUDA driver unavailable")
            return object()

        old_engine = getattr(image_preprocess._ocr_local, "engine", None)
        try:
            image_preprocess._ocr_local.engine = None
            with patch.object(image_preprocess, "resolve_preferred_onnx_provider", return_value="CUDAExecutionProvider"), patch.object(
                image_preprocess, "RapidOCR", side_effect=fake_rapid_ocr
            ):
                eng = image_preprocess._engine()
                self.assertIsNotNone(eng)
                self.assertEqual(len(calls), 2)
                self.assertTrue(calls[0].get("EngineConfig.onnxruntime.use_cuda"))
                self.assertNotIn("EngineConfig.onnxruntime.use_cuda", calls[1])
        finally:
            image_preprocess._ocr_local.engine = old_engine

    def test_scanned_ocr_runner_multi_worker_pool_and_warning_log(self):
        limits = PreprocessLimits(
            max_workers=3, timeout_seconds=5, threads=1, memory_mb=512, max_pixels=4_000_000, max_edge=1200, probe_edge=1200
        )
        runner = ScannedOCRRunner(limits)
        try:
            self.assertEqual(runner._idle.qsize(), 3)
            # Drain all 3 slots to simulate full pool and verify explicit WARNING log respects timeout_seconds=1 (<2s)
            slots = [runner._idle.get_nowait() for _ in range(3)]
            runner.limits = PreprocessLimits(
                max_workers=3, timeout_seconds=1, threads=1, memory_mb=512, max_pixels=4_000_000, max_edge=1200, probe_edge=1200
            )
            with self.assertLogs("docreader.scanned_ocr_worker", level="WARNING") as cm:
                out = runner.run_ocr(b"\xff\xd8\xff\xe0fakejpeg", page_index=4)
            self.assertEqual(out, [])
            self.assertTrue(any("page=5" in line and "DOCREADER_SCANNED_OCR_MAX_WORKERS" in line for line in cm.output))
            for s in slots:
                runner._idle.put_nowait(s)
        finally:
            runner.close()

    def test_ooxml_helper_entrypoints_reject_zip_bombs(self):
        from docreader.parser.docx_merge import (
            escape_table_cell_pipes_docx,
            fill_vertical_merged_cells_docx,
        )
        from docreader.parser.pptx_media import list_pptx_media
        from docreader.parser.xlsx_merge import fill_merged_cells_xlsx
        from docreader.parser.xlsx_repair import (
            repair_xlsx_bytes,
            strip_unreadable_ranges_xlsx,
        )

        buf = io.BytesIO()
        with zipfile.ZipFile(buf, "w", compression=zipfile.ZIP_DEFLATED) as zf:
            zf.writestr("word/document.xml", b"0" * (20 * 1024 * 1024))
        bomb = buf.getvalue()

        for fn in (
            escape_table_cell_pipes_docx,
            fill_vertical_merged_cells_docx,
            list_pptx_media,
            repair_xlsx_bytes,
            strip_unreadable_ranges_xlsx,
            fill_merged_cells_xlsx,
        ):
            with self.assertRaises(OOXMLArchiveSafetyError, msg=f"{fn.__name__} must block ZIP bomb"):
                fn(bomb)

    def test_docreader_require_auth_fail_closed(self):
        from docreader.auth import AuthConfigError, AuthInterceptor

        with patch.dict("os.environ", {"DOCREADER_REQUIRE_AUTH": "true", "GRPC_AUTH_TOKEN": ""}, clear=False):
            with self.assertRaises(AuthConfigError):
                AuthInterceptor()

        with patch.dict("os.environ", {"DOCREADER_REQUIRE_AUTH": "true", "GRPC_AUTH_TOKEN": "short"}, clear=False):
            with self.assertRaises(AuthConfigError):
                AuthInterceptor()

        with patch.dict(
            "os.environ",
            {"DOCREADER_REQUIRE_AUTH": "true", "GRPC_AUTH_TOKEN": "strong-prod-token-0123456789"},
            clear=False,
        ):
            interceptor = AuthInterceptor()
            self.assertIsNotNone(interceptor.auth_token)


if __name__ == "__main__":
    unittest.main()
