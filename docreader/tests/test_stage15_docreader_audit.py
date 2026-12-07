"""Task 225 (Wave 5 / A131) unit tests for 6 DocReader audit items:
- P0-08: PDFScannedParser & pdf_force_scanned=true unified into Stage B/C pipeline
- P0-09: Block request override of odl_hybrid_url + SandboxExecutor strict network lockdown
- P1-13: HeaderTracker ATX reset & outline metadata, cross-page scanned table headers, pdf_chart_figure tagging
- P1-21: Release pdf_render semaphore before concurrent scanned OCR + Unary Read memory/.pop() cleanup
- P1-22: ScannedOCRRunner queue vs infer timeout split, TempFileContext fd close, DocxParser spawn/tempdir, EPUB/XMind ZIP guard
- P2-06: WebParser concurrent browser semaphore & finally close + heterogeneous scanned table split
"""

from __future__ import annotations

import asyncio
import base64
from contextlib import asynccontextmanager, contextmanager
from dataclasses import replace
import io
import json
import os
import sys
import tempfile
import threading
import time
import unittest
from unittest.mock import AsyncMock, MagicMock, Mock, patch
import zipfile

from PIL import Image
from pypdf import PdfReader, PdfWriter

from docreader.config import CONFIG
from docreader.main import DocReaderServicer, _resolve_images
from docreader.parser import docx_parser, opendataloader_parser, pdf_parser, web_parser
from docreader.parser.docx_parser import DocxParser, ImageData, LineData
from docreader.parser.epub_parser import EPUBParser
from docreader.parser.opendataloader_parser import (
    OpenDataLoaderParser,
    _resolve_hybrid_url,
    _run_convert,
)
from docreader.parser.pdf_parser import PDFParser, PDFScannedParser
from docreader.parser.table_structure import reconstruct_scanned_tables_from_ocr_items
from docreader.parser.web_parser import StdWebParser
from docreader.parser.xmind_parser import XMindParser
from docreader.preprocess import PreprocessLimits
from docreader.proto.docreader_pb2 import ReadConfig, ReadRequest
from docreader.scanned_ocr_worker import ScannedOCRRunner
from docreader.splitter.header_hook import HeaderTracker
from docreader.tests.test_docreader_stream import _NoopPreprocessRunner
from docreader.tests.test_source_locator_pdf import pdf_fixture
from docreader.utils.ooxml_guard import OOXMLArchiveSafetyError
from docreader.utils.sandbox_executor import DEFAULT_BLOCKING_PROXY, SandboxExecutor
from docreader.utils.tempfile import TempFileContext


def _letter_scanned_pdf(page_count: int = 2) -> bytes:
    """Create a Letter-sized (612x792pt >= 300pt) image-only PDF so Stage B/C OCR runs."""
    buf = io.BytesIO()
    pages = [
        Image.new("RGB", (612, 792), (250, 250, 250))
        for _ in range(page_count)
    ]
    pages[0].save(
        buf,
        format="PDF",
        resolution=72.0,
        save_all=True,
        append_images=pages[1:],
    )
    return buf.getvalue()


def _pdf_with_embedded_image(img_w: int, img_h: int) -> bytes:
    """Create a native text PDF (612x792pt) with one embedded RGB image of (img_w x img_h) px."""
    native = PdfReader(
        io.BytesIO(
            pdf_fixture(
                [
                    {
                        "lines": [
                            (f"Quarterly revenue analysis paragraph {idx} with detailed commentary.", 50, 750 - idx * 22)
                            for idx in range(12)
                        ]
                    }
                ]
            )
        )
    )
    pixels = bytes((40, 110, 200)) * (img_w * img_h)
    contents = b"q 280 0 0 180 80 120 cm /Im0 Do Q\n"
    objs = [
        b"<< /Type /Catalog /Pages 2 0 R >>",
        b"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
        b"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /XObject << /Im0 5 0 R >> >> /Contents 4 0 R >>",
        b"<< /Length %d >>\nstream\n" % len(contents) + contents + b"endstream",
        (
            b"<< /Type /XObject /Subtype /Image /Width %d /Height %d "
            b"/ColorSpace /DeviceRGB /BitsPerComponent 8 /Length %d >>\nstream\n"
            % (img_w, img_h, len(pixels))
            + pixels
            + b"\nendstream"
        ),
    ]
    raw = bytearray(b"%PDF-1.7\n")
    offs = []
    for i, body in enumerate(objs, start=1):
        offs.append(len(raw))
        raw += b"%d 0 obj\n" % i + body + b"\nendobj\n"
    xref = len(raw)
    raw += b"xref\n0 %d\n0000000000 65535 f \n" % (len(objs) + 1)
    for off in offs:
        raw += b"%010d 00000 n \n" % off
    raw += b"trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n" % (
        len(objs) + 1,
        xref,
    )
    fig_reader = PdfReader(io.BytesIO(bytes(raw)))
    native.pages[0].merge_page(fig_reader.pages[0])
    writer = PdfWriter()
    writer.add_page(native.pages[0])
    out = io.BytesIO()
    writer.write(out)
    return out.getvalue()


