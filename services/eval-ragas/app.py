#!/usr/bin/env python3
"""
S2-c: Fengfan RAGAS Evaluation Microservice (FastAPI + zero-dependency HTTP dual-mode).

Endpoints:
  GET  /healthz      -> service health and active evaluation engine
  POST /v1/evaluate  -> computes RAGAS 4 metrics per item + batch summary:
                        faithfulness, answer_relevancy, context_precision (AP@K), context_recall

Environment variables:
  EVAL_RAGAS_HOST         Bind address (default: 0.0.0.0)
  EVAL_RAGAS_PORT         Port (default: 8022)
  EVAL_RAGAS_API_KEY      Optional Bearer token required on /v1/evaluate
  EVAL_LLM_BASE_URL       Optional OpenAI-compatible base URL for LLM-backed RAGAS
  EVAL_LLM_API_KEY        Optional API key for EVAL_LLM_BASE_URL
  EVAL_LLM_MODEL          Optional model name (default: deepseek-chat)
"""
from __future__ import annotations

import hmac
import json
import math
import os
import re
import sys
import urllib.error
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from typing import Any

SERVICE_NAME = "fengfan-eval-ragas"
CJK_RE = re.compile(r"[\u4e00-\u9fff]+")
WORD_RE = re.compile(r"[a-z0-9_]{2,}")
SENT_SPLIT_RE = re.compile(r"[。！？!?\n;；]+")


def clamp01(v: float) -> float:
    val = float(v)
    if not math.isfinite(val):
        return 0.0
    return max(0.0, min(1.0, val))


def round4(v: float) -> float:
    return round(clamp01(v), 4)


_MAX_EVAL_FIELD_CHARS = 65_536


def extract_tokens(text: str) -> set[str]:
    """Extract lowercase ASCII words + CJK character bigrams for bilingual (CN/EN) evaluation."""
    if not text:
        return set()
    low = text[:_MAX_EVAL_FIELD_CHARS].lower()
    tokens: set[str] = set(WORD_RE.findall(low))
    for seg in CJK_RE.findall(low):
        if len(seg) == 1:
            tokens.add(seg)
        else:
            for i in range(len(seg) - 1):
                tokens.add(seg[i : i + 2])
    return tokens


def overlap_ratio(src: str, target: str) -> float:
    src_toks = extract_tokens(src)
    if not src_toks or not target:
        return 0.0
    tgt_toks = extract_tokens(target)
    if not tgt_toks:
        return 0.0
    return clamp01(len(src_toks & tgt_toks) / len(src_toks))


def split_claims(answer: str) -> list[str]:
    claims = [s.strip() for s in SENT_SPLIT_RE.split(answer or "") if len(s.strip()) >= 3]
    return claims if claims else ([answer.strip()] if (answer or "").strip() else [])


def compute_faithfulness(answer: str, contexts: list[str]) -> float:
    """RAGAS Faithfulness: fraction of atomic answer claims supported by retrieved contexts."""
    if not contexts:
        return 0.0
    claims = split_claims(answer)
    if not claims:
        return 0.0
    joined_ctx = "\n".join(contexts)
    supported = 0.0
    for claim in claims:
        ov = overlap_ratio(claim, joined_ctx)
        if ov >= 0.45:
            supported += 1.0
        elif ov >= 0.25:
            supported += ov
    return clamp01(supported / len(claims))


def compute_context_precision(contexts: list[str], reference: str) -> float:
    """RAGAS Context Precision: rank-weighted Average Precision@K over relevant retrieved chunks."""
    if not contexts or not (reference or "").strip():
        return 0.0
    rel_seen = 0
    weighted_prec_sum = 0.0
    for rank_idx, chunk in enumerate(contexts, start=1):
        if overlap_ratio(reference, chunk) >= 0.25:
            rel_seen += 1
            weighted_prec_sum += rel_seen / rank_idx
    if rel_seen == 0:
        return 0.0
    return clamp01(weighted_prec_sum / rel_seen)


def compute_context_recall(ground_truth: str, contexts: list[str]) -> float:
    """RAGAS Context Recall: fraction of ground-truth statements/facts covered by contexts."""
    if not contexts:
        return 0.0
    gt = (ground_truth or "").strip()
    if not gt:
        return 0.0
    return overlap_ratio(gt, "\n".join(contexts))


def compute_answer_relevancy(question: str, answer: str) -> float:
    """RAGAS Answer Relevancy: alignment between user query intent and candidate answer."""
    if not (question or "").strip() or not (answer or "").strip():
        return 0.0
    return overlap_ratio(question, answer)


