"""Deep Document Intelligence 2.0 (Task 217 / A123):
1. Red-header (`红头文件`) pure-red title banner preservation vs circular/oval official seal suppression;
2. Two-column XY-cut reading-order recovery (`Header -> Left Column -> Right Column -> Footer`);
3. Scanned wireless/bordered table structure projection & GFM Markdown assembly (3+ cols and 2-col KV tables).
"""

from __future__ import annotations

import math
import statistics
from typing import Sequence

import cv2
import numpy as np


def filter_red_seal_mask_preserving_red_headers(seal_mask: "np.ndarray") -> "np.ndarray":
    """Keep circular/oval red official seals in `seal_mask` for suppression, while exempting
    horizontal pure-red government/corporate `红头文件` header banners in the upper page zone.
    """
    if seal_mask is None or seal_mask.ndim != 2 or not np.any(seal_mask):
        return seal_mask

    h_img, w_img = seal_mask.shape[:2]
    if h_img < 64 or w_img < 64:
        return seal_mask

    mask_u8 = (seal_mask.astype(np.uint8)) * 255
    # Bridge horizontal character gaps (~2.8% of page width) so a horizontal red title line
    # forms one wide banner blob while a circular seal stays roughly equiaxed (w/h ~ 0.7..1.5).
    kx = max(5, int(round(w_img * 0.028)))
    ky = max(3, int(round(h_img * 0.006)))
    kernel = cv2.getStructuringElement(cv2.MORPH_RECT, (kx, ky))
    bridged = cv2.morphologyEx(mask_u8, cv2.MORPH_CLOSE, kernel)

    num_labels, labels, stats, _ = cv2.connectedComponentsWithStats(bridged, connectivity=8)
    if num_labels <= 1:
        return seal_mask

    exempt_labels: set[int] = set()
    header_zone_y = h_img * 0.36
    max_banner_h = max(18.0, h_img * 0.13)
    min_banner_w = max(24.0, w_img * 0.16)

    for lbl in range(1, num_labels):
        x = float(stats[lbl, cv2.CC_STAT_LEFT])
        y = float(stats[lbl, cv2.CC_STAT_TOP])
        w = float(stats[lbl, cv2.CC_STAT_WIDTH])
        h = float(stats[lbl, cv2.CC_STAT_HEIGHT])
        if h <= 0 or w <= 0:
            continue
        yc = y + h * 0.5
        aspect = w / h
        # Horizontal red title banner or red header divider line in the upper 36% of the page:
        # wide horizontal aspect (>= 3.0), bounded height (not a tall circular seal ring), and >= 16% page width.
        if yc <= header_zone_y and h <= max_banner_h and w >= min_banner_w and aspect >= 3.0:
            exempt_labels.add(lbl)

    if not exempt_labels:
        return seal_mask

    out_mask = seal_mask.copy()
    exempt_Condition = np.isin(labels, list(exempt_labels))
    out_mask[exempt_Condition] = False
    return out_mask


def _escape_gfm_cell(text: str) -> str:
    return " ".join((text or "").split()).replace("|", r"\|")


def reorder_two_column_ocr_items(raw_items: Sequence[dict], page_w: float) -> list[dict] | None:
    """Detect two-column academic/bulletin layout via XY-cut central gutter and return items
    ordered as `[top_spanning_headers, left_column, right_column, bottom_spanning_footers]`.
    Returns `None` when the page is single-column or tabular.
    """
    if len(raw_items) < 6 or page_w <= 0:
        return None

    gutter_l = page_w * 0.46
    gutter_r = page_w * 0.54

    ys = [it["wyc"] for it in raw_items]
    min_y, max_y = min(ys), max(ys)
    span_y = max(1.0, max_y - min_y)

    top_headers: list[dict] = []
    bottom_footers: list[dict] = []
    left_col: list[dict] = []
    right_col: list[dict] = []

    for it in raw_items:
        x0 = float(it.get("wx0", 0.0))
        x1 = float(it.get("wx1", x0 + 1.0))
        yc = float(it.get("wyc", 0.0))
        crosses_gutter = x0 < gutter_l and x1 > gutter_r
        if crosses_gutter:
            rel_y = (yc - min_y) / span_y
            if rel_y <= 0.22:
                top_headers.append(it)
            elif rel_y >= 0.85:
                bottom_footers.append(it)
            else:
                # Mid-page spanning line -> not a clean two-column layout
                return None
        elif (x0 + x1) * 0.5 < page_w * 0.5:
            left_col.append(it)
        else:
            right_col.append(it)

    if len(left_col) < 3 or len(right_col) < 3:
        return None

    # Exclude aligned 2-column key-value tables (where left items are short labels and share exact row Ys with right items)
    med_h = statistics.median(float(it.get("wh", 12.0)) for it in raw_items)
    paired_rows = sum(
        1
        for l_it in left_col
        if any(abs(float(l_it["wyc"]) - float(r_it["wyc"])) <= 0.55 * med_h for r_it in right_col)
    )
    avg_left_len = sum(len(it.get("text", "")) for it in left_col) / max(1, len(left_col))
    left_sentence_punct = sum(1 for it in left_col if any(p in it.get("text", "") for p in "。！？；.!?;，,"))
    if paired_rows >= max(3, int(min(len(left_col), len(right_col)) * 0.85)) and avg_left_len <= 14 and left_sentence_punct == 0:
        # Looks like a 2-column key-value table rather than two-column prose!
        return None

    key_fn = lambda it: (float(it["wyc"]), float(it["wx0"]))
    return (
        sorted(top_headers, key=key_fn)
        + sorted(left_col, key=key_fn)
        + sorted(right_col, key=key_fn)
        + sorted(bottom_footers, key=key_fn)
    )


