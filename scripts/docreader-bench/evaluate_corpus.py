#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""Four-dimensional quantitative evaluator for the 27-document Complex Chinese POC Benchmark (Task 206 / A112)."""

from __future__ import annotations

import argparse
import json
import re
import time
from pathlib import Path
from typing import Any

from docreader.parser.registry import registry
from docreader.splitter.splitter import TextSplitter


def _norm_compact(s: str) -> str:
    return re.sub(r"[\s,，:：()（）《》「」【】￥¥\\]+", "", (s or "")).lower()


def _parse_pipe_rows(md: str) -> list[list[str]]:
    rows: list[list[str]] = []
    for raw in (md or "").splitlines():
        line = raw.strip()
        if not (line.startswith("|") and line.endswith("|")):
            continue
        # Split unescaped pipes
        cells = [c.strip() for c in re.split(r"(?<!\\)\|", line)[1:-1]]
        if not cells:
            continue
        # Skip markdown separator rows | --- | --- |
        if all(re.fullmatch(r":?-{2,}:?", c.replace(" ", "")) for c in cells if c != "") and any(cells):
            continue
        rows.append(cells)
    return rows


def _find_locator_for_snippet(content: str, source_blocks: list[dict[str, Any]], snippet: str) -> dict[str, Any] | None:
    if not content or not source_blocks or not snippet:
        return None
    idx = content.find(snippet)
    if idx < 0:
        # Try compact search line-by-line
        target = _norm_compact(snippet)
        pos = 0
        for ln in content.splitlines(keepends=True):
            if target and target in _norm_compact(ln):
                idx = pos
                snippet = ln.strip()
                break
            pos += len(ln)
    if idx < 0:
        return None
    end = idx + max(1, len(snippet))
    best = None
    best_overlap = 0
    for blk in source_blocks:
        bs = int(blk.get("start", 0))
        be = int(blk.get("end", 0))
        ov = min(end, be) - max(idx, bs)
        if ov > best_overlap:
            best_overlap = ov
            best = blk.get("locator")
    return best


def _valid_bbox(loc: dict[str, Any] | None) -> bool:
    if not loc:
        return False
    bbox = loc.get("bbox")
    if not isinstance(bbox, list) or len(bbox) != 4:
        return False
    x0, y0, x1, y1 = (float(v) for v in bbox)
    return 0.0 <= x0 < x1 <= 1.0 and 0.0 <= y0 < y1 <= 1.0


def evaluate_table_doc(doc_meta: dict[str, Any], content: str, chunks: list[tuple[int, int, str]], source_blocks: list[dict[str, Any]]) -> dict[str, Any]:
    expected_cols = int(doc_meta["expected_col_count"])
    cols = doc_meta["columns"]
    pipe_rows = _parse_pipe_rows(content)

    # 1. Column width consistency
    matching_width_rows = [r for r in pipe_rows if len(r) == expected_cols]
    col_consistency = (len(matching_width_rows) / len(pipe_rows)) if pipe_rows else 0.0

    # 2. Vertical merge fill recall
    merged_groups = doc_meta["merged_group_values"]
    group_hits = 0
    for g in merged_groups:
        occ = sum(1 for r in matching_width_rows if r and _norm_compact(g) in _norm_compact(r[0]))
        if occ >= 2:
            group_hits += 1
    vmerge_recall = group_hits / max(1, len(merged_groups))

    # 3. Horizontal merge summary alignment (summary total must sit in last column, not shifted left)
    sum_label = doc_meta["summary_label"]
    sum_total_norm = _norm_compact(doc_meta["summary_total"])
    hmerge_ok = 0.0
    for r in matching_width_rows:
        if any(_norm_compact(sum_label) in _norm_compact(c) for c in r):
            if sum_total_norm in _norm_compact(r[-1]):
                hmerge_ok = 1.0
                break

    # 4. Cross-page row & chunk header propagation recall
    expected_codes = [c for c in doc_meta["expected_codes"] if "-" in c]
    pipe_joined = "\n".join(" | ".join(r) for r in matching_width_rows)
    code_hits = sum(1 for code in expected_codes if code in pipe_joined)
    row_recall = code_hits / max(1, len(expected_codes))

    tail_code = expected_codes[-1]
    tail_chunks = [ck[2] for ck in chunks if tail_code in ck[2]]
    tail_has_header = 1.0 if (tail_chunks and cols[0] in tail_chunks[0] and cols[1] in tail_chunks[0]) else 0.0

    score = (
        0.25 * col_consistency
        + 0.20 * vmerge_recall
        + 0.20 * hmerge_ok
        + 0.20 * row_recall
        + 0.15 * tail_has_header
    )

    citation_checks: list[dict[str, Any]] = []
    if doc_meta["file_type"] == "pdf":
        loc = _find_locator_for_snippet(content, source_blocks, tail_code)
        page_ok = bool(loc and int(loc.get("page", 0)) >= 2)
        citation_checks.append(
            {
                "probe": tail_code,
                "expected_page": ">=2",
                "actual_page": loc.get("page") if loc else None,
                "page_ok": page_ok,
                "bbox_ok": _valid_bbox(loc),
            }
        )

    return {
        "score": round(score * 100.0, 2),
        "pipe_row_count": len(pipe_rows),
        "matching_width_rows": len(matching_width_rows),
        "col_consistency": round(col_consistency * 100.0, 2),
        "vmerge_recall": round(vmerge_recall * 100.0, 2),
        "hmerge_alignment": round(hmerge_ok * 100.0, 2),
        "cross_page_row_recall": round(row_recall * 100.0, 2),
        "tail_chunk_header_preserved": round(tail_has_header * 100.0, 2),
        "citation_checks": citation_checks,
    }