def _llm_judge_ragas_item(item: dict[str, Any]) -> dict[str, float] | None:
    """Optional OpenAI-compatible LLM-backed RAGAS scorer when EVAL_LLM_BASE_URL + EVAL_LLM_API_KEY
    AND explicit privacy opt-in EVAL_ALLOW_EXTERNAL_CONTEXT=true are set (A72 privacy redline)."""
    if os.environ.get("EVAL_ALLOW_EXTERNAL_CONTEXT", "").strip().lower() not in ("1", "true", "yes"):
        return None
    base = os.environ.get("EVAL_LLM_BASE_URL", "").strip().rstrip("/")
    api_key = os.environ.get("EVAL_LLM_API_KEY", "").strip()
    if not base or not api_key:
        return None
    model = os.environ.get("EVAL_LLM_MODEL", "deepseek-chat").strip() or "deepseek-chat"
    endpoint = base if base.endswith("/chat/completions") else f"{base}/chat/completions"

    contexts = item.get("contexts") or []
    ctx_blob = "\n---\n".join(str(c)[:600] for c in contexts[:5])
    prompt = (
        "Score the RAG output strictly in JSON with keys "
        "faithfulness, answer_relevancy, context_precision, context_recall (floats 0.0-1.0).\n"
        f"Question: {item.get('question', '')}\n"
        f"Ground Truth: {item.get('ground_truth', '')}\n"
        f"Contexts:\n{ctx_blob}\n"
        f"Answer: {item.get('answer', '')}"
    )
    req_body = json.dumps(
        {
            "model": model,
            "temperature": 0,
            "max_tokens": 180,
            "messages": [
                {"role": "system", "content": "Output ONLY valid JSON with the 4 numeric RAGAS metrics."},
                {"role": "user", "content": prompt},
            ],
        }
    ).encode("utf-8")
    req = urllib.request.Request(
        endpoint,
        data=req_body,
        headers={"Content-Type": "application/json", "Authorization": f"Bearer {api_key}"},
        method="POST",
    )
    try:
        with urllib.request.urlopen(req, timeout=20) as resp:
            data = json.loads(resp.read().decode("utf-8", errors="replace"))
        content = data["choices"][0]["message"]["content"]
        s, e = content.find("{"), content.rfind("}")
        if s >= 0 and e > s:
            parsed = json.loads(content[s : e + 1])
            return {
                "faithfulness": round4(parsed.get("faithfulness", 0.0)),
                "answer_relevancy": round4(parsed.get("answer_relevancy", 0.0)),
                "context_precision": round4(parsed.get("context_precision", 0.0)),
                "context_recall": round4(parsed.get("context_recall", 0.0)),
            }
    except Exception:
        return None
    return None


def active_engine_name() -> str:
    if (
        os.environ.get("EVAL_ALLOW_EXTERNAL_CONTEXT", "").strip().lower() in ("1", "true", "yes")
        and os.environ.get("EVAL_LLM_BASE_URL", "").strip()
        and os.environ.get("EVAL_LLM_API_KEY", "").strip()
    ):
        return "llm+ragas"
    try:
        import ragas  # type: ignore  # noqa: F401
        return "ragas_installed_deterministic"
    except Exception:
        return "deterministic_ragas"


def evaluate_batch(items: list[dict[str, Any]]) -> dict[str, Any]:
    """Evaluate a list of RAG samples and return item-level + summary RAGAS scores."""
    scored: list[dict[str, float]] = []
    used_llm = False
    for it in items:
        llm_res = _llm_judge_ragas_item(it)
        if llm_res is not None:
            used_llm = True
            scored.append(llm_res)
            continue

        q = str(it.get("question") or "")
        a = str(it.get("answer") or "")
        ctxs = [str(c) for c in (it.get("contexts") or []) if str(c).strip()]
        gt = str(it.get("ground_truth") or "")
        ref = gt if gt.strip() else q

        scored.append(
            {
                "faithfulness": round4(compute_faithfulness(a, ctxs)),
                "answer_relevancy": round4(compute_answer_relevancy(q, a)),
                "context_precision": round4(compute_context_precision(ctxs, ref)),
                "context_recall": round4(compute_context_recall(ref, ctxs)),
            }
        )

    n = len(scored)
    if n == 0:
        summary = {
            "faithfulness": 0.0,
            "answer_relevancy": 0.0,
            "context_precision": 0.0,
            "context_recall": 0.0,
        }
    else:
        summary = {
            "faithfulness": round4(sum(x["faithfulness"] for x in scored) / n),
            "answer_relevancy": round4(sum(x["answer_relevancy"] for x in scored) / n),
            "context_precision": round4(sum(x["context_precision"] for x in scored) / n),
            "context_recall": round4(sum(x["context_recall"] for x in scored) / n),
        }

    return {
        "engine": "llm+ragas" if used_llm else active_engine_name(),
        "summary": summary,
        "items": scored,
    }


def check_bearer_auth(auth_header: str) -> bool:
    expected = os.environ.get("EVAL_RAGAS_API_KEY", "").strip()
    # P1-13: Fail-closed when EVAL_RAGAS_API_KEY is unset or empty.
    if not expected:
        return False
    prefix = "Bearer "
    if not auth_header.startswith(prefix):
        return False
    provided = auth_header[len(prefix) :].strip()
    return hmac.compare_digest(provided, expected)


