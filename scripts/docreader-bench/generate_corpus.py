#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""Deterministic 27-document Chinese Government/Enterprise POC Benchmark Generator (Task 206 / A112).

Generates 27 realistic multi-page binary documents (.pdf and .docx) + manifest.json:
  - 9 cross-page & merged-cell table documents (table_01..table_09: 4 DOCX + 5 PDF)
  - 9 red-stamped / watermarked / skewed scanned & hybrid PDFs (stamp_01..stamp_09: 9 PDF)
  - 9 five-level nested Chinese regulation documents (policy_01..policy_09: 5 PDF + 4 DOCX)

Runs cleanly inside the docreader Python environment (uses python-docx, Pillow, cv2,
numpy, pypdfium2, pypdf, and LibreOffice Writer for native PDF layout generation).
"""

from __future__ import annotations

import argparse
import io
import json
import math
import os
import shutil
import subprocess
import tempfile
from pathlib import Path
from typing import Any

import cv2
import numpy as np
from docx import Document as DocxDocument
from docx.enum.table import WD_TABLE_ALIGNMENT
from docx.enum.text import WD_ALIGN_PARAGRAPH
from docx.oxml import OxmlElement
from docx.oxml.ns import qn
from docx.shared import Cm, Pt, RGBColor
from PIL import Image, ImageDraw, ImageFont
import pypdfium2 as pdfium


# ---------------------------------------------------------------------------
# Font discovery (Linux Debian/Bookworm & Windows fallback)
# ---------------------------------------------------------------------------
def _find_cjk_font_path() -> str:
    candidates = [
        "/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc",
        "/usr/share/fonts/truetype/wqy/wqy-microhei.ttc",
        "/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
        "/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
        "/usr/share/fonts/truetype/arphic/uming.ttc",
        "/usr/share/fonts/truetype/droid/DroidSansFallbackFull.ttf",
        r"C:\Windows\Fonts\msyh.ttc",
        r"C:\Windows\Fonts\simhei.ttf",
        r"C:\Windows\Fonts\simsun.ttc",
    ]
    for p in candidates:
        if os.path.isfile(p):
            return p
    # Search /usr/share/fonts for any ttc/ttf
    for root in ("/usr/share/fonts", "/usr/local/share/fonts"):
        if os.path.isdir(root):
            for dirpath, _, filenames in os.walk(root):
                for fn in filenames:
                    if fn.lower().endswith((".ttc", ".ttf", ".otf")) and any(
                        k in fn.lower() for k in ("cjk", "wqy", "hei", "song", "noto", "uming", "ukai", "fallback")
                    ):
                        return os.path.join(dirpath, fn)
    return ""


def _set_east_asia_font(run, font_name: str = "SimSun", size_pt: float = 10.5, bold: bool = False) -> None:
    run.font.name = font_name
    run.font.size = Pt(size_pt)
    run.bold = bold
    rpr = run._element.get_or_add_rPr()
    rfonts = rpr.find(qn("w:rFonts"))
    if rfonts is None:
        rfonts = OxmlElement("w:rFonts")
        rpr.append(rfonts)
    rfonts.set(qn("w:eastAsia"), font_name)


def _add_para(doc: DocxDocument, text: str, size_pt: float = 11.0, bold: bool = False, align=None, space_after: float = 4.0):
    p = doc.add_paragraph()
    if align is not None:
        p.alignment = align
    p.paragraph_format.space_after = Pt(space_after)
    p.paragraph_format.space_before = Pt(2.0)
    run = p.add_run(text)
    _set_east_asia_font(run, size_pt=size_pt, bold=bold)
    return p


def _docx_to_pdf(docx_bytes: bytes, workdir: Path, stem: str) -> bytes:
    """Convert DOCX bytes to native PDF via LibreOffice headless (or fallback canvas renderer)."""
    in_path = workdir / f"{stem}.docx"
    out_pdf = workdir / f"{stem}.pdf"
    in_path.write_bytes(docx_bytes)
    soffice = shutil.which("libreoffice") or shutil.which("soffice")
    if soffice:
        profile_dir = workdir / f"lo_profile_{stem}"
        profile_uri = profile_dir.resolve().as_uri()
        cmd = [
            soffice,
            f"-env:UserInstallation={profile_uri}",
            "--headless",
            "--convert-to",
            "pdf",
            "--outdir",
            str(workdir),
            str(in_path),
        ]
        proc = subprocess.run(cmd, capture_output=True, text=True, timeout=90)
        if proc.returncode == 0 and out_pdf.is_file():
            return out_pdf.read_bytes()
    raise RuntimeError("LibreOffice is required to render native benchmark PDFs")


# ---------------------------------------------------------------------------
# Red Official Seal & Diagonal Watermark Compositor
# ---------------------------------------------------------------------------
def _draw_red_official_seal(
    page_rgba: Image.Image,
    center_xy: tuple[int, int],
    radius: int,
    company_name: str,
    seal_title: str,
    font_path: str,
) -> Image.Image:
    overlay = Image.new("RGBA", page_rgba.size, (255, 255, 255, 0))
    draw = ImageDraw.Draw(overlay)
    cx, cy = center_xy
    seal_rgb = (216, 26, 32)
    alpha = 192  # realistic semi-translucent red stamp ink overlapping black text!

    # Outer thick ring & inner thin ring
    draw.ellipse(
        [cx - radius, cy - radius, cx + radius, cy + radius],
        outline=(*seal_rgb, alpha),
        width=max(4, radius // 22),
    )
    inner_r = int(radius * 0.91)
    draw.ellipse(
        [cx - inner_r, cy - inner_r, cx + inner_r, cy + inner_r],
        outline=(*seal_rgb, alpha - 25),
        width=max(2, radius // 48),
    )

    # Center 5-pointed star
    star_r = radius * 0.26
    star_pts = []
    for k in range(10):
        ang = -math.pi / 2 + k * math.pi / 5
        r_cur = star_r if k % 2 == 0 else star_r * 0.40
        star_pts.append((cx + r_cur * math.cos(ang), cy + r_cur * math.sin(ang)))
    draw.polygon(star_pts, fill=(*seal_rgb, alpha - 10))

    try:
        font_top = ImageFont.truetype(font_path, max(16, int(radius * 0.16))) if font_path else ImageFont.load_default()
        font_sub = ImageFont.truetype(font_path, max(15, int(radius * 0.15))) if font_path else ImageFont.load_default()
    except Exception:
        font_top = ImageFont.load_default()
        font_sub = ImageFont.load_default()

    # Draw company name along upper arc
    n_chars = len(company_name)
    if n_chars > 0:
        span_deg = min(210.0, 22.0 * n_chars)
        start_deg = -90.0 - span_deg / 2.0
        step_deg = span_deg / max(1, n_chars - 1) if n_chars > 1 else 0.0
        arc_r = radius * 0.68
        for idx, ch in enumerate(company_name):
            deg = start_deg + idx * step_deg
            rad = math.radians(deg)
            tx = int(cx + arc_r * math.cos(rad))
            ty = int(cy + arc_r * math.sin(rad))
            draw.text((tx - 9, ty - 9), ch, fill=(*seal_rgb, alpha), font=font_top)

    # Draw seal title horizontally below star
    bbox = draw.textbbox((0, 0), seal_title, font=font_sub)
    tw = bbox[2] - bbox[0]
    draw.text((cx - tw // 2, int(cy + radius * 0.36)), seal_title, fill=(*seal_rgb, alpha), font=font_sub)
    return Image.alpha_composite(page_rgba, overlay)


def _apply_watermark_and_scan_effects(
    pil_rgb: Image.Image,
    *,
    watermark_text: str,
    font_path: str,
    seal_specs: list[tuple[tuple[float, float], str, str]],
    skew_deg: float,
    seed: int,
) -> Image.Image:
    rng = np.random.default_rng(seed)
    rgba = pil_rgb.convert("RGBA")
    w, h = rgba.size

    # 1. Diagonal semi-transparent grey watermark grid
    wm_layer = Image.new("RGBA", (w, h), (255, 255, 255, 0))
    wm_draw = ImageDraw.Draw(wm_layer)
    try:
        wm_font = ImageFont.truetype(font_path, max(26, w // 36)) if font_path else ImageFont.load_default()
    except Exception:
        wm_font = ImageFont.load_default()

    tile = Image.new("RGBA", (560, 260), (255, 255, 255, 0))
    tdraw = ImageDraw.Draw(tile)
    tdraw.text((30, 110), watermark_text, fill=(165, 168, 174, 68), font=wm_font)
    rot_tile = tile.rotate(28, expand=True, resample=Image.Resampling.BICUBIC)
    for y in range(-100, h + 200, 340):
        for x in range(-100, w + 200, 540):
            wm_layer.alpha_composite(rot_tile, (x, y))
    rgba = Image.alpha_composite(rgba, wm_layer)

    # 2. Red official seal(s) overlapping target regions
    seal_r = max(95, min(w, h) // 10)
    for (fx, fy), comp, title in seal_specs:
        rgba = _draw_red_official_seal(
            rgba,
            (int(w * fx), int(h * fy)),
            seal_r,
            comp,
            title,
            font_path,
        )

    rgb = rgba.convert("RGB")
    arr = np.array(rgb, dtype=np.float32)

    # 3. Subtle off-white paper tint + sensor noise
    noise = rng.normal(0.0, 3.2, size=arr.shape).astype(np.float32)
    arr = np.clip(arr * 0.985 + noise, 0, 255).astype(np.uint8)

    # 4. Slight scanner skew
    if abs(skew_deg) > 0.05:
        mat = cv2.getRotationMatrix2D((w / 2.0, h / 2.0), skew_deg, 1.0)
        arr = cv2.warpAffine(
            arr,
            mat,
            (w, h),
            flags=cv2.INTER_LINEAR,
            borderMode=cv2.BORDER_CONSTANT,
            borderValue=(250, 250, 248),
        )
    return Image.fromarray(arr)


def _rasterize_pdf_pages(pdf_bytes: bytes, dpi: int = 200) -> list[Image.Image]:
    doc = pdfium.PdfDocument(pdf_bytes)
    scale = dpi / 72.0
    pages: list[Image.Image] = []
    try:
        for i in range(len(doc)):
            page = doc[i]
            bmp = page.render(scale=scale)
            pages.append(bmp.to_pil().convert("RGB"))
            page.close()
    finally:
        doc.close()
    return pages


def _images_to_scanned_pdf(images: list[Image.Image]) -> bytes:
    buf = io.BytesIO()
    first, rest = images[0].convert("RGB"), [im.convert("RGB") for im in images[1:]]
    first.save(buf, format="PDF", resolution=200.0, save_all=True, append_images=rest)
    return buf.getvalue()


def _build_hybrid_pdf(native_pdf_bytes: bytes, scanned_page_img: Image.Image) -> bytes:
    from pypdf import PdfReader, PdfWriter

    writer = PdfWriter()
    r1 = PdfReader(io.BytesIO(native_pdf_bytes))
    writer.add_page(r1.pages[0])
    scan_bytes = _images_to_scanned_pdf([scanned_page_img])
    r2 = PdfReader(io.BytesIO(scan_bytes))
    writer.add_page(r2.pages[0])
    out = io.BytesIO()
    writer.write(out)
    return out.getvalue()


# ---------------------------------------------------------------------------
# Category 1: 9 Cross-Page & Merged-Cell Table Documents
# ---------------------------------------------------------------------------
TABLE_SPECS: list[dict[str, Any]] = [
    {
        "id": "table_01",
        "stem": "table_01_group_budget_approval",
        "formats": ["docx", "pdf"],
        "title": "2026年度风帆集团采购预算与分级审批限额矩阵表",
        "group_header": ("预算归属中心", "采购科目编码", "立项科目名称", "分级审批限额（万元）", 3),
        "columns": ["预算归属中心", "采购科目编码", "立项科目名称", "部门总监上限", "分管副总上限", "总经理终审线"],
        "centers": [
            ("研发技术中心", "RD", "信创算力服务器扩容", 50, 200, 500),
            ("研发技术中心", "RD", "大模型语料合规采购", 30, 120, 300),
            ("供应链管理中心", "SC", "精密模具年度框架集采", 80, 300, 800),
            ("供应链管理中心", "SC", "跨境物流保税仓租赁", 60, 250, 600),
            ("行政与财务中心", "AF", "总部园区弱电安防改造", 40, 150, 400),
            ("行政与财务中心", "AF", "年度审计与税务顾问服务", 25, 100, 260),
        ],
        "row_count": 38,
        "summary_total": "4,860.00",
        "key_row_probe": ("RD-035", "信创算力服务器扩容-批次35", "500.00"),
    },
    {
        "id": "table_03",
        "stem": "table_03_travel_reimbursement",
        "formats": ["docx", "pdf"],
        "title": "2026年度全国分城市等级差旅住宿与伙食补贴标准跨页明细表",
        "group_header": ("人员职级序列", "规则编号", "适用城市分级（北|上|广|深等）", "报销标准与超标核减率", 3),
        "columns": ["人员职级序列", "规则编号", "适用城市分级", "旺季住宿上限(元)", "日常住宿上限(元)", "伙食交通包干率"],
        "centers": [
            ("M1-M3管理序列", "TRV", "一线核心（北|上|广|深）", 980, 850, 95),
            ("M1-M3管理序列", "TRV", "新一线省会（杭|蓉|汉|宁）", 780, 680, 90),
            ("P5-P7专家序列", "TRV", "一线核心（北|上|广|深）", 750, 650, 88),
            ("P5-P7专家序列", "TRV", "地级市及县域驻场项目", 520, 450, 85),
            ("P1-P4骨干序列", "TRV", "一线核心（北|上|广|深）", 620, 550, 82),
        ],
        "row_count": 40,
        "summary_total": "26,400.00",
        "key_row_probe": ("TRV-036", "一线核心（北\\|上\\|广\\|深）", "620.00"),
    },
    {
        "id": "table_05",
        "stem": "table_05_vendor_kpi_matrix",
        "formats": ["docx", "pdf"],
        "title": "核心供应商季度绩效考核指标与红黄牌淘汰权重跨页表",
        "group_header": ("考核维度大类", "指标代码", "考核细项说明", "季度权重与扣分阈值", 3),
        "columns": ["考核维度大类", "指标代码", "考核细项说明", "标准权重(%)", "黄牌预警线", "红牌清退线"],
        "centers": [
            ("交付及时性维度", "KPI", "准时到货率与里程碑偏差", 35, 85, 70),
            ("质量合格率维度", "KPI", "到货批次一次抽检良率", 30, 92, 80),
            ("安全与保密合规", "KPI", "涉密驻场人员背景审查合规", 20, 98, 90),
            ("售后应急响应度", "KPI", "一级故障2小时内到场恢复率", 15, 95, 85),
        ],
        "row_count": 42,
        "summary_total": "100.00%",
        "key_row_probe": ("KPI-039", "涉密驻场人员背景审查合规-39", "90.00"),
    },
    {
        "id": "table_07",
        "stem": "table_07_it_asset_ledger",
        "formats": ["docx", "pdf"],
        "title": "政务云信创软硬件资产台账与原厂维保到期核查跨页表",
        "group_header": ("资产所属机房", "资产编号", "信创设备型号与用途", "采购原值与维保指标", 3),
        "columns": ["资产所属机房", "资产编号", "信创设备型号与用途", "采购原值(万元)", "年维保费率(%)", "SLA可用性承诺"],
        "centers": [
            ("张江核心主数据中心", "AST", "鲲鹏920双路数据库服务器", 168, 8, 99),
            ("张江核心主数据中心", "AST", "昇腾910B大模型推理一体机", 420, 10, 99),
            ("嘉定同城灾备机房", "AST", "分布式全闪存存储阵列柜", 260, 7, 99),
            ("嘉定同城灾备机房", "AST", "国密SM4万兆硬件防火墙", 95, 6, 99),
        ],
        "row_count": 38,
        "summary_total": "9,430.00",
        "key_row_probe": ("AST-034", "昇腾910B大模型推理一体机-34", "420.00"),
    },
    {
        "id": "table_09",
        "stem": "table_09_hr_salary_band",
        "formats": ["pdf"],
        "title": "集团岗位职级宽带薪酬中位值与年度绩效调薪上限跨页表",
        "group_header": None,
        "columns": ["职级通道", "职级代码", "标准岗位名称", "月薪中位值(元)", "S级调薪上限(%)"],
        "centers": [
            ("技术研发通道", "BAND", "高级系统架构师", 48000, 18),
            ("技术研发通道", "BAND", "AI算法平台工程师", 45000, 20),
            ("产品运营通道", "BAND", "政企解决方案专家", 38000, 16),
            ("职能合规通道", "BAND", "法务风控高级经理", 35000, 15),
        ],
        "row_count": 52,
        "summary_total": "1,660,000.00",
        "key_row_probe": ("BAND-049", "AI算法平台工程师-49", "45,000.00"),
    },
]


def _build_table_docx(spec: dict[str, Any]) -> tuple[bytes, dict[str, Any]]:
    doc = DocxDocument()
    for section in doc.sections:
        section.top_margin = Cm(1.8)
        section.bottom_margin = Cm(1.8)
        section.left_margin = Cm(1.6)
        section.right_margin = Cm(1.6)

    _add_para(doc, spec["title"], size_pt=15.0, bold=True, align=WD_ALIGN_PARAGRAPH.CENTER, space_after=8.0)
    _add_para(
        doc,
        f"制度表单编号：FF-TBL-2026-{spec['id'].upper()}    生效状态：现行受控    编制部门：集团经营管理部",
        size_pt=9.5,
        space_after=6.0,
    )

    cols = spec["columns"]
    ncols = len(cols)
    has_group = spec["group_header"] is not None
    total_rows = spec["row_count"] + (2 if has_group else 1) + 1  # headers + data + summary row

    tbl = doc.add_table(rows=total_rows, cols=ncols)
    tbl.alignment = WD_TABLE_ALIGNMENT.CENTER
    tbl.style = "Table Grid"

    row_cursor = 0
    if has_group:
        g0, g1, g2, g3_label, _span = spec["group_header"]
        r_top = tbl.rows[0]
        r_top.cells[0].text = g0
        r_top.cells[1].text = g1
        r_top.cells[2].text = g2
        merged_top = r_top.cells[3].merge(r_top.cells[ncols - 1])
        merged_top.text = g3_label
        row_cursor = 1

    r_hdr = tbl.rows[row_cursor]
    for ci, cname in enumerate(cols):
        r_hdr.cells[ci].text = cname
    # Merge vertical headers on first 3 columns if group header exists
    if has_group:
        for ci in range(3):
            tbl.rows[0].cells[ci].merge(tbl.rows[1].cells[ci])
            tbl.rows[0].cells[ci].text = cols[ci]
    row_cursor += 1

    centers = spec["centers"]
    expected_Fact_tokens: list[str] = list(cols)
    merged_dept_values: list[str] = []
    block_size = 3
    last_dept = None
    merge_start_row = None

    for idx in range(1, spec["row_count"] + 1):
        dept, prefix, item_name, v1, v2, *rest = centers[(idx - 1) % len(centers)]
        code = f"{prefix}-{idx:03d}"
        full_item = f"{item_name}-{idx:02d}" if "|" not in item_name else item_name
        r = tbl.rows[row_cursor]
        r.cells[0].text = dept
        r.cells[1].text = code
        r.cells[2].text = full_item
        if ncols == 6:
            v3 = rest[0]
            r.cells[3].text = f"{v1:,.2f}"
            r.cells[4].text = f"{v2:,.2f}"
            r.cells[5].text = f"{v3:,.2f}"
        else:
            r.cells[3].text = f"{v1:,.2f}"
            r.cells[4].text = f"{v2:.2f}%"

        if idx % block_size != 1 and merge_start_row is not None and last_dept == dept:
            tbl.rows[merge_start_row].cells[0].merge(r.cells[0])
            tbl.rows[merge_start_row].cells[0].text = dept
            merged_dept_values.append(dept)
        else:
            last_dept = dept
            merge_start_row = row_cursor

        if idx in (2, spec["row_count"] - 2, spec["row_count"]):
            expected_Fact_tokens.append(code)
        row_cursor += 1

    # Summary row with horizontal gridSpan across first (ncols - 1) columns!
    r_sum = tbl.rows[row_cursor]
    sum_cell = r_sum.cells[0].merge(r_sum.cells[ncols - 2])
    sum_cell.text = "年度预算汇总核定金额"
    r_sum.cells[ncols - 1].text = spec["summary_total"]

    for row in tbl.rows:
        for cell in row.cells:
            for p in cell.paragraphs:
                p.paragraph_format.space_before = Pt(1.5)
                p.paragraph_format.space_after = Pt(1.5)
                for run in p.runs:
                    _set_east_asia_font(run, size_pt=9.0)

    buf = io.BytesIO()
    doc.save(buf)
    meta = {
        "columns": cols,
        "expected_col_count": ncols,
        "summary_label": "年度预算汇总核定金额",
        "summary_total": spec["summary_total"],
        "expected_codes": expected_Fact_tokens,
        "merged_group_values": sorted(set(c[0] for c in centers)),
    }
    return buf.getvalue(), meta


# ---------------------------------------------------------------------------
# Category 2: 9 Stamped / Watermarked / Skewed Scanned & Hybrid PDFs
# ---------------------------------------------------------------------------
STAMP_SPECS: list[dict[str, Any]] = [
    {
        "id": "stamp_01",
        "filename": "stamp_01_contract_seal_amount.pdf",
        "mode": "scanned",
        "skew": 1.8,
        "title": "风帆集团信创云平台建设采购合同签章页",
        "seal": ("风帆科技集团有限公司", "合同专用章"),
        "watermark": "风帆集团内部受控合同 严禁外传",
        "pages": [
            [
                "合同编号：HT-2026-1108",
                "甲方（采购方）：风帆科技集团有限公司",
                "乙方（承建方）：华东数字基础设施股份有限公司",
                "第一条 项目名称：企业级知识中台与容灾算力底座建设项目。",
                "第二条 合同总价款：人民币壹佰叁拾捌万元整（小写：1380000元），含13%增值税专用发票。",
                "第三条 交付周期：自合同生效之日起45个自然日内完成私有化部署与初验。",
                "第四条 付款方式：合同签订后支付30%预付款，终验合格后支付60%，质保金10%。",
                "签署日期：2026年11月18日",
            ],
            [
                "附件一：服务级别协议（SLA）与违约责任约定",
                "1. 核心生产节点月度可用性不得低于99.95%，故障恢复RTO不超过30分钟。",
                "2. 乙方驻场工程师须签署《保密承诺书》，严禁私自导出甲方内部知识库数据。",
                "3. 履约保函编号：BH-2026-9921，担保金额人民币276000元。",
                "甲方授权代表签字：陈明远      乙方授权代表签字：周浩然",
            ],
        ],
        "expected_keywords": ["HT-2026-1108", "1380000", "2026年11月18日", "BH-2026-9921", "99.95%"],
        "citation_probes": [
            {"snippet": "HT-2026-1108", "expected_page": 1},
            {"snippet": "BH-2026-9921", "expected_page": 2},
        ],
    },
    {
        "id": "stamp_02",
        "filename": "stamp_02_redhead_notice_scan.pdf",
        "mode": "scanned",
        "skew": -2.1,
        "title": "风帆科技集团红头公文通知",
        "seal": ("风帆科技集团有限公司", "行政公章"),
        "watermark": "公文受控印发 2026",
        "pages": [
            [
                "发文字号：风帆政发2026第42号",
                "关于全面启用电子签章与IM零信任身份核验的通知",
                "各事业部、各职能部门：",
                "为落实政企客户数据安全防护要求，自2026年12月15日起全面启用IM渠道零信任身份门禁。",
                "一、所有外部合作方人员严禁在项目群内调用内部知识库问答机器人。",
                "二、员工岗位变动或离职冻结后，系统须在1秒内自动吊销访问令牌并记录审计。",
                "特此通知。",
                "签发日期：2026年12月01日",
            ],
        ],
        "expected_keywords": ["风帆政发2026第42号", "2026年12月15日", "零信任身份门禁", "2026年12月01日"],
        "citation_probes": [
            {"snippet": "2026年12月15日", "expected_page": 1},
        ],
    },
    {
        "id": "stamp_03",
        "filename": "stamp_03_hybrid_project_approval.pdf",
        "mode": "hybrid",
        "skew": 1.6,
        "title": "2026年度重点研发项目立项批复通知及盖章核准单",
        "seal": ("风帆集团投资评审委员会", "立项核准章"),
        "watermark": "投资评审受控文件",
        "pages": [
            [
                "第一章 立项背景与目标",
                "为攻克复杂中文跨页表格与带印章扫描文档的私有化解析难题，现报请集团投委会立项。",
                "项目牵头部门：人工智能平台研发部；项目负责人：林致远。",
                "实施周期：2026年第四季度至2027年第一季度，分两阶段完成全量政企POC验收。",
            ],
            [
                "集团投资评审委员会立项核准批复单（盖章扫描件）",
                "立项批复编号：LX-2026-0903",
                "核准研发专项预算：人民币326.50万元（专款专用，严禁挪用）",
                "阶段里程碑考核指标：跨页表格还原率不低于92%，印章覆盖字段召回率不低于90%。",
                "核准生效日期：2026年11月25日",
            ],
        ],
        "expected_keywords": ["人工智能平台研发部", "LX-2026-0903", "326.50万元", "2026年11月25日"],
        "citation_probes": [
            {"snippet": "人工智能平台研发部", "expected_page": 1},
            {"snippet": "LX-2026-0903", "expected_page": 2},
        ],
    },
    {
        "id": "stamp_04",
        "filename": "stamp_04_watermark_skew_audit.pdf",
        "mode": "scanned",
        "skew": 2.4,
        "title": "集团内控审计部专项合规整改通知书",
        "seal": ("风帆集团内控与审计监察部", "审计专用章"),
        "watermark": "内审绝密 严禁拍照外传",
        "pages": [
            [
                "审计整改单号：NS-2026-077",
                "被审计单位：华南区域交付中心",
                "审计发现问题：外包驻场测试账号未在合同到期后24小时内完成权限清退。",
                "限期整改要求：须于15个工作日内完成存量账号盘点并启用自动到期回收策略。",
                "整改第一责任人工号：FF-88021",
                "复核截止日期：2026年12月28日",
            ],
        ],
        "expected_keywords": ["NS-2026-077", "15个工作日", "FF-88021", "2026年12月28日"],
        "citation_probes": [
            {"snippet": "NS-2026-077", "expected_page": 1},
        ],
    },
    {
        "id": "stamp_05",
        "filename": "stamp_05_hybrid_bid_award.pdf",
        "mode": "hybrid",
        "skew": -1.7,
        "title": "集团公开招标中标结果通知书与评标委员会签章页",
        "seal": ("风帆集团招标采购管理中心", "招标专用章"),
        "watermark": "招标采购受控档案",
        "pages": [
            [
                "招标项目名称：2026年度私有云安全态势感知与日志审计系统采购",
                "招标方式：国内公开招标；评标办法：综合评分法。",
                "公示期说明：自本公示发布之日起5个工作日内无异议则正式签发中标通知书。",
            ],
            [
                "中标核定与签章确认单",
                "中标通知书编号：ZB-2026-117",
                "中标供应商全称：北京网御星云信息技术有限公司",
                "最终核定中标含税金额：人民币512.80万元",
                "质保服务期限：自终验合格之日起36个月免费原厂维保。",
            ],
        ],
        "expected_keywords": ["综合评分法", "ZB-2026-117", "512.80万元", "36个月"],
        "citation_probes": [
            {"snippet": "综合评分法", "expected_page": 1},
            {"snippet": "ZB-2026-117", "expected_page": 2},
        ],
    },
    {
        "id": "stamp_06",
        "filename": "stamp_06_finance_voucher_seal.pdf",
        "mode": "scanned",
        "skew": 1.4,
        "title": "大额资金对外支付审批核准单",
        "seal": ("风帆科技集团财务共享中心", "财务专用章"),
        "watermark": "财务核心凭证 严禁复制",
        "pages": [
            [
                "付款申请单号：FK-20261201-09",
                "付款事由：支付张江算力机房年度机柜租用及专线带宽年费",
                "本次核准实付金额：人民币845000元",
                "收款方开户银行：中国工商银行上海张江高科技园区支行",
                "预算科目代码：CAPEX-2026-DC04",
            ],
        ],
        "expected_keywords": ["FK-20261201-09", "845000", "张江高科技园区支行", "CAPEX-2026-DC04"],
        "citation_probes": [
            {"snippet": "FK-20261201-09", "expected_page": 1},
        ],
    },
    {
        "id": "stamp_07",
        "filename": "stamp_07_quality_cert_scan.pdf",
        "mode": "scanned",
        "skew": -1.9,
        "title": "信息系统网络安全等级保护三级备案回执",
        "seal": ("信息安全等级保护测评中心", "备案核准章"),
        "watermark": "网络安全等保备案件",
        "pages": [
            [
                "等保备案证明编号：DJBH-310115-2026088",
                "备案系统名称：风帆企业级多智能体协同办公平台V1.0",
                "核定安全保护等级：第三级（监督保护级）",
                "年度复测综合得分：93.5分（高分通过，零高危漏洞）",
                "证书有效期至：2029年11月30日",
            ],
        ],
        "expected_keywords": ["DJBH-310115-2026088", "第三级", "93.5分", "2029年11月30日"],
        "citation_probes": [
            {"snippet": "DJBH-310115-2026088", "expected_page": 1},
        ],
    },
    {
        "id": "stamp_08",
        "filename": "stamp_08_hybrid_hr_appoint.pdf",
        "mode": "hybrid",
        "skew": 1.5,
        "title": "关键岗位干部任命决定及法人授权委托书",
        "seal": ("风帆科技集团人力资源委员会", "人事任免章"),
        "watermark": "干部任免受控文件",
        "pages": [
            [
                "集团人事任免决定（风帆人字2026第19号）",
                "经集团经营管理委员会研究决定，任命赵明辉同志担任数据安全与合规部总监。",
                "试用考察期为6个月，全面负责集团研发与业务数据分级脱敏治理工作。",
            ],
            [
                "法定代表人特别授权委托书（盖章扫描页）",
                "授权委托书编号：SQ-2026-055",
                "单笔合规采购签约授权上限：人民币150万元整",
                "授权有效截止日期：2027年12月31日（逾期自动失效，不得转委托）",
            ],
        ],
        "expected_keywords": ["赵明辉", "SQ-2026-055", "150万元", "2027年12月31日"],
        "citation_probes": [
            {"snippet": "赵明辉", "expected_page": 1},
            {"snippet": "SQ-2026-055", "expected_page": 2},
        ],
    },
    {
        "id": "stamp_09",
        "filename": "stamp_09_double_stamp_agreement.pdf",
        "mode": "scanned",
        "skew": 2.0,
        "title": "商业秘密与核心算法知识产权归属补充协议",
        "seal": ("风帆科技集团法务合规中心", "法务审查章"),
        "watermark": "核心知识产权保密协议",
        "pages": [
            [
                "补充协议编号：IP-2026-309",
                "第一条 联合研发过程中产生的全部微调权重、评测基准集与工作流模板归甲方独占所有。",
                "第二条 保密期限：自本协议签署之日起10年，不因主合同终止或人员离职而免除。",
                "第三条 违约赔偿标准：任一方违反保密义务的，须承担每次人民币500万元的违约金。",
                "第四条 争议管辖机构：由上海知识产权法院依法专属管辖。",
            ],
        ],
        "expected_keywords": ["IP-2026-309", "10年", "500万元", "上海知识产权法院"],
        "citation_probes": [
            {"snippet": "上海知识产权法院", "expected_page": 1},
        ],
    },
]


def _build_stamped_pdf(spec: dict[str, Any], workdir: Path, font_path: str, idx: int) -> bytes:
    doc = DocxDocument()
    for section in doc.sections:
        section.top_margin = Cm(2.4)
        section.bottom_margin = Cm(2.2)
        section.left_margin = Cm(2.2)
        section.right_margin = Cm(2.2)

    for p_idx, lines in enumerate(spec["pages"]):
        if p_idx > 0:
            doc.add_page_break()
        _add_para(doc, spec["title"], size_pt=16.0, bold=True, align=WD_ALIGN_PARAGRAPH.CENTER, space_after=12.0)
        for ln in lines:
            _add_para(doc, ln, size_pt=12.0, bold=ln.startswith(("合同编号", "发文字号", "立项批复编号", "审计整改单号", "中标通知书编号", "付款申请单号", "等保备案证明编号", "授权委托书编号", "补充协议编号")), space_after=10.0)

    buf = io.BytesIO()
    doc.save(buf)
    native_pdf = _docx_to_pdf(buf.getvalue(), workdir, f"base_{spec['id']}")
    pil_pages = _rasterize_pdf_pages(native_pdf, dpi=200)

    comp_name, seal_title = spec["seal"]
    if spec["mode"] == "hybrid" and len(pil_pages) >= 2:
        # Page 1 stays pure native text PDF; Page 2 becomes red-stamped scan with 0 text layer!
        stamped_p2 = _apply_watermark_and_scan_effects(
            pil_pages[1],
            watermark_text=spec["watermark"],
            font_path=font_path,
            seal_specs=[((0.62, 0.36), comp_name, seal_title)],
            skew_deg=spec["skew"],
            seed=1000 + idx,
        )
        return _build_hybrid_pdf(native_pdf, stamped_p2)

    stamped_pages: list[Image.Image] = []
    for p_i, im in enumerate(pil_pages):
        seals = [((0.60, 0.42), comp_name, seal_title)]
        if spec["id"] == "stamp_09":
            seals.append(((0.38, 0.48), "华东合作研究院", "科研合同章"))
        stamped_pages.append(
            _apply_watermark_and_scan_effects(
                im,
                watermark_text=spec["watermark"],
                font_path=font_path,
                seal_specs=seals,
                skew_deg=spec["skew"] if p_i == 0 else -spec["skew"] * 0.6,
                seed=2000 + idx * 10 + p_i,
            )
        )
    return _images_to_scanned_pdf(stamped_pages)


# ---------------------------------------------------------------------------
# Category 3: 9 Multi-Level Nested Chinese Enterprise Policy Documents
# ---------------------------------------------------------------------------
POLICY_THEMES: list[dict[str, Any]] = [
    ("policy_01", "pdf", "集团采购与招投标管理制度", "采购立项与分级寻源", "第十二条", "单笔采购估算金额在50万元（含）至200万元之间的项目，必须采用邀请招标或竞争性谈判方式，严禁任何部门以化整为零拆分合同的方式规避集团集中招标。", "异地评标专家抽取须在开标前4小时内由系统随机盲抽并全程录音录像留档10年。"),
    ("policy_02", "pdf", "数据安全与密级分类管理办法", "核心商密与外发红线", "第九条", "列为集团商密一级（S1）的客户清单、成本底表与未公开财务预测，一律启用静态AES-256落盘加密，未经数据安全委员会双人四眼审批严禁导出至外部终端。", "涉密知识库开启企业协议门禁后，任何未签署保密协议的模型通道均执行物理熔断阻断。"),
    ("policy_03", "pdf", "员工差旅与日常费用报销实施细则", "超标审批与票据核销时效", "第七条", "员工出差返回驻地后须在15个工作日内通过财务共享系统提交电子发票原件与行程单闭环核销，跨自然年度逾期超过60天未报销的单据财务部不予受理。", "因紧急客户保障任务确需改签高舱位机票的，须在起飞前通过IM审批卡片获得分管副总裁批准。"),
    ("policy_04", "pdf", "研发项目立项与生产变更管理规定", "生产环境变更窗口与回滚预案", "第十一条", "所有涉及核心数据库表结构迁移或权限门禁策略调整的A类生产变更，必须安排在周二或周四凌晨01:00至04:00变更窗口执行，并提前验证分钟级无损回滚脚本。", "紧急安全补丁直发须经发布前评测硬门禁校验安全分达到100分且零历史回归用例退化。"),
    ("policy_05", "pdf", "企业印章保管与合同法务审查制度", "实体印章外借与用印负面清单", "第六条", "集团行政公章与合同专用章实行专人双锁分离保管，严禁在空白介绍信、空白纸张或未填写金额上限的格式合同上先行加盖印章。", "确需携带实体印章赴政企客户现场开标用印的，须指派两名正式在编员工同行并全程开启便携用印仪拍照回传。"),
    ("policy_06", "docx", "供应商准入分级与黑名单管理制度", "准入资质实地考察与清退红线", "第十条", "首次引入的年度预估合作额超过100万元的软硬件供应商，必须由采购部联合研发与内控部门完成现场产能核验，实缴注册资本不得低于300万元。", "发现围标串标、商业贿赂或伪造原厂授权书的供应商，立即列入集团永久禁入黑名单并扣除全额履约保证金。"),
    ("policy_07", "docx", "固定资产与信创设备全生命周期管理办法", "信创终端配发、盘点与报废销毁", "第八条", "涉密研发岗位配发的国产化笔记本电脑须统一安装终端准入代理与屏幕员工动态水印，离职或跨部门调岗当日须完成物理交接与存储介质消磁覆写。", "使用满5年申请报废的服务器硬盘，必须委托具备国家保密资质的销毁机构现场物理粉碎并留存双人监销影像。"),
    ("policy_08", "docx", "生产安全与网络安全事件应急预案", "一级安全事件上报时限与取证", "第十三条", "发生核心业务系统非授权越权访问、勒索病毒感染或敏感数据疑似外泄的一级事件时，值班负责人必须在15分钟内电话直报首席安全官并隔离受感染网段。", "应急处置结束后72小时内须提交包含时间线、根因五问分析与防复发自动化门禁措施的正式复盘报告。"),
    ("policy_09", "docx", "员工入职跨部门调岗与离职交接管理规范", "离职权限秒级回收与知识资产移交", "第十四条", "人力资源部在系统触发员工离职冻结操作时，平台须在1秒内自动吊销其全部Web登录令牌、IM渠道映射权限及跨部门知识库借调授权。", "离职员工名下的个人知识库与私有智能体须在主管审批下定向移交继任者或转为部门归档只读状态，严禁私自批量清空历史业务文档。"),
]


def _build_policy_doc(theme: tuple, workdir: Path) -> tuple[bytes, dict[str, Any]]:
    pid, ext, doc_title, sec2_title, key_clause_no, key_clause_lead, p3_fact = theme
    doc = DocxDocument()
    for section in doc.sections:
        section.top_margin = Cm(2.0)
        section.bottom_margin = Cm(2.0)
        section.left_margin = Cm(2.0)
        section.right_margin = Cm(2.0)

    _add_para(doc, f"风帆集团制度文件：《{doc_title}》", size_pt=15.0, bold=True, align=WD_ALIGN_PARAGRAPH.CENTER, space_after=8.0)
    _add_para(doc, f"文件编号：FF-POL-2026-{pid[-2:]}    版本：V2.0    密级：内部公开", size_pt=9.5, space_after=6.0)

    # Chapter 1 (Page 1)
    _add_para(doc, "第一章 总则", size_pt=13.0, bold=True, space_after=5.0)
    _add_para(doc, "第一节 制定目的与适用范围", size_pt=11.5, bold=True, space_after=4.0)
    _add_para(doc, f"第一条 为全面规范《{doc_title}》涉及的各项业务流程，强化内控防线与合规审计追溯，依据国家法律法规及风帆集团章程制定本制度。", size_pt=10.5)
    _add_para(doc, "第二条 本制度适用于集团总部、各研发事业部、全资子公司及派驻项目组全体在职员工。", size_pt=10.5)
    _add_para(doc, "第二节 职责分工与管理原则", size_pt=11.5, bold=True, space_after=4.0)
    _add_para(doc, "第三条 集团主管职能中心负责制度解释、过程抽查与年度修订；各部门第一负责人为本部门合规落地的直接责任人。", size_pt=10.5)
    _add_para(doc, "第四条 坚持先授权后执行、最小权限隔离、关键操作双人复核及全链路不可篡改留痕四项基本原则。", size_pt=10.5)

    doc.add_page_break()
    # Chapter 2 (Page 2 — contains long nested 5-level clause that exceeds 512 chars!)
    _add_para(doc, "第二章 核心业务管控规范", size_pt=13.0, bold=True, space_after=5.0)
    _add_para(doc, f"第一节 {sec2_title}", size_pt=11.5, bold=True, space_after=4.0)
    _add_para(doc, f"第五条 各业务单元在发起相关事项前，应当完成前置风险自查并核验年度预算可用余额，未通过前置合规校验的申请单据系统自动退回。", size_pt=10.5)
    _add_para(doc, f"{key_clause_no} {key_clause_lead}", size_pt=10.5, bold=False)
    _add_para(
        doc,
        "（一）前置材料准备与真实性核验要求：\n"
        "1. 经办人须完整上传原始业务背景说明、技术规格参数书及不少于三家候选方案的客观比选记录，不得隐瞒关联关系；\n"
        "2. 部门合规联络员应在2个工作日内完成形式完备性初审，核对编号、印章及金额大小写一致性，初审不通过的一次性告知补正清单。",
        size_pt=10.5,
    )
    _add_para(
        doc,
        "（二）分级会签与线上留痕硬性标准：\n"
        "1. 触发跨部门协同或高风险阈值的事项，必须同步推送法务合规部、信息安全部与财务管理部三方线上并联会签，任一专业部门出具一票否决意见的必须中止推进；\n"
        "2. 全部审批意见、驳回理由与附件修订历史均须实时写入企业级不可篡改审计日志，严禁以线下口头沟通或群聊截图替代系统正式审批流转。",
        size_pt=10.5,
    )
    _add_para(
        doc,
        "（三）例外紧急通道与事后追认闭环：\n"
        "1. 因突发生产故障抢修或重大政企保供确需走紧急通道的，须经公司总经理在线确认并在事发后48小时内补齐完整合规手续；\n"
        "2. 审计监察部按季度对紧急通道工单开展100%穿透式抽检，发现借故滥用紧急通道的按重大违规予以问责通报。",
        size_pt=10.5,
    )

    doc.add_page_break()
    # Chapter 3 (Page 3 — supervision & penalty + supplementary provisions)
    _add_para(doc, "第三章 监督检查、罚则与附则", size_pt=13.0, bold=True, space_after=5.0)
    _add_para(doc, "第一节 监督审计与违规问责", size_pt=11.5, bold=True, space_after=4.0)
    _add_para(doc, f"第十五条 {p3_fact}", size_pt=10.5)
    _add_para(doc, "第十六条 违反本制度规定造成经济损失或合规通报批评的，视情节轻重给予绩效扣减、取消年度晋升资格直至解除劳动合同处分。", size_pt=10.5)
    _add_para(doc, "第二节 附则与生效日期", size_pt=11.5, bold=True, space_after=4.0)
    _add_para(doc, "第十七条 本制度自2026年12月01日起正式施行，原试行版规定同时废止。", size_pt=10.5)

    buf = io.BytesIO()
    doc.save(buf)
    docx_bytes = buf.getvalue()
    raw = _docx_to_pdf(docx_bytes, workdir, pid) if ext == "pdf" else docx_bytes

    meta = {
        "doc_title": doc_title,
        "expected_chapters": ["第一章 总则", "第二章 核心业务管控规范", f"第一节 {sec2_title}", "第三章 监督检查、罚则与附则"],
        "long_clause_no": key_clause_no,
        "long_clause_parent_chapter": "第二章 核心业务管控规范",
        "long_clause_parent_section": f"第一节 {sec2_title}",
        "deep_subitem_probe": "审计监察部按季度对紧急通道工单开展100%穿透式抽检",
        "page3_probe": p3_fact[:20],
        "expected_page3": 3 if ext == "pdf" else None,
    }
    return raw, meta


def generate_all(out_dir: Path) -> Path:
    out_dir.mkdir(parents=True, exist_ok=True)
    font_path = _find_cjk_font_path()
    manifest_docs: list[dict[str, Any]] = []

    with tempfile.TemporaryDirectory() as tmp:
        workdir = Path(tmp)

        # 1. Generate 9 table documents (4 DOCX + 5 PDF = 9 docs)
        for spec in TABLE_SPECS:
            docx_bytes, tmeta = _build_table_docx(spec)
            for fmt in spec["formats"]:
                fname = f"{spec['stem']}.{fmt}"
                fpath = out_dir / fname
                if fmt == "docx":
                    fpath.write_bytes(docx_bytes)
                else:
                    fpath.write_bytes(_docx_to_pdf(docx_bytes, workdir, spec["stem"]))
                manifest_docs.append(
                    {
                        "id": f"{spec['id']}_{fmt}",
                        "category": "cross_page_merged_table",
                        "filename": fname,
                        "file_type": fmt,
                        "title": spec["title"],
                        **tmeta,
                    }
                )

        # 2. Generate 9 stamped/watermarked/scanned & hybrid PDFs
        for idx, sspec in enumerate(STAMP_SPECS, start=1):
            fname = sspec["filename"]
            fpath = out_dir / fname
            pdf_bytes = _build_stamped_pdf(sspec, workdir, font_path, idx)
            fpath.write_bytes(pdf_bytes)
            manifest_docs.append(
                {
                    "id": sspec["id"],
                    "category": "stamped_scanned_pdf",
                    "filename": fname,
                    "file_type": "pdf",
                    "mode": sspec["mode"],
                    "title": sspec["title"],
                    "expected_keywords": sspec["expected_keywords"],
                    "citation_probes": sspec["citation_probes"],
                }
            )

        # 3. Generate 9 nested policy documents (5 PDF + 4 DOCX = 9 docs)
        for theme in POLICY_THEMES:
            pid, ext, doc_title, *_ = theme
            fname = f"{pid}_{ext}.{ext}"
            fpath = out_dir / fname
            raw, pmeta = _build_policy_doc(theme, workdir)
            fpath.write_bytes(raw)
            manifest_docs.append(
                {
                    "id": pid,
                    "category": "nested_chinese_policy",
                    "filename": fname,
                    "file_type": ext,
                    "title": doc_title,
                    **pmeta,
                }
            )

    manifest = {
        "suite_name": "Fengfan Enterprise Complex Chinese Document POC Benchmark v1.0",
        "document_count": len(manifest_docs),
        "categories": {
            "cross_page_merged_table": sum(1 for d in manifest_docs if d["category"] == "cross_page_merged_table"),
            "stamped_scanned_pdf": sum(1 for d in manifest_docs if d["category"] == "stamped_scanned_pdf"),
            "nested_chinese_policy": sum(1 for d in manifest_docs if d["category"] == "nested_chinese_policy"),
        },
        "documents": manifest_docs,
    }
    manifest_path = out_dir / "manifest.json"
    manifest_path.write_text(json.dumps(manifest, ensure_ascii=False, indent=2), encoding="utf-8")
    print(
        f"[OK] Generated {len(manifest_docs)} benchmark documents in {out_dir} "
        f"(tables={manifest['categories']['cross_page_merged_table']}, "
        f"stamped={manifest['categories']['stamped_scanned_pdf']}, "
        f"policies={manifest['categories']['nested_chinese_policy']})"
    )
    return manifest_path


def main() -> int:
    ap = argparse.ArgumentParser(description="Generate 27 complex Chinese POC benchmark documents.")
    ap.add_argument("--out-dir", type=Path, required=True, help="Output directory for generated corpus & manifest.json")
    args = ap.parse_args()
    generate_all(args.out_dir)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
