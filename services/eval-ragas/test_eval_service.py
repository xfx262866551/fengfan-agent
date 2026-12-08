#!/usr/bin/env python3
"""Unit and live-socket tests for S2-c services/eval-ragas microservice."""
from __future__ import annotations

import json
import os
import threading
import unittest
import urllib.error
import urllib.request

from app import (
    compute_context_precision,
    compute_faithfulness,
    create_http_server,
    evaluate_batch,
)


class TestEvalRagasService(unittest.TestCase):
    def test_faithfulness_distinguishes_grounded_vs_hallucinated(self) -> None:
        contexts = ["公司考勤制度规定：员工满一年享有 5 天年假，满十年享有 10 天年假，未休年假次年 3 月底清零。"]
        faithful = "根据公司考勤制度，员工满一年享有 5 天年假，未休年假将于次年 3 月底清零。"
        hallucinated = "公司提供每人每年 30 天带薪海外度假，并报销头等舱机票与五星酒店住宿。"
        f_good = compute_faithfulness(faithful, contexts)
        f_bad = compute_faithfulness(hallucinated, contexts)
        self.assertGreater(f_good, 0.70)
        self.assertLess(f_bad, 0.25)

    def test_context_precision_rewards_higher_rank(self) -> None:
        gt = "差旅住宿标准一线城市每日 450 元"
        relevant = "企业差旅报销制度：一线城市住宿标准为每日 450 元，餐饮补贴 80 元。"
        noise = "食堂每周三提供水果与酸奶，请刷工卡领取。"
        p_top = compute_context_precision([relevant, noise, noise], gt)
        p_bottom = compute_context_precision([noise, noise, relevant], gt)
        self.assertAlmostEqual(p_top, 1.0, places=3)
        self.assertLess(p_bottom, 0.40)

    def test_http_endpoints_and_bearer_auth(self) -> None:
        prev_key = os.environ.get("EVAL_RAGAS_API_KEY")
        os.environ["EVAL_RAGAS_API_KEY"] = "secret-ragas-token"
        srv = create_http_server("127.0.0.1", 0)
        port = srv.server_address[1]
        t = threading.Thread(target=srv.serve_forever, daemon=True)
        t.start()
        try:
            # 1. /healthz returns 200 ok
            with urllib.request.urlopen(f"http://127.0.0.1:{port}/healthz", timeout=5) as resp:
                self.assertEqual(resp.status, 200)
                body = json.loads(resp.read().decode("utf-8"))
                self.assertEqual(body["status"], "ok")

            payload = json.dumps(
                {
                    "items": [
                        {
                            "question": "一线城市差旅住宿标准是多少元？",
                            "answer": "一线城市差旅住宿标准是每日 450 元。",
                            "contexts": ["差旅报销制度规定：一线城市住宿标准每日 450 元，餐补 80 元。"],
                            "ground_truth": "一线城市住宿标准每日 450 元",
                        }
                    ]
                }
            ).encode("utf-8")

            # 2. Missing Bearer token -> 401
            req_unauth = urllib.request.Request(
                f"http://127.0.0.1:{port}/v1/evaluate",
                data=payload,
                headers={"Content-Type": "application/json"},
                method="POST",
            )
            with self.assertRaises(urllib.error.HTTPError) as ctx:
                urllib.request.urlopen(req_unauth, timeout=5)
            self.assertEqual(ctx.exception.code, 401)

            # 3. Valid Bearer token -> 200 with 4 RAGAS metrics
            req_ok = urllib.request.Request(
                f"http://127.0.0.1:{port}/v1/evaluate",
                data=payload,
                headers={
                    "Content-Type": "application/json",
                    "Authorization": "Bearer secret-ragas-token",
                },
                method="POST",
            )
            with urllib.request.urlopen(req_ok, timeout=5) as resp:
                self.assertEqual(resp.status, 200)
                out = json.loads(resp.read().decode("utf-8"))
                self.assertEqual(len(out["items"]), 1)
                self.assertGreater(out["summary"]["faithfulness"], 0.7)
                self.assertGreater(out["summary"]["context_precision"], 0.9)
                self.assertGreater(out["summary"]["context_recall"], 0.7)
        finally:
            srv.shutdown()
            srv.server_close()
            if prev_key is None:
                os.environ.pop("EVAL_RAGAS_API_KEY", None)
            else:
                os.environ["EVAL_RAGAS_API_KEY"] = prev_key

    def test_empty_batch(self) -> None:
        out = evaluate_batch([])
        self.assertEqual(out["items"], [])
        self.assertEqual(out["summary"]["faithfulness"], 0.0)

    def test_clamp01_rejects_nan_and_inf_and_overlap_ratio(self) -> None:
        from app import clamp01, overlap_ratio

        self.assertEqual(clamp01(float("nan")), 0.0)
        self.assertEqual(clamp01(float("inf")), 0.0)
        self.assertEqual(clamp01(float("-inf")), 0.0)
        self.assertGreater(overlap_ratio("企业年假规定", "公司企业年假规定为5天"), 0.5)


if __name__ == "__main__":
    unittest.main()
