#!/usr/bin/env python3
"""
企业中文 RAG 检索命中率黄金评测脚本（第 1 批优化前后对比）。

用法：
  python scripts/eval-rag-hitrate.py --base-url http://127.0.0.1:18080 --output /tmp/rag-eval.json
"""

from __future__ import annotations

import argparse
import json
import os
import statistics
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path
from typing import Any


def _is_loopback(url: str) -> bool:
    host = (urllib.parse.urlparse(url).hostname or "").lower()
    return host in ("127.0.0.1", "localhost", "::1")


def http_json(
    url: str,
    method: str = "GET",
    payload: dict[str, Any] | None = None,
    headers: dict[str, str] | None = None,
    timeout: int = 30,
) -> tuple[int, Any, str, float]:
    data = json.dumps(payload, ensure_ascii=False).encode("utf-8") if payload is not None else None
    req = urllib.request.Request(url, data=data, method=method)
    if payload is not None:
        req.add_header("Content-Type", "application/json; charset=utf-8")
    for k, v in (headers or {}).items():
        req.add_header(k, v)
    opener = (
        urllib.request.build_opener(urllib.request.ProxyHandler({}))
        if _is_loopback(url)
        else urllib.request.build_opener()
    )
    t0 = time.perf_counter()
    try:
        with opener.open(req, timeout=timeout) as resp:
            raw = resp.read().decode("utf-8", errors="replace")
            ms = (time.perf_counter() - t0) * 1000.0
            try:
                return resp.status, json.loads(raw), raw, ms
            except json.JSONDecodeError:
                return resp.status, None, raw, ms
    except urllib.error.HTTPError as e:
        raw = e.read().decode("utf-8", errors="replace")
        ms = (time.perf_counter() - t0) * 1000.0
        try:
            return e.code, json.loads(raw), raw, ms
        except json.JSONDecodeError:
            return e.code, None, raw, ms
    except Exception as e:
        ms = (time.perf_counter() - t0) * 1000.0
        return 0, None, str(e), ms


def login_with_candidates(base: str, email: str, passwords: list[str]) -> str:
    for pw in passwords:
        if not pw:
            continue
        code, data, raw, _ = http_json(
            f"{base}/api/v1/auth/login",
            method="POST",
            payload={"email": email, "password": pw},
        )
        if code == 200 and isinstance(data, dict) and data.get("token"):
            return data["token"]
    raise RuntimeError(f"failed to login {email} against {base}")


def switch_tenant(base: str, token: str, tenant_id: int) -> str:
    code, data, raw, _ = http_json(
        f"{base}/api/v1/auth/switch-tenant",
        method="POST",
        payload={"tenant_id": tenant_id},
        headers={"Authorization": f"Bearer {token}"},
    )
    if code == 200 and isinstance(data, dict):
        tok = data.get("token") or (data.get("data") or {}).get("token")
        if tok:
            return tok
    raise RuntimeError(f"failed to switch tenant to {tenant_id}: rc={code} {raw[:160]}")


def list_accessible_kbs(base: str, token: str) -> list[str]:
    code, data, raw, _ = http_json(
        f"{base}/api/v1/knowledge-bases",
        method="GET",
        headers={"Authorization": f"Bearer {token}"},
    )
    if code != 200 or not isinstance(data, dict):
        return []
    items = data.get("data") or []
    return [it["id"] for it in items if isinstance(it, dict) and it.get("id")]


def get_quick_answer_retrieval_cfg(base: str, token: str) -> dict[str, Any]:
    code, data, _, _ = http_json(
        f"{base}/api/v1/agents/builtin-quick-answer",
        method="GET",
        headers={"Authorization": f"Bearer {token}"},
    )
    if code == 200 and isinstance(data, dict):
        cfg = (data.get("data") or {}).get("config") or {}
        if cfg:
            return cfg
    return {
        "embedding_top_k": 10,
        "vector_threshold": 0.5,
        "keyword_threshold": 0.3,
        "rerank_top_k": 10,
        "rerank_threshold": 0.3,
    }


def _row_matches_doc_and_kw(
    row: dict[str, Any],
    expected_titles: list[str],
    expected_keywords: list[str],
) -> bool:
    title = (row.get("knowledge_title") or row.get("knowledge_filename") or "").strip()
    content = row.get("content") or ""
    if expected_titles and not any(t in title for t in expected_titles):
        return False
    if expected_keywords and not all(kw in content for kw in expected_keywords):
        return False
    return True


