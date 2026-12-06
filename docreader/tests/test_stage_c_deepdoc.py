"""Stage C (Task 217 / A123) unit tests for Deep Document Intelligence 2.0:
1. Red-header (`红头文件`) pure-red horizontal title preservation vs circular red seal suppression;
2. Two-column XY-cut reading-order recovery;
3. Scanned wireless/bordered 3-col and 2-col KV table GFM reconstruction;
4. 5-level Chinese policy hierarchy (`章 -> 节 -> 条 -> 一、 -> （一）/第X款`).
"""

from __future__ import annotations

import unittest
import cv2
import numpy as np

from docreader.parser.image_preprocess import suppress_red_seal_and_watermark
from docreader.parser.table_structure import (
    reconstruct_scanned_tables_from_ocr_items,
    reorder_two_column_ocr_items,
)
from docreader.splitter.header_hook import HeaderTracker


class TestStageCDeepDocV2(unittest.TestCase):
    def test_red_header_banner_preserved_while_circular_seal_suppressed(self):
        # White A4-ratio canvas (800 x 600)
        img = np.full((800, 600, 3), 255, dtype=np.uint8)
        # 1. Pure-red horizontal `红头文件` title blocks at y=70..105 across x=120..480 (w=360, h=35, aspect=10.3)
        for x0 in range(120, 460, 42):
            cv2.rectangle(img, (x0, 72), (x0 + 30, 104), (15, 20, 230), thickness=-1)
        # 2. Circular red official seal at y=460..600, x=340..480 (w=140, h=140, aspect=1.0)
        cv2.circle(img, (410, 530), 68, (20, 25, 225), thickness=8)

        cleaned = suppress_red_seal_and_watermark(img)
        # Red-header pixels at (130, 85) MUST remain vivid red (R - B >= 150)
        b_hdr, g_hdr, r_hdr = [int(v) for v in cleaned[85, 130]]
        self.assertGreater(r_hdr - b_hdr, 150, f"expected red-header pixel preserved, got BGR=({b_hdr},{g_hdr},{r_hdr})")

        # Circular seal ring pixel at (410, 463) MUST be lifted to neutral grey/white (R == G == B)
        b_seal, g_seal, r_seal = [int(v) for v in cleaned[463, 410]]
        self.assertEqual(b_seal, g_seal)
        self.assertEqual(g_seal, r_seal)
        self.assertGreater(r_seal, 180)

    def test_two_column_xy_cut_reading_order_recovery(self):
        # Interleaved Y coordinates from a two-column bulletin with a spanning title
        raw_items = [
            {"text": "2026 年度金融科技研究公报", "wx0": 120.0, "wx1": 680.0, "wyc": 60.0, "wh": 24.0, "bbox": [0.15, 0.05, 0.85, 0.08]},
            {"text": "左栏第一行：核心架构演进。", "wx0": 60.0, "wx1": 350.0, "wyc": 140.0, "wh": 16.0, "bbox": [0.08, 0.14, 0.44, 0.16]},
            {"text": "右栏第一行：风险合规展望。", "wx0": 430.0, "wx1": 730.0, "wyc": 142.0, "wh": 16.0, "bbox": [0.54, 0.14, 0.91, 0.16]},
            {"text": "左栏第二行：分布式检索加速。", "wx0": 60.0, "wx1": 355.0, "wyc": 180.0, "wh": 16.0, "bbox": [0.08, 0.18, 0.44, 0.20]},
            {"text": "右栏第二行：多租户零信任隔离。", "wx0": 430.0, "wx1": 735.0, "wyc": 182.0, "wh": 16.0, "bbox": [0.54, 0.18, 0.92, 0.20]},
            {"text": "左栏第三行：低延迟二跳重排。", "wx0": 60.0, "wx1": 348.0, "wyc": 220.0, "wh": 16.0, "bbox": [0.08, 0.22, 0.43, 0.24]},
            {"text": "右栏第三行：全链路可观测指标。", "wx0": 430.0, "wx1": 728.0, "wyc": 222.0, "wh": 16.0, "bbox": [0.54, 0.22, 0.91, 0.24]},
        ]
        reordered = reorder_two_column_ocr_items(raw_items, 800.0)
        self.assertIsNotNone(reordered)
        texts = [it["text"] for it in reordered]
        self.assertEqual(
            texts,
            [
                "2026 年度金融科技研究公报",
                "左栏第一行：核心架构演进。",
                "左栏第二行：分布式检索加速。",
                "左栏第三行：低延迟二跳重排。",
                "右栏第一行：风险合规展望。",
                "右栏第二行：多租户零信任隔离。",
                "右栏第三行：全链路可观测指标。",
            ],
        )

    def test_scanned_wireless_and_two_col_kv_table_reconstruction(self):
        # 3-column wireless budget table
        items_3col = [
            {"text": "科目", "wx0": 50.0, "wx1": 120.0, "wyc": 100.0, "wh": 16.0, "bbox": [0.06, 0.10, 0.15, 0.12]},
            {"text": "预算额", "wx0": 260.0, "wx1": 340.0, "wyc": 101.0, "wh": 16.0, "bbox": [0.32, 0.10, 0.42, 0.12]},
            {"text": "执行率", "wx0": 480.0, "wx1": 560.0, "wyc": 100.0, "wh": 16.0, "bbox": [0.60, 0.10, 0.70, 0.12]},
            {"text": "算力租赁", "wx0": 50.0, "wx1": 140.0, "wyc": 140.0, "wh": 16.0, "bbox": [0.06, 0.14, 0.18, 0.16]},
            {"text": "180万元", "wx0": 262.0, "wx1": 345.0, "wyc": 141.0, "wh": 16.0, "bbox": [0.33, 0.14, 0.43, 0.16]},
            {"text": "96.5%", "wx0": 482.0, "wx1": 545.0, "wyc": 140.0, "wh": 16.0, "bbox": [0.60, 0.14, 0.68, 0.16]},
        ]
        tbl_3 = reconstruct_scanned_tables_from_ocr_items(items_3col, 800.0, 16.0)
        self.assertIsNotNone(tbl_3)
        md_3 = "\n".join(x["text"] for x in tbl_3)
        self.assertIn("| 科目 | 预算额 | 执行率 |", md_3)
        self.assertIn("| --- | --- | --- |", md_3)
        self.assertIn("| 算力租赁 | 180万元 | 96.5% |", md_3)

        # 2-column key-value contract summary table
        items_2col = [
            {"text": "合同编号", "wx0": 60.0, "wx1": 150.0, "wyc": 100.0, "wh": 16.0, "bbox": [0.08, 0.10, 0.19, 0.12]},
            {"text": "HT-2026-091", "wx0": 240.0, "wx1": 410.0, "wyc": 100.0, "wh": 16.0, "bbox": [0.30, 0.10, 0.51, 0.12]},
            {"text": "签约乙方", "wx0": 60.0, "wx1": 150.0, "wyc": 140.0, "wh": 16.0, "bbox": [0.08, 0.14, 0.19, 0.16]},
            {"text": "风帆智算科技有限公司", "wx0": 240.0, "wx1": 460.0, "wyc": 140.0, "wh": 16.0, "bbox": [0.30, 0.14, 0.58, 0.16]},
            {"text": "合同总额", "wx0": 60.0, "wx1": 150.0, "wyc": 180.0, "wh": 16.0, "bbox": [0.08, 0.18, 0.19, 0.20]},
            {"text": "人民币 512.00 万元", "wx0": 240.0, "wx1": 430.0, "wyc": 180.0, "wh": 16.0, "bbox": [0.30, 0.18, 0.54, 0.20]},
        ]
        tbl_2 = reconstruct_scanned_tables_from_ocr_items(items_2col, 800.0, 16.0)
        self.assertIsNotNone(tbl_2)
        md_2 = "\n".join(x["text"] for x in tbl_2)
        self.assertIn("| 合同编号 | HT-2026-091 |", md_2)
        self.assertIn("| 合同总额 | 人民币 512.00 万元 |", md_2)

    def test_five_level_chinese_policy_breadcrumb_tree(self):
        ht = HeaderTracker()
        ht.update("第三章 采购审批管理\n第二节 集中招标细则\n第十二条 评审标准\n一、技术评分项\n（二）国产化信创适配加分")
        bc = ht.get_cn_policy_breadcrumb()
        self.assertEqual(
            bc,
            "[章节上下文：第三章 采购审批管理 > 第二节 集中招标细则 > 第十二条 评审标准 > 一、技术评分项 > （二）国产化信创适配加分]\n",
        )
        # Advancing to a new clause resets levels 4 & 5 cleanly
        ht.update("第十三条 商务评分\n第一款 报价偏离度计算")
        self.assertEqual(
            ht.get_cn_policy_breadcrumb(),
            "[章节上下文：第三章 采购审批管理 > 第二节 集中招标细则 > 第十三条 商务评分 > 第一款 报价偏离度计算]\n",
        )


if __name__ == "__main__":
    unittest.main()