def reconstruct_scanned_tables_from_ocr_items(
    raw_items: Sequence[dict], page_w: float, med_h: float
) -> list[dict] | None:
    """Group OCR text boxes into visual rows; if contiguous multi-cell rows form a genuine
    `>=3`-column table (`>=2` rows) or `2`-column key-value table (`>=3` rows), emit GFM
    Markdown pipe-table lines while preserving `{text, bbox}` items for non-table lines.
    Returns `None` when no table block is detected on the page.
    """
    if len(raw_items) < 4 or not math.isfinite(page_w) or page_w <= 0 or not math.isfinite(med_h) or med_h <= 0:
        return None
    raw_items = [
        it
        for it in raw_items
        if math.isfinite(float(it.get("wx0", float("nan"))))
        and math.isfinite(float(it.get("wx1", it.get("wx0", float("nan")))))
        and math.isfinite(float(it.get("wyc", float("nan"))))
    ]
    if len(raw_items) < 4:
        return None

    # If the page is a genuine two-column prose article, do NOT stitch across columns as a table!
    if reorder_two_column_ocr_items(raw_items, page_w) is not None:
        return None

    ordered = sorted(raw_items, key=lambda it: (float(it["wyc"]), float(it["wx0"])))
    merged_rows: list[list[dict]] = []
    for it in ordered:
        if merged_rows and abs(float(it["wyc"]) - float(merged_rows[-1][0]["wyc"])) <= 0.55 * med_h:
            merged_rows[-1].append(it)
        else:
            merged_rows.append([it])

    cell_gap = max(med_h * 1.15, page_w * 0.022)
    parsed_rows: list[dict] = []
    for grp in merged_rows:
        grp_sorted = sorted(grp, key=lambda it: float(it["wx0"]))
        cells: list[dict] = [dict(grp_sorted[0])]
        for cur in grp_sorted[1:]:
            prev = cells[-1]
            prev_x1 = float(prev.get("wx1", prev["wx0"]))
            if float(cur["wx0"]) - prev_x1 > cell_gap:
                cells.append(dict(cur))
            else:
                prev["text"] = (prev["text"] + " " + cur["text"]).strip()
                prev["wx1"] = max(prev_x1, float(cur.get("wx1", cur["wx0"])))
                prev["bbox"] = [
                    min(prev["bbox"][0], cur["bbox"][0]),
                    min(prev["bbox"][1], cur["bbox"][1]),
                    max(prev["bbox"][2], cur["bbox"][2]),
                    max(prev["bbox"][3], cur["bbox"][3]),
                ]
        for c in cells:
            x0 = float(c["wx0"])
            x1 = float(c.get("wx1", x0))
            c["wxc"] = (x0 + x1) * 0.5
        row_bbox = [
            min(c["bbox"][0] for c in cells),
            min(c["bbox"][1] for c in cells),
            max(c["bbox"][2] for c in cells),
            max(c["bbox"][3] for c in cells),
        ]
        parsed_rows.append({"cells": cells, "bbox": row_bbox})

    # Identify contiguous multi-cell table spans (`>=2` cells per row), splitting
    # heterogeneous adjacent tables when column regime changes incompatibly (P2-06).
    from collections import Counter

    n_rows = len(parsed_rows)
    blocks: list[tuple[int, int, bool]] = []
    found_any_table = False
    i = 0
    while i < n_rows:
        if len(parsed_rows[i]["cells"]) < 2:
            blocks.append((i, i + 1, False))
            i += 1
            continue
        j = i + 1
        while j < n_rows and len(parsed_rows[j]["cells"]) >= 2:
            cur_counts = [len(parsed_rows[k]["cells"]) for k in range(i, j)]
            dom_cols = Counter(cur_counts).most_common(1)[0][0]
            next_cols = len(parsed_rows[j]["cells"])
            cur_ready = (dom_cols == 2 and len(cur_counts) >= 3) or (
                dom_cols >= 3 and len(cur_counts) >= 2
            )
            if cur_ready and next_cols != dom_cols:
                upcoming = [
                    len(parsed_rows[k]["cells"])
                    for k in range(j, min(n_rows, j + 3))
                    if len(parsed_rows[k]["cells"]) >= 2
                ]
                if (
                    dom_cols == 2
                    and next_cols >= 3
                    and sum(1 for c in upcoming if c >= 3) >= 2
                ):
                    break
                if (
                    dom_cols >= 3
                    and next_cols == 2
                    and len(upcoming) >= 3
                    and all(c == 2 for c in upcoming[:3])
                ):
                    break
                if (
                    dom_cols >= 3
                    and next_cols >= 3
                    and abs(next_cols - dom_cols) >= 2
                    and sum(1 for c in upcoming[:2] if abs(c - dom_cols) >= 2) >= 2
                ):
                    break
            j += 1
        span = parsed_rows[i:j]
        max_cols_in_span = max(len(r["cells"]) for r in span)
        is_valid_tbl = False
        if max_cols_in_span >= 3 and len(span) >= 2:
            all_cells = [c["text"] for r in span for c in r["cells"] if c["text"]]
            punct_ratio = sum(1 for t in all_cells if t[-1:] in "。！？.!?") / max(1, len(all_cells))
            if punct_ratio < 0.30:
                is_valid_tbl = True
        elif max_cols_in_span == 2 and len(span) >= 3:
            left_texts = [r["cells"][0]["text"] for r in span]
            if all(len(t) <= 24 and not any(p in t for p in "。！？!?") for t in left_texts):
                is_valid_tbl = True

        if is_valid_tbl:
            blocks.append((i, j, True))
            found_any_table = True
        else:
            for k in range(i, j):
                blocks.append((k, k + 1, False))
        i = j

    if not found_any_table:
        return None

    out_lines: list[dict] = []
    prev_was_table = False
    for b_start, b_end, is_tbl in blocks:
        if not is_tbl:
            r = parsed_rows[b_start]
            txt = " ".join(c["text"] for c in r["cells"]).strip()
            out_lines.append({"text": txt, "bbox": r["bbox"]})
            prev_was_table = False
            continue

        span = parsed_rows[b_start:b_end]
        span_max_cols = max(len(r["cells"]) for r in span)
        max_col_width_ratio = 0.85 if span_max_cols == 2 else 0.65
        intervals = sorted(
            (float(c["wx0"]), float(c.get("wx1", c["wx0"])))
            for r in span
            for c in r["cells"]
            if (float(c.get("wx1", c["wx0"])) - float(c["wx0"])) <= page_w * max_col_width_ratio
        )
        bands: list[list[float]] = []
        for x0, x1 in intervals:
            if bands and x0 <= bands[-1][1] + cell_gap * 0.55:
                bands[-1][1] = max(bands[-1][1], x1)
            else:
                bands.append([x0, x1])
        n_cols = len(bands)
        if n_cols < 2:
            for r in span:
                out_lines.append({"text": " ".join(c["text"] for c in r["cells"]).strip(), "bbox": r["bbox"]})
            prev_was_table = False
            continue
        if prev_was_table:
            out_lines.append({"text": "", "bbox": span[0]["bbox"], "is_blank_sep": True})
        centers = [(b[0] + b[1]) * 0.5 for b in bands]

        for r_idx, r in enumerate(span):
            slots = [""] * n_cols
            for c in r["cells"]:
                ci = min(range(n_cols), key=lambda idx: abs(float(c["wxc"]) - centers[idx]))
                esc = _escape_gfm_cell(c["text"])
                slots[ci] = f"{slots[ci]} {esc}".strip() if slots[ci] else esc
            row_md = "| " + " | ".join(slots) + " |"
            out_lines.append({"text": row_md, "bbox": r["bbox"]})
            if r_idx == 0:
                sep_md = "| " + " | ".join(["---"] * n_cols) + " |"
                out_lines.append({"text": sep_md, "bbox": r["bbox"]})
        prev_was_table = True

    return out_lines