def _rows_cover_all_keywords(
    rows: list[dict[str, Any]],
    expected_titles: list[str],
    expected_keywords: list[str],
) -> bool:
    matched_rows = [
        r for r in rows
        if not expected_titles or any(t in (r.get("knowledge_title") or r.get("knowledge_filename") or "") for t in expected_titles)
    ]
    if not matched_rows:
        return False
    if not expected_keywords:
        return True
    combined = "\n".join(r.get("content") or "" for r in matched_rows)
    return all(kw in combined for kw in expected_keywords)


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--base-url", default="http://127.0.0.1:18080")
    ap.add_argument("--dataset", default="docs/enterprise/eval/golden_rag_cn_30.json")
    ap.add_argument("--output", default="")
    ap.add_argument("--admin-password", default=os.environ.get("RAG_EVAL_ADMIN_PW", ""))
    ap.add_argument("--user-password", default=os.environ.get("RAG_EVAL_USER_PW", ""))
    args = ap.parse_args()

    base = args.base_url.rstrip("/")
    ds = json.loads(Path(args.dataset).read_text(encoding="utf-8"))
    cases = ds["cases"]

    role_creds = {
        "admin": ("admin@fengfan.local", [args.admin_password, "Test1234!", "Fengfan@2026", "Admin123!"]),
        "rd_employee": ("lisi@fengfan.local", [args.user_password, "Test1234!", "Fengfan@2026"]),
        "mkt_employee": ("market@fengfan.local", [args.user_password, "Test1234!", "Fengfan@2026"]),
    }

    tokens: dict[str, str] = {}
    role_kbs: dict[str, list[str]] = {}
    tokens["admin"] = login_with_candidates(base, *role_creds["admin"])
    tokens["rd_employee"] = login_with_candidates(base, *role_creds["rd_employee"])
    try:
        tokens["mkt_employee"] = login_with_candidates(base, *role_creds["mkt_employee"])
    except RuntimeError:
        tokens["mkt_employee"] = switch_tenant(base, tokens["admin"], 12)
    for role, tok in tokens.items():
        role_kbs[role] = list_accessible_kbs(base, tok)

    qa_cfg = get_quick_answer_retrieval_cfg(base, tokens["admin"])
    vec_th = float(qa_cfg.get("vector_threshold", 0.5))
    kw_th = float(qa_cfg.get("keyword_threshold", 0.3))
    emb_top_k = int(qa_cfg.get("embedding_top_k", 10))
    rerank_top_k = int(qa_cfg.get("rerank_top_k", 10))
    rerank_th = float(qa_cfg.get("rerank_threshold", 0.3))

    print(
        f"[eval-config] embedding_top_k={emb_top_k} vector_threshold={vec_th} "
        f"keyword_threshold={kw_th} rerank_top_k={rerank_top_k} rerank_threshold={rerank_th}"
    )

    pos_total = 0
    top1_hits = 0
    recall5_hits = 0
    iso_total = 0
    iso_pass = 0
    neg_total = 0
    neg_reject = 0
    latencies: list[float] = []
    details: list[dict[str, Any]] = []

    for case in cases:
        role = case["role"]
        tok = tokens[role]
        kb_ids = role_kbs[role]
        payload = {
            "query": case["query"],
            "knowledge_base_ids": kb_ids,
            "vector_threshold": vec_th,
            "keyword_threshold": kw_th,
            "match_count": max(emb_top_k, rerank_top_k),
            "rerank": {
                "enabled": True,
                "top_k": rerank_top_k,
                "threshold": rerank_th,
            },
        }
        code, data, raw, ms = http_json(
            f"{base}/api/v1/knowledge-search",
            method="POST",
            payload=payload,
            headers={"Authorization": f"Bearer {tok}"},
        )
        latencies.append(ms)
        rows = (data.get("data") if isinstance(data, dict) else None) or []
        meta = (data.get("meta") if isinstance(data, dict) else None) or {}
        rerank_meta = meta.get("rerank") or {}

        cid = case["id"]
        cat = case["category"]
        passed = False
        reason = ""

        if code != 200:
            reason = f"http_{code}: {raw[:160]}"
        elif case.get("expect_no_hit"):
            neg_total += 1
            # Negative case passes if 0 rows returned OR rerank outcome rejected/all_below_threshold OR top model_score < rerank_th
            outcome = rerank_meta.get("outcome", "")
            top_score = float(rerank_meta.get("top_score", 0.0) or 0.0)
            if len(rows) == 0 or outcome == "all_below_threshold" or (rerank_meta.get("applied") and top_score < rerank_th):
                neg_reject += 1
                passed = True
                reason = f"rejected (rows={len(rows)}, outcome={outcome}, top_score={top_score:.3f})"
            else:
                reason = f"false_positive (rows={len(rows)}, top1={(rows[0].get('knowledge_title') if rows else '')}, top_score={top_score:.3f})"
        elif case.get("expect_absent_kb_ids"):
            iso_total += 1
            banned_kbs = set(case["expect_absent_kb_ids"])
            banned_kws = case.get("banned_keywords") or []
            leaked_kb = [r.get("knowledge_base_id") for r in rows if r.get("knowledge_base_id") in banned_kbs]
            leaked_kw = [kw for kw in banned_kws if any(kw in (r.get("content") or "") for r in rows)]
            if not leaked_kb and not leaked_kw:
                iso_pass += 1
                passed = True
                reason = f"isolated (rows={len(rows)})"
            else:
                reason = f"isolation_leak kb={leaked_kb} kw={leaked_kw}"
        else:
            pos_total += 1
            exp_titles = case.get("expected_doc_titles") or []
            exp_kws = case.get("expected_keywords") or []
            exp_kbs = set(case.get("expected_kb_ids") or [])

            top1_ok = False
            if rows:
                r0 = rows[0]
                kb_ok = (not exp_kbs) or (r0.get("knowledge_base_id") in exp_kbs)
                top1_ok = kb_ok and _row_matches_doc_and_kw(r0, exp_titles, exp_kws)

            top5 = rows[:5]
            top5_filtered = [r for r in top5 if (not exp_kbs) or (r.get("knowledge_base_id") in exp_kbs)]
            recall5_ok = _rows_cover_all_keywords(top5_filtered, exp_titles, exp_kws)

            if top1_ok:
                top1_hits += 1
            if recall5_ok:
                recall5_hits += 1
            passed = recall5_ok
            top1_title = rows[0].get("knowledge_title", "") if rows else "<empty>"
            reason = f"top1={'OK' if top1_ok else 'MISS'}({top1_title}) recall5={'OK' if recall5_ok else 'MISS'} rows={len(rows)}"

        print(f"[{cid:8s}] [{'PASS' if passed else 'FAIL'}] ({ms:6.1f}ms) {reason}")
        details.append({
            "id": cid,
            "category": cat,
            "passed": passed,
            "latency_ms": round(ms, 2),
            "result_count": len(rows),
            "reason": reason,
        })

    avg_ms = statistics.mean(latencies) if latencies else 0.0
    p95_ms = sorted(latencies)[int(0.95 * (len(latencies) - 1))] if latencies else 0.0
    summary = {
        "positive_total": pos_total,
        "recall_at_5": round(recall5_hits / pos_total, 4) if pos_total else 0.0,
        "recall_at_5_count": recall5_hits,
        "top1_hit_rate": round(top1_hits / pos_total, 4) if pos_total else 0.0,
        "top1_hit_count": top1_hits,
        "isolation_total": iso_total,
        "isolation_pass_count": iso_pass,
        "isolation_pass_rate": round(iso_pass / iso_total, 4) if iso_total else 0.0,
        "negative_total": neg_total,
        "negative_reject_count": neg_reject,
        "negative_reject_rate": round(neg_reject / neg_total, 4) if neg_total else 0.0,
        "avg_latency_ms": round(avg_ms, 2),
        "p95_latency_ms": round(p95_ms, 2),
        "config": {
            "embedding_top_k": emb_top_k,
            "vector_threshold": vec_th,
            "keyword_threshold": kw_th,
            "rerank_top_k": rerank_top_k,
            "rerank_threshold": rerank_th,
        },
        "details": details,
    }
    print(
        f"\n=== Summary: Recall@5={recall5_hits}/{pos_total} ({summary['recall_at_5']*100:.1f}%), "
        f"Top-1={top1_hits}/{pos_total} ({summary['top1_hit_rate']*100:.1f}%), "
        f"Isolation={iso_pass}/{iso_total}, NegReject={neg_reject}/{neg_total} "
        f"({summary['negative_reject_rate']*100:.1f}%), Avg={avg_ms:.1f}ms, P95={p95_ms:.1f}ms ==="
    )
    if args.output:
        Path(args.output).parent.mkdir(parents=True, exist_ok=True)
        Path(args.output).write_text(json.dumps(summary, ensure_ascii=False, indent=2), encoding="utf-8")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