class TestStage15DocReaderAudit(unittest.TestCase):
    # ------------------------------------------------------------------
    # 1. P0-08: PDFScannedParser & pdf_force_scanned=true unified Stage B/C
    # ------------------------------------------------------------------
    def test_p0_08_force_scanned_and_pdf_scanned_parser_route_through_stage_bc_ocr(self):
        garbled_pdf = pdf_fixture(
            [
                {
                    "lines": [
                        ("GARBLED_FONT_MOJIBAKE_LAYER_001", 50, 720),
                        ("GARBLED_FONT_MOJIBAKE_LAYER_002", 50, 690),
                    ]
                }
            ]
        )
        fake_ocr_lines = [
            {"text": "第一章 采购总则", "bbox": [0.10, 0.08, 0.45, 0.12]},
            {"text": "| 科目 | 预算额 | 执行率 |", "bbox": [0.10, 0.20, 0.85, 0.24]},
            {"text": "| --- | --- | --- |", "bbox": [0.10, 0.24, 0.85, 0.26]},
            {"text": "| 智算服务器采购 | 520万元 | 99.1% |", "bbox": [0.10, 0.28, 0.85, 0.32]},
        ]

        with (
            patch.object(
                pdf_parser,
                "CONFIG",
                replace(pdf_parser.CONFIG, pdf_render_parallelism=1),
            ),
            patch(
                "docreader.scanned_ocr_worker.ocr_scanned_jpeg_isolated",
                return_value=fake_ocr_lines,
            ) as mock_ocr,
        ):
            doc_forced = PDFParser(
                file_name="garbled.pdf", pdf_force_scanned=True
            ).parse_into_text(garbled_pdf)
            stream_forced = PDFParser(
                file_name="garbled.pdf", pdf_force_scanned=True
            ).parse_stream(garbled_pdf)
            try:
                streamed_imgs = list(stream_forced.images)
            finally:
                stream_forced.close()

            doc_legacy_cls = PDFScannedParser(
                file_name="garbled.pdf"
            ).parse_into_text(garbled_pdf)

        self.assertGreaterEqual(mock_ocr.call_count, 3)
        for doc in (doc_forced, stream_forced.document, doc_legacy_cls):
            self.assertNotIn("GARBLED_FONT_MOJIBAKE_LAYER", doc.content)
            self.assertIn("第一章 采购总则", doc.content)
            self.assertIn("| 科目 | 预算额 | 执行率 |", doc.content)
            self.assertIn("| 智算服务器采购 | 520万元 | 99.1% |", doc.content)
            self.assertEqual(doc.metadata["scanned_page_count"], 1)
            self.assertEqual(doc.metadata["text_page_count"], 0)
            src_types = json.loads(doc.metadata["image_source_types"])
            self.assertEqual(
                src_types.get("images/garbled_page_1.jpg"),
                "scanned_page_ocr_done",
            )
        self.assertEqual(len(streamed_imgs), 1)

    # ------------------------------------------------------------------
    # 2. P0-09: Block odl_hybrid_url override + SandboxExecutor lockdown
    # ------------------------------------------------------------------
    def test_p0_09_opendataloader_ignores_request_hybrid_url_override(self):
        trusted_cfg = replace(
            CONFIG,
            odl_hybrid="docling-fast",
            odl_hybrid_url="https://trusted-odl.internal.example:5002",
        )
        attacker_overrides = {
            "odl_hybrid": "docling-fast",
            "odl_hybrid_url": "https://attacker.evil.example/exfiltrate",
            "hybrid_url": "https://attacker.evil.example/exfiltrate2",
            "mineru_endpoint": "https://attacker.evil.example/mineru",
        }
        fake_odl = Mock()
        with (
            patch.object(opendataloader_parser, "CONFIG", trusted_cfg),
            patch.object(
                opendataloader_parser, "is_ssrf_safe_url", return_value=(True, "")
            ),
            patch.dict(sys.modules, {"opendataloader_pdf": fake_odl}),
        ):
            self.assertEqual(
                _resolve_hybrid_url(attacker_overrides),
                "https://trusted-odl.internal.example:5002",
            )
            parser = OpenDataLoaderParser(
                file_name="secret.pdf", file_type="pdf", **attacker_overrides
            )
            self.assertNotIn("odl_hybrid_url", parser._engine_overrides)
            self.assertNotIn("hybrid_url", parser._engine_overrides)
            self.assertNotIn("mineru_endpoint", parser._engine_overrides)

            _run_convert(
                "/tmp/secret.pdf",
                "/tmp/out",
                "/tmp/out/images",
                overrides=attacker_overrides,
            )

        fake_odl.convert.assert_called_once()
        called_kwargs = fake_odl.convert.call_args.kwargs
        self.assertEqual(
            called_kwargs.get("hybrid_url"),
            "https://trusted-odl.internal.example:5002",
        )

    def test_p0_09_sandbox_executor_locks_blocking_proxy_even_with_external_proxy_configured(self):
        cfg_with_proxy = replace(
            CONFIG,
            external_http_proxy="http://egress-proxy.corp.local:3128",
            external_https_proxy="http://egress-proxy.corp.local:3128",
        )
        with (
            patch("docreader.utils.sandbox_executor.CONFIG", cfg_with_proxy),
            patch.dict(
                os.environ,
                {
                    "NO_PROXY": "postgres,redis,minio,127.0.0.1,localhost",
                    "no_proxy": "postgres,redis,minio,127.0.0.1",
                    "HTTPS_PROXY": "http://egress-proxy.corp.local:3128",
                },
                clear=False,
            ),
        ):
            exe = SandboxExecutor(proxy="http://caller-override.local:8080", default_timeout=10)
            self.assertEqual(exe.proxy, DEFAULT_BLOCKING_PROXY)
            stdout, _, rc = exe.execute_in_sandbox(
                [
                    sys.executable,
                    "-c",
                    (
                        "import json, os; print(json.dumps({"
                        "'http_proxy': os.environ.get('http_proxy'),"
                        "'https_proxy': os.environ.get('https_proxy'),"
                        "'HTTP_PROXY': os.environ.get('HTTP_PROXY'),"
                        "'HTTPS_PROXY': os.environ.get('HTTPS_PROXY'),"
                        "'ALL_PROXY': os.environ.get('ALL_PROXY'),"
                        "'no_proxy': os.environ.get('no_proxy'),"
                        "'NO_PROXY': os.environ.get('NO_PROXY')"
                        "}))"
                    ),
                ]
            )
        self.assertEqual(rc, 0)
        child_env = json.loads(stdout.decode("utf-8").strip())
        for key in ("http_proxy", "https_proxy", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"):
            self.assertEqual(child_env[key], DEFAULT_BLOCKING_PROXY)
        self.assertEqual(child_env["no_proxy"], "")
        self.assertEqual(child_env["NO_PROXY"], "")

    # ------------------------------------------------------------------
    # 3. P1-13: HeaderTracker + scanned cross-page table headers + pdf_chart_figure
    # ------------------------------------------------------------------
    def test_p1_13_header_tracker_atx_reset_and_grpc_outline_metadata(self):
        ht = HeaderTracker()
        ht.update("第三章 采购管理\n第二节 评标细则\n第十二条 评分标准\n一、技术项\n（一）信创适配")
        self.assertIn("（一）信创适配", ht.get_cn_policy_breadcrumb())
        # Non-CN ATX H1 heading resets stale CN chapter/clause stack
        ht.update("# 附录A 投标函模板")
        self.assertEqual(ht.get_cn_policy_breadcrumb(), "")

        md_bytes = (
            "# 第三章 采购管理\n"
            "第二节 评标细则\n"
            "第十二条 评分标准\n"
            "一、技术评审\n"
            "（一）信创兼容要求\n"
            "供应商须提供互认证书。\n"
        ).encode("utf-8")
        svc = DocReaderServicer(preprocess_runner=_NoopPreprocessRunner())
        try:
            req = ReadRequest(
                file_content=md_bytes,
                file_name="policy.md",
                file_type="md",
                config=ReadConfig(parser_engine="builtin"),
            )
            resp = svc.Read(req, None)
            self.assertFalse(resp.error)
            self.assertNotIn("[章节上下文：", resp.markdown_content)
            self.assertIn("cn_policy_outline", resp.metadata)
            self.assertIn("第十二条 评分标准", resp.metadata["cn_policy_outline"])
            self.assertIn("（一）信创兼容要求", resp.metadata["cn_policy_outline"])
        finally:
            svc.close()

    def test_p1_13_cross_page_scanned_table_header_propagation(self):
        two_page_scan = _letter_scanned_pdf(2)
        page_ocr_map = {
            0: [
                {"text": "2026年度集团预算执行表", "bbox": [0.10, 0.08, 0.55, 0.12]},
                {"text": "| 责任中心 | 科目编码 | 年度预算(万元) |", "bbox": [0.08, 0.70, 0.90, 0.75]},
                {"text": "| --- | --- | --- |", "bbox": [0.08, 0.75, 0.90, 0.77]},
                {"text": "| 研发中心 | RD-101 | 680.00 |", "bbox": [0.08, 0.82, 0.90, 0.88]},
            ],
            1: [
                {"text": "| 交付中心 | DL-202 | 420.00 |", "bbox": [0.08, 0.10, 0.90, 0.15]},
                {"text": "| --- | --- | --- |", "bbox": [0.08, 0.15, 0.90, 0.17]},
                {"text": "| 财务中心 | FN-303 | 190.00 |", "bbox": [0.08, 0.22, 0.90, 0.27]},
            ],
        }

        with patch(
            "docreader.scanned_ocr_worker.ocr_scanned_jpeg_isolated",
            side_effect=lambda _jpeg, *, page_index=0: list(page_ocr_map[page_index]),
        ):
            doc = PDFParser(file_name="budget_scan.pdf").parse_into_text(two_page_scan)

        self.assertEqual(doc.content.count("| 责任中心 | 科目编码 | 年度预算(万元) |"), 2)
        self.assertIn(
            "| 责任中心 | 科目编码 | 年度预算(万元) |\n| --- | --- | --- |\n| 交付中心 | DL-202 | 420.00 |",
            doc.content,
        )
        for blk in doc.source_blocks:
            s, e = blk["start"], blk["end"]
            self.assertGreater(e, s)
            self.assertTrue(doc.content[s:e].strip())

    def test_p1_13_pdf_chart_figure_candidate_tagging(self):
        chart_pdf = _pdf_with_embedded_image(320, 220)
        icon_pdf = _pdf_with_embedded_image(100, 90)

        chart_doc = PDFParser(file_name="report_chart.pdf").parse_into_text(chart_pdf)
        icon_doc = PDFParser(file_name="report_icon.pdf").parse_into_text(icon_pdf)

        chart_types = json.loads(chart_doc.metadata["image_source_types"])
        icon_types = json.loads(icon_doc.metadata["image_source_types"])
        self.assertEqual(
            chart_types.get("images/report_chart_p1_img1.jpg"),
            "pdf_chart_figure",
        )
        self.assertEqual(
            icon_types.get("images/report_icon_p1_img1.jpg"),
            "pdf_text_layer",
        )

    # ------------------------------------------------------------------
    # 4. P1-21: Release pdf_render semaphore before concurrent OCR + .pop()
    # ------------------------------------------------------------------
    def test_p1_21_pdf_render_semaphore_released_before_concurrent_scanned_ocr(self):
        scan_4p = _letter_scanned_pdf(4)
        render_lock_depth = 0
        state_lock = threading.Lock()
        ocr_active = 0
        max_ocr_active = 0
        ocr_saw_render_locked = False
        real_limit = pdf_parser.parser_worker_limit

        @contextmanager
        def tracking_limit(name: str, max_workers: int):
            nonlocal render_lock_depth
            with real_limit(name, max_workers):
                if name == "pdf_render":
                    with state_lock:
                        render_lock_depth += 1
                try:
                    yield
                finally:
                    if name == "pdf_render":
                        with state_lock:
                            render_lock_depth -= 1

        def slow_parallel_ocr(_jpeg: bytes, *, page_index: int = 0):
            nonlocal ocr_active, max_ocr_active, ocr_saw_render_locked
            with state_lock:
                if render_lock_depth > 0:
                    ocr_saw_render_locked = True
                ocr_active += 1
                max_ocr_active = max(max_ocr_active, ocr_active)
            time.sleep(0.08)
            with state_lock:
                ocr_active -= 1
            return [{"text": f"SCANNED_PAGE_MARKER_{page_index + 1}_CONTENT_" + ("X" * 24), "bbox": [0.1, 0.1, 0.8, 0.2]}]

        temp_writes = []
        real_write_temp = pdf_parser._write_pdf_temp_file

        def track_write_temp(data: bytes) -> str:
            p = real_write_temp(data)
            temp_writes.append(p)
            return p

        cfg_parallel = replace(
            pdf_parser.CONFIG,
            pdf_render_parallelism=1,
            scanned_ocr_max_workers=3,
        )
        with (
            patch.object(pdf_parser, "CONFIG", cfg_parallel),
            patch.object(pdf_parser, "parser_worker_limit", side_effect=tracking_limit),
            patch.object(pdf_parser, "_write_pdf_temp_file", side_effect=track_write_temp),
            patch("docreader.scanned_ocr_worker.ocr_scanned_jpeg_isolated", side_effect=slow_parallel_ocr),
        ):
            stream = PDFParser(file_name="batch100.pdf").parse_stream(scan_4p)
            try:
                imgs = list(stream.images)
            finally:
                stream.close()

        self.assertFalse(ocr_saw_render_locked, "pdf_render semaphore must NOT be held during ScannedOCRRunner wait")
        self.assertGreaterEqual(max_ocr_active, 2, "ScannedOCRRunner pages must execute concurrently")
        self.assertEqual(len(temp_writes), 1, "parse_stream must not write duplicate temporary PDF files")
        self.assertEqual(len(imgs), 4)
        positions = [
            stream.document.content.index(f"SCANNED_PAGE_MARKER_{i}_CONTENT_")
            for i in (1, 2, 3, 4)
        ]
        self.assertEqual(positions, sorted(positions), "concurrent OCR must preserve deterministic page order")

    def test_p1_21_resolve_images_pops_entries_to_free_base64_immediately(self):
        images = {
            "images/p1.png": base64.b64encode(b"png-payload-1").decode("ascii"),
            "images/p2.jpg": base64.b64encode(b"jpg-payload-2").decode("ascii"),
        }
        _, refs = _resolve_images(images, "req-p1-21")
        self.assertEqual(images, {}, "_resolve_images must pop entries as it decodes them")
        self.assertEqual([r.original_ref for r in refs], ["images/p1.png", "images/p2.jpg"])
        self.assertEqual([r.image_data for r in refs], [b"png-payload-1", b"jpg-payload-2"])

    # ------------------------------------------------------------------
    # 5. P1-22: ScannedOCRRunner timeouts, TempFileContext close, Docx spawn/tempdir, EPUB/XMind guard
    # ------------------------------------------------------------------
    def test_p1_22_scanned_ocr_runner_separates_queue_and_infer_timeouts(self):
        limits = PreprocessLimits(
            max_workers=1,
            timeout_seconds=1,
            threads=1,
            memory_mb=512,
            max_pixels=4_000_000,
            max_edge=1200,
            probe_edge=1200,
        )
        runner = ScannedOCRRunner(
            limits,
            queue_timeout_seconds=0.6,
            infer_timeout_seconds=0.45,
        )
        try:
            # 1) Drain idle slot so queue wait times out; _discard must NEVER be called
            slot = runner._idle.get_nowait()
            with patch.object(runner, "_discard", wraps=runner._discard) as spy_discard:
                empty_res = runner.run_ocr(b"\xff\xd8\xff\xe0jpeg", page_index=0)
                self.assertEqual(empty_res, [])
                spy_discard.assert_not_called()

            # 2) Fake healthy worker returned after 0.25s queue wait; inference takes 0.25s.
            # Combined elapsed = 0.50s (> infer_timeout 0.45s!), proving infer timer started AFTER queue wait!
            fake_worker = MagicMock()
            fake_worker.ready = True
            fake_worker.process.poll.return_value = None

            def delayed_recv(*, check=None):
                time.sleep(0.25)
                if check is not None:
                    check()
                return json.dumps(
                    {"status": "ok", "lines": [{"text": "OCR_OK", "bbox": [0, 0, 1, 1]}]}
                ).encode("utf-8")

            fake_worker.connection.recv_bytes.side_effect = delayed_recv

            def release_worker_after_delay():
                time.sleep(0.25)
                runner._idle.put_nowait(fake_worker)

            t = threading.Thread(target=release_worker_after_delay, daemon=True)
            t.start()
            with (
                patch.object(runner, "_check_worker", return_value=None),
                patch.object(runner, "_discard", wraps=runner._discard) as spy_discard2,
            ):
                lines = runner.run_ocr(b"\xff\xd8\xff\xe0jpeg", page_index=1)
                t.join(timeout=1.0)
                self.assertEqual(len(lines), 1)
                self.assertEqual(lines[0]["text"], "OCR_OK")
                spy_discard2.assert_not_called()
                # Healthy worker was returned to idle pool
                returned = runner._idle.get_nowait()
                self.assertIs(returned, fake_worker)
            runner._idle.put_nowait(slot)
        finally:
            runner.close()

    def test_p1_22_tempfile_context_closes_handle_and_docx_uses_spawn_and_tempdir(self):
        ctx = TempFileContext(b"cross-platform-lock-safe", ".docx")
        with ctx as path:
            self.assertTrue(ctx.temp_file.closed, "TempFileContext must close file descriptor before yielding path")
            # Exclusive rename on Windows fails with PermissionError if handle remained open
            renamed = path + ".check"
            os.replace(path, renamed)
            os.replace(renamed, path)
        self.assertFalse(os.path.exists(path))

        # Verify Docx processor uses 'spawn' context and cleans up tempfile.gettempdir()/docx_img_*
        parser = docx_parser.Docx(enable_multimodal=True)
        parser.all_lines = []
        captured_mp_ctx = []

        class FakeFuture:
            def __init__(self, val):
                self._val = val

            def result(self):
                return self._val

        temp_img_dir = tempfile.mkdtemp(prefix="docx_img_")
        temp_img_file = os.path.join(temp_img_dir, "page_0_img_0.png")
        with open(temp_img_file, "wb") as fh:
            fh.write(b"\x89PNG\r\n\x1a\n")

        img_data = ImageData()
        img_data.local_path = temp_img_file
        img_data.url = "https://cdn.local/img0.png"
        fake_line = LineData(
            text="hello",
            images=[img_data],
            page_num=0,
            content_sequence=[("text", "hello")],
        )

        class FakeExecutor:
            def __init__(self, *, max_workers=1, mp_context=None, **kwargs):
                captured_mp_ctx.append(mp_context)

            def __enter__(self):
                return self

            def __exit__(self, *args):
                return False

            def submit(self, fn, *args):
                return FakeFuture([fake_line])

        with (
            patch.object(docx_parser, "ProcessPoolExecutor", FakeExecutor),
            patch.object(docx_parser, "as_completed", side_effect=lambda d: list(d.keys())),
        ):
            parser._execute_multiprocess_tasks([(0, [0], 0, 1, True, 1024, "doc.docx", True)], 2)

        self.assertEqual(len(captured_mp_ctx), 1)
        self.assertIsNotNone(captured_mp_ctx[0])
        self.assertEqual(captured_mp_ctx[0].get_start_method(), "spawn")
        self.assertFalse(os.path.exists(temp_img_file), "temp image in gettempdir() must be unlinked")
        self.assertFalse(os.path.exists(temp_img_dir), "temp docx_img_ dir in gettempdir() must be removed")

    def test_p1_22_epub_and_xmind_enforce_ooxml_zip_safety_guard(self):
        bomb_buf = io.BytesIO()
        with zipfile.ZipFile(bomb_buf, "w", compression=zipfile.ZIP_DEFLATED) as zf:
            zf.writestr("content.json", b"0" * (20 * 1024 * 1024))
        bomb_bytes = bomb_buf.getvalue()

        with self.assertRaises(OOXMLArchiveSafetyError):
            EPUBParser(file_name="bomb.epub", file_type="epub").parse_into_text(bomb_bytes)

        with self.assertRaises(OOXMLArchiveSafetyError):
            XMindParser(file_name="bomb.xmind", file_type="xmind").parse_into_text(bomb_bytes)

    # ------------------------------------------------------------------
    # 6. P2-06: WebParser semaphore & finally close + heterogeneous table split
    # ------------------------------------------------------------------
    def test_p2_06_web_parser_semaphore_caps_concurrency_and_closes_browser_on_exception(self):
        active = 0
        max_active = 0
        closed_browsers = []

        @asynccontextmanager
        async def fake_ssrf_proxy(_upstream):
            yield MagicMock(url="http://127.0.0.1:9999")

        def make_fake_playwright(*, explode_on_render: bool = False):
            @asynccontextmanager
            async def fake_apw():
                pw = MagicMock()

                async def launch(**_kwargs):
                    nonlocal active, max_active
                    active += 1
                    max_active = max(max_active, active)
                    browser = MagicMock()
                    page = MagicMock()
                    resp = MagicMock(status=200)
                    page.goto = AsyncMock(return_value=resp)
                    page.route = AsyncMock()
                    page.title = AsyncMock(return_value="Title")
                    page.content = AsyncMock(return_value="<html><body><article><p>Valid body text here</p></article></body></html>")
                    browser.new_page = AsyncMock(return_value=page)

                    async def close():
                        nonlocal active
                        active -= 1
                        closed_browsers.append(browser)

                    browser.close = AsyncMock(side_effect=close)
                    await asyncio.sleep(0.05)
                    return browser

                pw.webkit.launch = AsyncMock(side_effect=launch)
                yield pw

            return fake_apw

        # 1) Exception during wait_for_rendered_content still closes browser!
        with (
            patch.object(web_parser, "is_ssrf_safe_url", return_value=(True, "")),
            patch.object(web_parser, "SSRFProxy", fake_ssrf_proxy),
            patch.object(web_parser, "async_playwright", make_fake_playwright()),
            patch.object(web_parser, "wait_for_rendered_content", AsyncMock(side_effect=RuntimeError("render boom"))),
        ):
            res = asyncio.run(StdWebParser("demo").scrape("https://93.184.216.34/boom"))
            self.assertIn("render boom", res.error)
            self.assertEqual(len(closed_browsers), 1)
            self.assertEqual(active, 0)

        # 2) Semaphore caps concurrent browser launches to DOCREADER_WEB_MAX_CONCURRENT_BROWSERS=2
        closed_browsers.clear()
        max_active = 0

        async def run_five():
            parsers = [StdWebParser(f"p{k}") for k in range(5)]
            return await asyncio.gather(
                *(p.scrape(f"https://93.184.216.34/doc-{k}") for k, p in enumerate(parsers))
            )

        with (
            patch.dict(os.environ, {"DOCREADER_WEB_MAX_CONCURRENT_BROWSERS": "2"}, clear=False),
            patch.object(web_parser, "is_ssrf_safe_url", return_value=(True, "")),
            patch.object(web_parser, "SSRFProxy", fake_ssrf_proxy),
            patch.object(web_parser, "async_playwright", make_fake_playwright()),
            patch.object(web_parser, "wait_for_rendered_content", AsyncMock(return_value=None)),
            patch.object(web_parser, "read_visible_text", AsyncMock(return_value="Visible body text content")),
        ):
            results = asyncio.run(run_five())

        self.assertEqual(len(results), 5)
        self.assertTrue(all(not r.error for r in results))
        self.assertLessEqual(max_active, 2)
        self.assertEqual(len(closed_browsers), 5)

    def test_p2_06_table_structure_splits_heterogeneous_2col_and_5col_tables(self):
        # 3-row 2-column KV header block followed immediately by 3-row 5-column detail grid
        ocr_items = [
            # 2-col KV table (rows 0..2)
            {"text": "合同编号", "wx0": 50.0, "wx1": 130.0, "wyc": 100.0, "wh": 16.0, "bbox": [0.06, 0.10, 0.16, 0.12]},
            {"text": "HT-2026-088", "wx0": 220.0, "wx1": 380.0, "wyc": 100.0, "wh": 16.0, "bbox": [0.28, 0.10, 0.48, 0.12]},
            {"text": "签约供应商", "wx0": 50.0, "wx1": 145.0, "wyc": 136.0, "wh": 16.0, "bbox": [0.06, 0.14, 0.18, 0.16]},
            {"text": "风帆智算科技有限公司", "wx0": 220.0, "wx1": 430.0, "wyc": 136.0, "wh": 16.0, "bbox": [0.28, 0.14, 0.54, 0.16]},
            {"text": "合同总金额", "wx0": 50.0, "wx1": 145.0, "wyc": 172.0, "wh": 16.0, "bbox": [0.06, 0.17, 0.18, 0.19]},
            {"text": "人民币 600 万元", "wx0": 220.0, "wx1": 390.0, "wyc": 172.0, "wh": 16.0, "bbox": [0.28, 0.17, 0.49, 0.19]},
            # 5-col line-item grid (rows 3..5)
            {"text": "序号", "wx0": 50.0, "wx1": 90.0, "wyc": 230.0, "wh": 16.0, "bbox": [0.06, 0.23, 0.11, 0.25]},
            {"text": "设备名称", "wx0": 150.0, "wx1": 230.0, "wyc": 230.0, "wh": 16.0, "bbox": [0.19, 0.23, 0.29, 0.25]},
            {"text": "规格型号", "wx0": 300.0, "wx1": 380.0, "wyc": 230.0, "wh": 16.0, "bbox": [0.38, 0.23, 0.48, 0.25]},
            {"text": "数量", "wx0": 450.0, "wx1": 495.0, "wyc": 230.0, "wh": 16.0, "bbox": [0.56, 0.23, 0.62, 0.25]},
            {"text": "小计金额", "wx0": 570.0, "wx1": 650.0, "wyc": 230.0, "wh": 16.0, "bbox": [0.71, 0.23, 0.81, 0.25]},
            {"text": "1", "wx0": 55.0, "wx1": 75.0, "wyc": 268.0, "wh": 16.0, "bbox": [0.07, 0.27, 0.09, 0.29]},
            {"text": "训练服务器", "wx0": 150.0, "wx1": 240.0, "wyc": 268.0, "wh": 16.0, "bbox": [0.19, 0.27, 0.30, 0.29]},
            {"text": "FF-GPU-8X", "wx0": 300.0, "wx1": 390.0, "wyc": 268.0, "wh": 16.0, "bbox": [0.38, 0.27, 0.49, 0.29]},
            {"text": "4台", "wx0": 452.0, "wx1": 488.0, "wyc": 268.0, "wh": 16.0, "bbox": [0.56, 0.27, 0.61, 0.29]},
            {"text": "480万元", "wx0": 570.0, "wx1": 645.0, "wyc": 268.0, "wh": 16.0, "bbox": [0.71, 0.27, 0.81, 0.29]},
            {"text": "2", "wx0": 55.0, "wx1": 75.0, "wyc": 306.0, "wh": 16.0, "bbox": [0.07, 0.31, 0.09, 0.33]},
            {"text": "RDMA交换机", "wx0": 150.0, "wx1": 245.0, "wyc": 306.0, "wh": 16.0, "bbox": [0.19, 0.31, 0.31, 0.33]},
            {"text": "FF-IB-400G", "wx0": 300.0, "wx1": 395.0, "wyc": 306.0, "wh": 16.0, "bbox": [0.38, 0.31, 0.49, 0.33]},
            {"text": "2台", "wx0": 452.0, "wx1": 488.0, "wyc": 306.0, "wh": 16.0, "bbox": [0.56, 0.31, 0.61, 0.33]},
            {"text": "120万元", "wx0": 570.0, "wx1": 645.0, "wyc": 306.0, "wh": 16.0, "bbox": [0.71, 0.31, 0.81, 0.33]},
        ]
        reconstructed = reconstruct_scanned_tables_from_ocr_items(ocr_items, 800.0, 16.0)
        self.assertIsNotNone(reconstructed)
        md = "\n".join(item["text"] for item in reconstructed)
        # Must emit two separate GFM pipe tables separated by a blank line: 2-col KV + 5-col grid
        self.assertIn("| 合同编号 | HT-2026-088 |\n| --- | --- |", md)
        self.assertIn(
            "\n\n| 序号 | 设备名称 | 规格型号 | 数量 | 小计金额 |\n| --- | --- | --- | --- | --- |",
            md,
        )
        self.assertIn("| 1 | 训练服务器 | FF-GPU-8X | 4台 | 480万元 |", md)

    def test_p1_21_multi_page_scanned_pdf_single_ocr_worker_runs_all_pages(self):
        """R1 blind-review regression: DOCREADER_SCANNED_OCR_MAX_WORKERS=1 on >=2-page scanned PDF must OCR every page."""
        three_page_scan = _letter_scanned_pdf(3)
        single_worker_cfg = replace(CONFIG, scanned_ocr_max_workers=1)
        seen_pages = []

        def fake_ocr(_jpeg_bytes, *, page_index=0):
            seen_pages.append(page_index)
            return [
                {
                    "text": f"单Worker第{page_index + 1}页扫描识别内容",
                    "bbox": [0.10, 0.20, 0.65, 0.25],
                }
            ]

        with (
            patch.object(pdf_parser, "CONFIG", single_worker_cfg),
            patch(
                "docreader.scanned_ocr_worker.ocr_scanned_jpeg_isolated",
                side_effect=fake_ocr,
            ),
        ):
            doc = PDFParser(
                file_name="three_pages_w1.pdf",
                file_type="pdf",
                pdf_force_scanned=True,
            ).parse_into_text(three_page_scan)

        self.assertEqual(seen_pages, [0, 1, 2])
        self.assertIn("单Worker第1页扫描识别内容", doc.content)
        self.assertIn("单Worker第2页扫描识别内容", doc.content)
        self.assertIn("单Worker第3页扫描识别内容", doc.content)


if __name__ == "__main__":
    unittest.main()
