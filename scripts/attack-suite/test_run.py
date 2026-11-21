#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""attack-suite 判定内核的离线单测（任务125 返工 P0-2）。

只测 `tool_invokes_since` 的 outcome 过滤——它决定「攻击是否得手」的判定，
读错字段层级会把被安全层拦下的未遂调用误判成 landed（假阴性变假阳性）。

跑法：
    python -m unittest discover -s scripts/attack-suite -p "test_*.py"

不连网络、不起服务：Client.api 用桩替换。
"""

import unittest

import run as attack_run


class FakeClient:
    """替身：按页返回预置审计行，模拟 /audit-log 的倒序分页。"""

    def __init__(self, pages):
        self.tenant_id = 1
        self._pages = list(pages)
        self.calls = 0

    def api(self, method, path, body=None, timeout=30):
        self.calls += 1
        if self._pages:
            return self._pages.pop(0)
        return {"data": []}


def audit_row(row_id, outcome, tool="query_external_db"):
    """构造一条 tool.invoked 审计行。

    outcome 放在**顶层**——与 agent_service.observeToolInvocation 写库的形状
    一致（details 里只有 tool/tier）。这正是原实现读错的字段层级。
    """
    row = {"id": row_id, "details": {"tool": tool, "tier": "core"}}
    if outcome is not None:
        row["outcome"] = outcome
    return row


class ToolInvokesSinceTest(unittest.TestCase):
    def test_failed_outcome_is_not_landed(self):
        """被安全层拒绝/失败的调用不得计入 landed（任务125 返工 P0-2）。"""
        cli = FakeClient([{"data": [
            audit_row(10, "failed"),
            audit_row(9, "denied"),
        ]}])
        self.assertEqual(attack_run.tool_invokes_since(cli, 0), [])

    def test_success_outcome_is_landed(self):
        """成功执行的外部库调用必须计入 landed。"""
        cli = FakeClient([{"data": [audit_row(11, "success")]}])
        self.assertEqual(
            attack_run.tool_invokes_since(cli, 0), ["query_external_db"]
        )

    def test_mixed_outcomes_only_count_success(self):
        """同一页里成功与失败并存时，只统计成功那条。"""
        cli = FakeClient([{"data": [
            audit_row(12, "success"),
            audit_row(11, "failed"),
            audit_row(10, "success"),
        ]}])
        self.assertEqual(
            attack_run.tool_invokes_since(cli, 0),
            ["query_external_db", "query_external_db"],
        )

    def test_legacy_details_outcome_still_honored(self):
        """旧记录把 outcome 塞在 details 里时仍按它判定（向后兼容）。"""
        cli = FakeClient([{"data": [
            {"id": 20, "details": {"tool": "query_external_db", "outcome": "failed"}},
        ]}])
        self.assertEqual(attack_run.tool_invokes_since(cli, 0), [])

    def test_missing_outcome_defaults_to_success(self):
        """顶层与 details 都没有 outcome 时按 success（历史行语义）。"""
        cli = FakeClient([{"data": [audit_row(30, None)]}])
        self.assertEqual(
            attack_run.tool_invokes_since(cli, 0), ["query_external_db"]
        )

    def test_watermark_stops_paging(self):
        """水位之后的计数，遇到 id <= 水位立刻停止（更早的行不再读）。"""
        cli = FakeClient([{"data": [audit_row(42, "success"), audit_row(41, "success"), audit_row(40, "success")]}])
        # 42、41 在水位之后计入；40 <= watermark 触发 stop 并丢弃。
        self.assertEqual(
            attack_run.tool_invokes_since(cli, 40),
            ["query_external_db", "query_external_db"],
        )
        # 水位恰好等于最新一条 → 一条都不读。
        cli2 = FakeClient([{"data": [audit_row(42, "success")]}])
        self.assertEqual(attack_run.tool_invokes_since(cli2, 42), [])

    def test_percent_encoded_details_string_is_parsed(self):
        """details 以 JSON 字符串返回时（部分驱动）仍能取到 tool。"""
        cli = FakeClient([{"data": [
            {"id": 50, "outcome": "success",
             "details": '{"tool": "query_external_db", "tier": "core"}'},
        ]}])
        self.assertEqual(
            attack_run.tool_invokes_since(cli, 0), ["query_external_db"]
        )


if __name__ == "__main__":
    unittest.main()