class _RagasHTTPHandler(BaseHTTPRequestHandler):
    def log_message(self, fmt: str, *args: Any) -> None:  # noqa: D401
        sys.stdout.write(f"[eval-ragas] {fmt % args}\n")
        sys.stdout.flush()

    def _write_json(self, code: int, obj: Any) -> None:
        raw = json.dumps(obj, ensure_ascii=False).encode("utf-8")
        self.send_response(code)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def do_GET(self) -> None:
        if self.path.split("?", 1)[0] == "/healthz":
            auth_ok = bool(os.environ.get("EVAL_RAGAS_API_KEY", "").strip())
            self._write_json(
                200,
                {
                    "status": "ok" if auth_ok else "unconfigured",
                    "service": SERVICE_NAME,
                    "engine": active_engine_name(),
                    "auth_configured": auth_ok,
                },
            )
            return
        self._write_json(404, {"error": "not found"})

    def do_POST(self) -> None:
        if self.path.split("?", 1)[0] != "/v1/evaluate":
            self._write_json(404, {"error": "not found"})
            return
        if not check_bearer_auth(self.headers.get("Authorization", "")):
            self._write_json(401, {"error": "unauthorized"})
            return
        try:
            length = int(self.headers.get("Content-Length", "0") or 0)
        except ValueError:
            self._write_json(400, {"error": "invalid Content-Length header"})
            return
        if length <= 0 or length > 8 * 1024 * 1024:
            self._write_json(400, {"error": "invalid payload size"})
            return
        try:
            body = json.loads(self.rfile.read(length).decode("utf-8"))
        except Exception as exc:
            self._write_json(400, {"error": f"invalid json: {exc}"})
            return
        if not isinstance(body, dict):
            self._write_json(400, {"error": "request body must be a JSON object"})
            return
        items = body.get("items")
        if not isinstance(items, list) or len(items) > 200 or not all(isinstance(x, dict) for x in items):
            self._write_json(400, {"error": "items must be an array of objects with at most 200 entries"})
            return
        self._write_json(200, evaluate_batch(items))


def create_http_server(host: str = "127.0.0.1", port: int = 8022) -> ThreadingHTTPServer:
    return ThreadingHTTPServer((host, port), _RagasHTTPHandler)


# Optional FastAPI ASGI app exported when FastAPI is installed in Docker/production.
try:
    from fastapi import FastAPI, Header, HTTPException, Request  # type: ignore

    app = FastAPI(title="Fengfan Eval RAGAS Microservice", version="1.0.0")
    _MAX_PAYLOAD_BYTES = 8 * 1024 * 1024

    @app.get("/healthz")
    def _healthz() -> dict[str, Any]:
        auth_ok = bool(os.environ.get("EVAL_RAGAS_API_KEY", "").strip())
        return {
            "status": "ok" if auth_ok else "unconfigured",
            "service": SERVICE_NAME,
            "engine": active_engine_name(),
            "auth_configured": auth_ok,
        }

    @app.post("/v1/evaluate")
    async def _evaluate(request: Request, authorization: str = Header(default="")) -> dict[str, Any]:
        if not check_bearer_auth(authorization):
            raise HTTPException(status_code=401, detail="unauthorized")
        content_length = request.headers.get("content-length")
        if content_length:
            try:
                if int(content_length) > _MAX_PAYLOAD_BYTES:
                    raise HTTPException(status_code=413, detail="payload too large")
            except ValueError:
                raise HTTPException(status_code=400, detail="invalid Content-Length header")
        raw = await request.body()
        if not raw or len(raw) > _MAX_PAYLOAD_BYTES:
            raise HTTPException(status_code=413 if len(raw) > _MAX_PAYLOAD_BYTES else 400, detail="invalid payload size")
        try:
            payload = json.loads(raw.decode("utf-8"))
        except Exception as exc:
            raise HTTPException(status_code=400, detail=f"invalid json: {exc}")
        if not isinstance(payload, dict):
            raise HTTPException(status_code=400, detail="request body must be a JSON object")
        items = payload.get("items")
        if not isinstance(items, list) or len(items) > 200 or not all(isinstance(x, dict) for x in items):
            raise HTTPException(status_code=400, detail="items must be an array of objects with at most 200 entries")
        return evaluate_batch(items)
except ImportError:
    app = None


if __name__ == "__main__":
    bind_host = os.environ.get("EVAL_RAGAS_HOST", "127.0.0.1")
    bind_port = int(os.environ.get("EVAL_RAGAS_PORT", "8022"))
    try:
        if app is not None:
            import uvicorn  # type: ignore

            uvicorn.run(app, host=bind_host, port=bind_port, log_level="info")
            sys.exit(0)
    except ImportError:
        pass
    srv = create_http_server(bind_host, bind_port)
    print(f"[eval-ragas] listening on http://{bind_host}:{bind_port} (engine={active_engine_name()})", flush=True)
    srv.serve_forever()