def evaluate_stamped_doc(doc_meta: dict[str, Any], content: str, source_blocks: list[dict[str, Any]]) -> dict[str, Any]:
    norm_content = _norm_compact(content)
    kws = doc_meta["expected_keywords"]
    matched = [kw for kw in kws if _norm_compact(kw) in norm_content]
    missing = [kw for kw in kws if _norm_compact(kw) not in norm_content]
    recall = len(matched) / max(1, len(kws))

    citation_checks: list[dict[str, Any]] = []
    for probe in doc_meta.get("citation_probes", []):
        loc = _find_locator_for_snippet(content, source_blocks, probe["snippet"])
        exp_page = int(probe["expected_page"])
        act_page = int(loc.get("page", 0)) if loc else None
        citation_checks.append(
            {
                "probe": probe["snippet"],
                "expected_page": exp_page,
                "actual_page": act_page,
                "page_ok": act_page == exp_page,
                "bbox_ok": _valid_bbox(loc),
            }
        )

    return {
        "score": round(recall * 100.0, 2),
        "matched_keywords": matched,
        "missing_keywords": missing,
        "citation_checks": citation_checks,
    }


def evaluate_policy_doc(doc_meta: dict[str, Any], content: str, chunks: list[tuple[int, int, str]], source_blocks: list[dict[str, Any]]) -> dict[str, Any]:
    chapters = doc_meta["expected_chapters"]
    chap_hits = sum(1 for ch in chapters if _norm_compact(ch) in _norm_compact(content))
    chapter_recall = chap_hits / max(1, len(chapters))

    deep_probe = doc_meta["deep_subitem_probe"]
    parent_ch = doc_meta["long_clause_parent_chapter"]
    parent_sec = doc_meta["long_clause_parent_section"]
    clause_no = doc_meta["long_clause_no"]

    probe_chunks = [ck[2] for ck in chunks if _norm_compact(deep_probe[:14]) in _norm_compact(ck[2])]
    breadcrumb_parts = 0.0
    if probe_chunks:
        c0 = probe_chunks[0]
        nc = _norm_compact(c0)
        hits = [
            _norm_compact(parent_ch) in nc,
            _norm_compact(parent_sec) in nc,
            _norm_compact(clause_no) in nc,
        ]
        breadcrumb_parts = sum(1.0 for h in hits if h) / 3.0

    # Check zero orphaned bare heading at end of chunk
    orphan_headings = 0
    for _, _, ck_txt in chunks:
        nonempty = [ln.strip() for ln in ck_txt.splitlines() if ln.strip()]
        if nonempty and re.fullmatch(r"#*\s*第[一二三四五六七八九十百\d]+[章节条]\s*\S{0,18}", nonempty[-1]):
            orphan_headings += 1
    no_orphan_score = 1.0 if orphan_headings == 0 else max(0.0, 1.0 - 0.25 * orphan_headings)

    score = 0.30 * chapter_recall + 0.50 * breadcrumb_parts + 0.20 * no_orphan_score

    citation_checks: list[dict[str, Any]] = []
    if doc_meta["file_type"] == "pdf" and doc_meta.get("expected_page3"):
        p3_snip = doc_meta["page3_probe"]
        loc = _find_locator_for_snippet(content, source_blocks, p3_snip)
        exp_p = int(doc_meta["expected_page3"])
        act_p = int(loc.get("page", 0)) if loc else None
        # Also probe Chapter 1 heading bbox (tests substring heading bbox preservation!)
        loc_h1 = _find_locator_for_snippet(content, source_blocks, "第一章 总则")
        citation_checks.append(
            {
                "probe": p3_snip,
                "expected_page": exp_p,
                "actual_page": act_p,
                "page_ok": act_p == exp_p,
                "bbox_ok": _valid_bbox(loc),
            }
        )
        citation_checks.append(
            {
                "probe": "第一章 总则",
                "expected_page": 1,
                "actual_page": int(loc_h1.get("page", 0)) if loc_h1 else None,
                "page_ok": bool(loc_h1 and int(loc_h1.get("page", 0)) == 1),
                "bbox_ok": _valid_bbox(loc_h1),
            }
        )

    return {
        "score": round(score * 100.0, 2),
        "chapter_recall": round(chapter_recall * 100.0, 2),
        "deep_clause_breadcrumb_recall": round(breadcrumb_parts * 100.0, 2),
        "orphan_heading_count": orphan_headings,
        "citation_checks": citation_checks,
    }


