"""Regression tests for Complex Chinese Government/Enterprise POC Enhancements (Task 206 / A112)."""

import io
import unittest
from types import SimpleNamespace
from unittest.mock import MagicMock, patch

import numpy as np
from docx import Document as WordDocument

import docreader.parser.image_preprocess as image_preprocess
import docreader.parser.pdf_parser as pdf_parser
from docreader.parser.docx_merge import DOCX_CELL_PIPE_SENTINEL, escape_table_cell_pipes_docx
from docreader.parser.image_preprocess import ocr_scanned_page_lines, suppress_red_seal_and_watermark
from docreader.parser.markitdown_parser import StdMarkitdownParser
from docreader.parser.pdf_parser import (
    _propagate_cross_page_table_headers,
    _reconstruct_pdf_markdown_tables,
)
from docreader.parser.source_locator import locate_lines
from docreader.splitter.splitter import TextSplitter


class ComplexChinesePOCTest(unittest.TestCase):
    def test_docx_table_cell_pipes_stay_escaped_in_markitdown(self):
        doc = WordDocument()
        tbl = doc.add_table(rows=2, cols=3)
        tbl.cell(0, 0).text = "职级"
        tbl.cell(0, 1).text = "适用城市"
        tbl.cell(0, 2).text = "标准(元)"
        tbl.cell(1, 0).text = "P6"
        tbl.cell(1, 1).text = "一线（北|上|广|深）"
        tbl.cell(1, 2).text = "650.00"
        buf = io.BytesIO()
        doc.save(buf)

        rewritten = escape_table_cell_pipes_docx(buf.getvalue())
        self.assertNotEqual(rewritten, buf.getvalue())

        parsed = StdMarkitdownParser(file_name="travel.docx", file_type="docx").parse_into_text(
            buf.getvalue()
        )
        self.assertNotIn(DOCX_CELL_PIPE_SENTINEL, parsed.content)
        self.assertIn(r"一线（北\|上\|广\|深）", parsed.content)

    def test_red_seal_suppression_erases_seal_over_white_and_keeps_dark_strokes(self):
        # White paper (250, 250, 250), pure red seal over paper (BGR: 85, 80, 225),
        # and red seal alpha-blended over black text stroke (BGR: 28, 25, 165).
        img = np.full((64, 64, 3), 250, dtype=np.uint8)
        img[10:50, 10:50] = [85, 80, 225]
        img[26:32, 20:40] = [28, 25, 165]

        cleaned = suppress_red_seal_and_watermark(img)
        seal_paper_luma = float(cleaned[15, 15].mean())
        seal_stroke_luma = float(cleaned[28, 30].mean())
        self.assertGreater(seal_paper_luma, 235.0, "red seal over white paper should lift near white")
        self.assertLess(seal_stroke_luma, 110.0, "black text stroke beneath red seal must stay dark")

    def test_cross_page_table_header_propagation_restores_real_column_headers(self):
        page1 = (
            "2026年度预算表\n\n"
            "| 中心 | 编码 | 金额(万元) |\n"
            "| --- | --- | --- |\n"
            "| 研发中心 | RD-001 | 120.00 |"
        )
        # Page 2 continuation table initially treated its first data row as header
        page2 = (
            "| 供应链中心 | SC-002 | 260.00 |\n"
            "| --- | --- | --- |\n"
            "| 财务中心 | AF-003 | 90.00 |"
        )
        merged = _propagate_cross_page_table_headers([page1, page2], ["text", "text"])
        p2_lines = merged[1].splitlines()
        self.assertEqual(p2_lines[0], "| 中心 | 编码 | 金额(万元) |")
        self.assertEqual(p2_lines[1], "| --- | --- | --- |")
        self.assertEqual(p2_lines[2], "| 供应链中心 | SC-002 | 260.00 |")
        self.assertEqual(p2_lines[3], "| 财务中心 | AF-003 | 90.00 |")

    def test_five_level_chinese_policy_breadcrumb_and_no_orphan_heading(self):
        policy_text = (
            "第一章 总则\n"
            "第一节 适用范围\n"
            "第一条 本制度适用于集团总部与下属研发事业部全体员工，规范采购寻源与合同审批全流程。\n\n"
            "第二章 采购审批规范\n"
            "第一节 分级寻源标准\n"
            "第十二条 单笔采购预算在50万元以上的项目必须执行集中招标程序。\n"
            + "（一）经办部门应当提交完整立项背景说明、技术参数书与至少三家供应商客观比选报告，严禁拆分合同规避集中招标；\n" * 4
            + "（二）审计监察部按季度开展100%穿透式抽检并留存电子归档记录。\n"
            "第三章 附则\n"
            "第十三条 本制度自发布之日起施行。"
        )
        splitter = TextSplitter(chunk_size=220, chunk_overlap=30)
        chunks = [ck[2] for ck in splitter.split_text(policy_text)]
        deep_chunks = [c for c in chunks if "100%穿透式抽检" in c]
        self.assertTrue(deep_chunks, "expected deep sub-item chunk")
        self.assertIn("第二章 采购审批规范", deep_chunks[0])
        self.assertIn("第一节 分级寻源标准", deep_chunks[0])
        self.assertIn("第十二条", deep_chunks[0])

        for c in chunks:
            non_empty = [ln.strip() for ln in c.splitlines() if ln.strip()]
            self.assertNotEqual(non_empty[-1], "第三章 附则", "bare chapter heading must not sit orphaned at chunk tail")

    def test_source_locator_places_heading_even_when_phrase_reappears_in_prose(self):
        page_text = "# 第一章 总则\n本办法依据第一章总则及公司章程制定。"
        hits = locate_lines(page_text, ["第一章 总则", "本办法依据第一章总则及公司章程制定。"])
        self.assertEqual(hits[0], 0)
        self.assertIsNotNone(hits[1])

    def test_splitter_reuse_resets_headers_and_emits_no_ghost_or_contaminated_chunks(self):
        splitter = TextSplitter(chunk_size=180, chunk_overlap=40)
        doc_a = (
            "第一章 甲制度总则\n"
            "第一条 甲制度专用于供应链保密审查管理，所有供应商准入均须签署保密承诺书。\n"
            + "（一）保密承诺书有效期不少于五年并纳入档案室集中保管；\n" * 4
            + "第二章 甲制度附则\n"
            "第二条 本甲制度自印发之日起执行。"
        )
        chunks_a = splitter.split_text(doc_a)
        self.assertTrue(chunks_a)
        for start, end, txt in chunks_a:
            self.assertGreater(end, start, f"chunk must never be synthetic-only (start==end): {txt!r}")
        chap2_chunks = [txt for _, _, txt in chunks_a if "第二章 甲制度附则" in txt]
        self.assertTrue(chap2_chunks)
        for c in chap2_chunks:
            self.assertNotIn("保密承诺书有效期不少于五年", c.split("第二章 甲制度附则")[0])

        # Reusing the exact same splitter instance on plain prose must NOT leak Doc A's headers
        doc_b = "这是一份没有任何章节标题的会议纪要，讨论了季度服务器扩容计划与值班安排。" * 5
        chunks_b = splitter.split_text(doc_b)
        for start, end, txt in chunks_b:
            self.assertGreater(end, start)
            self.assertNotIn("甲制度总则", txt)
            self.assertNotIn("甲制度附则", txt)

    def test_two_column_prose_layout_is_rejected_by_table_reconstructor(self):
        def build_line_chars(text: str, x0: float, y0: float, cw: float = 11.0, h: float = 12.0):
            return [
                {"ch": ch, "x0": x0 + idx * cw, "x1": x0 + (idx + 1) * cw, "y0": y0, "y1": y0 + h}
                for idx, ch in enumerate(text)
            ]

        left_lines = [
            "本年度集团数字化转型工作围绕数据治理展开。",
            "各事业部应当严格落实主数据统一编码规范；",
            "按月开展跨系统接口巡检与日志留存核查工作。",
            "对于未通过安全基线评估的系统一律暂缓上线。",
        ]
        right_lines = [
            "信息安全委员会负责统筹全集团网络安全演练。",
            "每季度至少组织一次红蓝对抗与应急响应复盘；",
            "发现高危漏洞须在二十四小时内完成闭环修复。",
            "重大变更操作必须经过双人复核并留存审计记录。",
        ]
        chars = []
        for row_i, (lt, rt) in enumerate(zip(left_lines, right_lines)):
            y = 700.0 - row_i * 22.0
            chars.extend(build_line_chars(lt, 40.0, y))
            chars.extend(build_line_chars(rt, 320.0, y))

        dummy_page = MagicMock()
        dummy_page.get_textpage.return_value = MagicMock()

        # 1) Pure two-column prose -> rejected via _split_columns prose guard
        with patch.object(pdf_parser, "_page_chars", return_value=(chars, 595.0)):
            md, boxes = _reconstruct_pdf_markdown_tables(dummy_page, None)
            self.assertIsNone(md)
            self.assertEqual(boxes, [])

        # 2) Spanning header + two-column prose -> rejected via secondary prose-block guard
        spanning_chars = build_line_chars("集团数字化转型与网络安全双栏简报（2026年第一期）", 80.0, 760.0, cw=15.0) + chars
        with patch.object(pdf_parser, "_page_chars", return_value=(spanning_chars, 595.0)):
            md2, boxes2 = _reconstruct_pdf_markdown_tables(dummy_page, None)
            self.assertIsNone(md2)
            self.assertEqual(boxes2, [])

    def test_ocr_scanned_page_lines_runs_single_inference_when_upright(self):
        img = np.full((160, 320, 3), 250, dtype=np.uint8)
        fake_boxes = [
            [[20.0, 30.0], [260.0, 30.0], [260.0, 48.0], [20.0, 48.0]],
            [[20.0, 65.0], [250.0, 65.0], [250.0, 83.0], [20.0, 83.0]],
            [[20.0, 100.0], [240.0, 100.0], [240.0, 118.0], [20.0, 118.0]],
        ]
        fake_res = SimpleNamespace(
            boxes=fake_boxes,
            txts=["第一条 预算审批管理", "第二条 归档留痕要求", "批复金额：326.50万元"],
            scores=[0.96, 0.95, 0.98],
        )
        fake_engine = MagicMock(return_value=fake_res)
        with patch.object(image_preprocess, "_engine", return_value=fake_engine):
            lines = ocr_scanned_page_lines(img)
        self.assertEqual(fake_engine.call_count, 1, "upright page must not run RapidOCR twice")
        self.assertEqual(len(lines), 3)
        self.assertIn("326.50万元", lines[2]["text"])

    def test_scanned_ocr_isolated_worker_runs_out_of_process(self):
        from PIL import Image, ImageDraw
        from docreader.scanned_ocr_worker import close_scanned_ocr_runner, ocr_scanned_jpeg_isolated

        canvas = Image.new("RGB", (640, 240), (255, 255, 255))
        draw = ImageDraw.Draw(canvas)
        draw.text((40, 60), "LX-2026-0903", fill=(10, 10, 10))
        draw.text((40, 120), "BUDGET 326.50", fill=(10, 10, 10))
        buf = io.BytesIO()
        canvas.save(buf, format="JPEG", quality=92)
        try:
            lines = ocr_scanned_jpeg_isolated(buf.getvalue())
            joined = " ".join(item["text"] for item in lines)
            self.assertIn("2026", joined)
            self.assertIn("326.50", joined)
        finally:
            close_scanned_ocr_runner()


if __name__ == "__main__":
    unittest.main()
