#!/usr/bin/env python3
"""Unit tests for S2-d scripts/dspy-optimizer/optimize_prompt.py."""
from __future__ import annotations

import json
import unittest
from pathlib import Path

from optimize_prompt import optimize_prompt, score_prompt_candidate


class TestDSPyOptimizer(unittest.TestCase):
    def test_optimizer_improves_over_naive_baseline(self) -> None:
        ds = json.loads((Path(__file__).parent / "sample_dataset.json").read_text(encoding="utf-8"))
        naive = "你是企业助手，请回答用户问题。"
        res = optimize_prompt(naive, ds)
        self.assertGreater(res["candidate_score"], res["baseline_score"])
        self.assertGreater(res["improvement"], 10.0)
        self.assertIn("未查到", res["proposed_prompt"])
        self.assertIn("450 元", res["proposed_prompt"])
        self.assertGreaterEqual(res["evaluated_candidates"], 4)

    def test_negative_control_penalizes_missing_refusal_rule(self) -> None:
        ds = [{"question": "不存在的政策", "expected_key_phrases": [], "expect_no_answer": True}]
        with_guard = score_prompt_candidate("严格依据原文溯源作答，未查到信息严禁编造。", ds)
        no_guard = score_prompt_candidate("请自由发挥回答任何问题。", ds)
        self.assertGreater(with_guard["groundedness"], no_guard["groundedness"] + 25.0)


if __name__ == "__main__":
    unittest.main()