def run_benchmark(corpus_dir: Path, report_out: Path | None = None) -> dict[str, Any]:
    manifest = json.loads((corpus_dir / "manifest.json").read_text(encoding="utf-8"))
    docs = manifest["documents"]

    table_scores: list[float] = []
    stamp_scores: list[float] = []
    policy_scores: list[float] = []
    all_citations: list[dict[str, Any]] = []
    per_doc_results: list[dict[str, Any]] = []

    t0 = time.perf_counter()
    for d in docs:
        fpath = corpus_dir / d["filename"]
        raw = fpath.read_bytes()
        ft = d["file_type"]
        parser_cls = registry.get_parser_class("builtin", ft)
        parser = parser_cls(
            file_name=d["filename"],
            file_type=ft,
            chunk_size=512,
            chunk_overlap=80,
        )
        doc_started = time.perf_counter()
        parsed = parser.parse_into_text(raw)
        splitter = TextSplitter(chunk_size=512, chunk_overlap=80)
        chunks = splitter.split_text(parsed.content or "")
        elapsed_ms = round((time.perf_counter() - doc_started) * 1000.0, 1)

        cat = d["category"]
        if cat == "cross_page_merged_table":
            ev = evaluate_table_doc(d, parsed.content, chunks, parsed.source_blocks)
            table_scores.append(ev["score"])
        elif cat == "stamped_scanned_pdf":
            ev = evaluate_stamped_doc(d, parsed.content, parsed.source_blocks)
            stamp_scores.append(ev["score"])
        else:
            ev = evaluate_policy_doc(d, parsed.content, chunks, parsed.source_blocks)
            policy_scores.append(ev["score"])

        all_citations.extend(ev.get("citation_checks", []))
        per_doc_results.append(
            {
                "id": d["id"],
                "filename": d["filename"],
                "category": cat,
                "elapsed_ms": elapsed_ms,
                "content_chars": len(parsed.content or ""),
                "chunk_count": len(chunks),
                "source_block_count": len(parsed.source_blocks or []),
                **ev,
            }
        )

    total_s = round(time.perf_counter() - t0, 2)
    page_hits = sum(1 for c in all_citations if c["page_ok"])
    bbox_hits = sum(1 for c in all_citations if c["bbox_ok"])
    cit_page_rate = round(100.0 * page_hits / max(1, len(all_citations)), 2)
    cit_bbox_rate = round(100.0 * bbox_hits / max(1, len(all_citations)), 2)
    cit_combined = round(0.6 * cit_page_rate + 0.4 * cit_bbox_rate, 2)

    summary = {
        "document_count": len(docs),
        "total_elapsed_s": total_s,
        "metrics": {
            "table_structure_fidelity_pct": round(sum(table_scores) / max(1, len(table_scores)), 2),
            "stamped_ocr_keyword_recall_pct": round(sum(stamp_scores) / max(1, len(stamp_scores)), 2),
            "nested_policy_clause_breadcrumb_pct": round(sum(policy_scores) / max(1, len(policy_scores)), 2),
            "citation_page_accuracy_pct": cit_page_rate,
            "citation_bbox_coverage_pct": cit_bbox_rate,
            "citation_combined_score_pct": cit_combined,
        },
        "overall_score_pct": round(
            (
                (sum(table_scores) / max(1, len(table_scores)))
                + (sum(stamp_scores) / max(1, len(stamp_scores)))
                + (sum(policy_scores) / max(1, len(policy_scores)))
                + cit_combined
            )
            / 4.0,
            2,
        ),
        "citation_probes_total": len(all_citations),
        "citation_page_hits": page_hits,
        "citation_bbox_hits": bbox_hits,
        "documents": per_doc_results,
    }

    print(json.dumps({k: v for k, v in summary.items() if k != "documents"}, ensure_ascii=False, indent=2))
    if report_out is not None:
        report_out.parent.mkdir(parents=True, exist_ok=True)
        report_out.write_text(json.dumps(summary, ensure_ascii=False, indent=2), encoding="utf-8")
    return summary


def main() -> int:
    ap = argparse.ArgumentParser(description="Evaluate docreader on 27 complex Chinese POC documents.")
    ap.add_argument("--corpus-dir", type=Path, required=True)
    ap.add_argument("--report-out", type=Path, default=None)
    args = ap.parse_args()
    run_benchmark(args.corpus_dir, args.report_out)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
