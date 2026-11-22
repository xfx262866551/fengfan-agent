#!/usr/bin/env python3
"""WeKnora 标准 ERP MCP Server 单元测试套件（无需外网或真实 ERP 实例）。

覆盖：
  1. MockERPAdapter 与 6 个 MCP 工具函数（库存/低库存预警/销售/逾期/采购/AR-AP/请购草稿）
  2. KingdeeAdapter（LoginByAppSecret Cookie 捕获、ExecuteBillQuery STK_Inventory 等解析、
     Session 过期自动重登、PUR_Requisition Save 严格 IsAutoSubmitAndAudit=False）
  3. YonyouAdapter（selfAppAuth HMAC-SHA256 签名与 URL 编码校验、access_token 缓存与过期刷新、
     YonBIP 库存/订单/AR-AP 解析、请购草稿 draft-only 负载）
  4. MCPServer 工具注册检查与 MCPAuthMiddleware Bearer 鉴权检查
"""

from __future__ import annotations

import asyncio
import base64
from datetime import date
import hashlib
import hmac
import json
import os
from pathlib import Path
import sys
import unittest
from unittest import mock
import urllib.parse

# 确保直接 `python examples/mcp-erp-server/test_tools.py` 时可导入同目录模块
SERVER_DIR = Path(__file__).resolve().parent
if str(SERVER_DIR) not in sys.path:
    sys.path.insert(0, str(SERVER_DIR))

from adapters import ERPAdapterError, HTTPResponse, KingdeeAdapter, MockERPAdapter, YonyouAdapter
from adapters.yonyou import compute_self_app_signature
import server as erp_server


class TestMockERPAndTools(unittest.TestCase):
    def setUp(self) -> None:
        self.adapter = MockERPAdapter()
        erp_server.set_adapter(self.adapter)

    def tearDown(self) -> None:
        erp_server.set_adapter(None)

    def test_adapter_status(self) -> None:
        res = erp_server.erp_adapter_status()
        self.assertEqual(res["adapter"], "mock")
        self.assertTrue(res["connected"])

    def test_query_inventory_and_low_stock_filter(self) -> None:
        all_rows = erp_server.erp_query_inventory()
        self.assertEqual(all_rows["count"], 10)
        self.assertEqual(all_rows["low_stock_count"], 4)

        low_only = erp_server.erp_query_inventory(low_stock_only=True)
        self.assertEqual(low_only["count"], 4)
        codes = {r["material_code"] for r in low_only["items"]}
        self.assertEqual(codes, {"MAT-1001", "MAT-1002", "MAT-1005", "MAT-1008"})
        for item in low_only["items"]:
            self.assertTrue(item["low_stock"])
            self.assertLess(item["available_qty"], item["safety_stock_qty"])

        wh_filtered = erp_server.erp_query_inventory(keyword="伺服", warehouse="成品总仓")
        self.assertEqual(wh_filtered["count"], 1)
        self.assertEqual(wh_filtered["items"][0]["material_code"], "MAT-1001")

    def test_query_sales_orders_and_overdue_only(self) -> None:
        all_sales = erp_server.erp_query_sales_orders()
        self.assertEqual(all_sales["count"], 9)
        self.assertEqual(all_sales["overdue_count"], 3)

        overdue = erp_server.erp_query_sales_orders(overdue_only=True)
        self.assertEqual(overdue["count"], 3)
        bill_nos = {o["bill_no"] for o in overdue["orders"]}
        self.assertEqual(bill_nos, {"SO-202610-002", "SO-202611-001", "SO-202611-002"})

        by_customer = erp_server.erp_query_sales_orders(customer="苏州智联")
        self.assertEqual(by_customer["count"], 1)
        self.assertEqual(by_customer["orders"][0]["bill_no"], "SO-202610-002")

    def test_query_purchase_orders(self) -> None:
        res = erp_server.erp_query_purchase_orders(supplier="汇川")
        self.assertEqual(res["count"], 2)
        self.assertAlmostEqual(res["total_amount"], 128000.0)

        transit = erp_server.erp_query_purchase_orders(status="在途")
        self.assertEqual(transit["count"], 1)
        self.assertEqual(transit["orders"][0]["bill_no"], "PO-202611-003")

    def test_query_ar_ap_summary(self) -> None:
        res = erp_server.erp_query_ar_ap_summary(kind="all")
        self.assertEqual(res["receivable"]["count"], 6)
        self.assertEqual(res["payable"]["count"], 4)
        self.assertEqual(res["receivable"]["overdue_count"], 3)
        self.assertAlmostEqual(res["receivable"]["overdue_amount"], 149750.0)
        self.assertEqual(res["payable"]["overdue_count"], 1)
        self.assertAlmostEqual(res["payable"]["overdue_amount"], 26800.0)

        ar_only = erp_server.erp_query_ar_ap_summary(kind="ar", counterparty="宁波海通")
        self.assertEqual(ar_only["receivable"]["count"], 1)
        self.assertEqual(ar_only["payable"]["count"], 0)
        self.assertAlmostEqual(ar_only["total_unsettled_receivable"], 32250.0)

    def test_create_purchase_requisition_draft_never_auto_audits(self) -> None:
        draft = erp_server.erp_create_purchase_requisition(
            material_code="MAT-1001",
            qty=50,
            need_date="2026-11-30",
            reason="伺服电机低于安全库存补库",
            requester="张工",
        )
        self.assertTrue(draft["bill_no"].startswith("PR-"))
        self.assertEqual(draft["status"], "draft_saved_pending_erp_audit")
        self.assertFalse(draft["auto_audited"])
        self.assertEqual(draft["material_name"], "工业伺服电机 400W")
        self.assertEqual(erp_server.erp_adapter_status()["draft_count"], 1)

        with self.assertRaises(ERPAdapterError):
            erp_server.erp_create_purchase_requisition(
                material_code="MAT-1001",
                qty=0,
                need_date="2026-11-30",
                reason="invalid qty",
            )


class TestKingdeeAdapter(unittest.TestCase):
    def test_login_cookie_query_relogin_and_draft_save(self) -> None:
        calls: list[dict[str, object]] = []
        session_counter = {"n": 0}
        expired_once = {"done": False}

        def fake_transport(method: str, url: str, headers: dict[str, str], body: bytes | None, timeout: float) -> HTTPResponse:
            payload = json.loads(body.decode("utf-8")) if body else {}
            calls.append({"method": method, "url": url, "headers": headers, "payload": payload})

            if url.endswith("LoginByAppSecret.common.kdsvc"):
                session_counter["n"] += 1
                sid = f"sid-{session_counter['n']}"
                return HTTPResponse(
                    status=200,
                    headers={"Set-Cookie": f"kdservice-sessionid={sid}; Path=/; HttpOnly"},
                    body=json.dumps({"LoginResultType": 1, "IsSuccessByAPI": True}).encode("utf-8"),
                )

            if url.endswith("ExecuteBillQuery.common.kdsvc"):
                data = payload["data"]
                form_id = data["FormId"]
                # 验证一次会话过期后自动重登
                if form_id == "STK_Inventory" and not expired_once["done"]:
                    expired_once["done"] = True
                    return HTTPResponse(
                        status=200,
                        headers={},
                        body=json.dumps({
                            "Result": {
                                "ResponseStatus": {
                                    "IsSuccess": False,
                                    "Errors": [{"Message": "会话已过期，请重新登录"}],
                                }
                            }
                        }).encode("utf-8"),
                    )
                if form_id == "STK_Inventory":
                    rows = [
                        ["MAT-1001", "工业伺服电机 400W", "成品总仓", 42, 36, 50],
                        ["MAT-1003", "高精度滚珠丝杠 1605", "五金配件仓", 125, 110, 60],
                    ]
                    return HTTPResponse(status=200, headers={}, body=json.dumps(rows).encode("utf-8"))
                if form_id == "SAL_SaleOrder":
                    rows = [
                        ["SO-001", "2026-11-01T00:00:00", "苏州智联", "C", 86000.0, "2026-11-10T00:00:00", "A"],
                        ["SO-002", "2026-11-10T00:00:00", "杭州恒达", "C", 96000.0, "2026-11-30T00:00:00", "A"],
                    ]
                    return HTTPResponse(status=200, headers={}, body=json.dumps(rows).encode("utf-8"))
                if form_id == "PUR_PurchaseOrder":
                    rows = [["PO-001", "2026-11-04T00:00:00", "汇川工业控制", "C", 51200.0]]
                    return HTTPResponse(status=200, headers={}, body=json.dumps(rows).encode("utf-8"))
                if form_id == "AR_receivable":
                    rows = [["AR-001", "苏州智联", "2026-11-01T00:00:00", 95000.0, 45000.0]]
                    return HTTPResponse(status=200, headers={}, body=json.dumps(rows).encode("utf-8"))
                if form_id == "AP_Payable":
                    rows = [["AP-001", "汇川工业控制", "2026-11-15T00:00:00", 76800.0, 26800.0]]
                    return HTTPResponse(status=200, headers={}, body=json.dumps(rows).encode("utf-8"))

            if url.endswith("Save.common.kdsvc"):
                return HTTPResponse(
                    status=200,
                    headers={},
                    body=json.dumps({
                        "Result": {
                            "Number": "CG-SQ-20261121-001",
                            "ResponseStatus": {"IsSuccess": True, "Errors": []},
                        }
                    }).encode("utf-8"),
                )

            raise AssertionError(f"unexpected URL: {url}")

        adapter = KingdeeAdapter(
            base_url="https://k3.example.test/k3cloud",
            acct_id="acct-demo",
            username="api_bot",
            app_id="app-123",
            app_secret="sec-xyz",
            lcid=2052,
            transport=fake_transport,
            today_fn=lambda: date(2026, 11, 21),
        )

        # 1. 库存查询（包含 session 过期重登）
        inv = adapter.query_inventory(keyword="MAT", low_stock_only=True)
        self.assertEqual(len(inv), 1)
        self.assertEqual(inv[0]["material_code"], "MAT-1001")
        self.assertTrue(inv[0]["low_stock"])
        self.assertEqual(session_counter["n"], 2)

        # 检查登录载荷与后续 Cookie
        login_call = calls[0]
        self.assertEqual(
            login_call["url"],
            "https://k3.example.test/k3cloud/Kingdee.BOS.WebApi.ServicesStub.AuthService.LoginByAppSecret.common.kdsvc",
        )
        self.assertEqual(
            login_call["payload"],
            {
                "acctID": "acct-demo",
                "username": "api_bot",
                "appId": "app-123",
                "appSecret": "sec-xyz",
                "lcid": 2052,
            },
        )
        # 重登后请求携带 sid-2 Cookie
        self.assertEqual(calls[3]["headers"]["Cookie"], "kdservice-sessionid=sid-2")
        self.assertEqual(calls[3]["payload"]["data"]["FormId"], "STK_Inventory")

        # 2. 销售/采购/AR-AP 解析
        sales = adapter.query_sales_orders(overdue_only=True)
        self.assertEqual(len(sales), 1)
        self.assertEqual(sales[0]["bill_no"], "SO-001")
        self.assertEqual(sales[0]["status"], "已审核")

        pos = adapter.query_purchase_orders()
        self.assertEqual(pos[0]["supplier_name"], "汇川工业控制")

        arap = adapter.query_ar_ap_summary(kind="all")
        self.assertEqual(arap["receivable"]["overdue_count"], 1)
        self.assertEqual(arap["receivable"]["items"][0]["overdue_days"], 20)
        self.assertEqual(arap["payable"]["items"][0]["overdue_days"], 6)

        # 3. 采购申请草稿：严格校验 IsAutoSubmitAndAudit == False
        draft = adapter.create_purchase_requisition_draft(
            material_code="MAT-1001",
            qty=40,
            need_date="2026-12-01",
            reason="补充安全库存",
            requester="李敏",
        )
        self.assertEqual(draft["bill_no"], "CG-SQ-20261121-001")
        self.assertEqual(draft["status"], "draft_saved_pending_erp_audit")
        self.assertFalse(draft["auto_audited"])

        save_call = calls[-1]
        self.assertTrue(save_call["url"].endswith("DynamicFormService.Save.common.kdsvc"))
        self.assertEqual(save_call["payload"]["formid"], "PUR_Requisition")
        self.assertIs(save_call["payload"]["data"]["IsAutoSubmitAndAudit"], False)


class TestYonyouAdapter(unittest.TestCase):
    def test_hmac_signature_token_caching_and_apis(self) -> None:
        now_box = {"t": 1700000000.0}
        token_calls: list[str] = []
        api_calls: list[tuple[str, dict[str, object]]] = []

        def fake_transport(method: str, url: str, headers: dict[str, str], body: bytes | None, timeout: float) -> HTTPResponse:
            if "/iuap-api-auth/open-auth/selfAppAuth/getAccessToken" in url:
                token_calls.append(url)
                idx = len(token_calls)
                return HTTPResponse(
                    status=200,
                    headers={},
                    body=json.dumps({
                        "code": "00000",
                        "data": {"access_token": f"yy-tok-{idx}", "expire": 7200},
                    }).encode("utf-8"),
                )

            payload = json.loads(body.decode("utf-8")) if body else {}
            api_calls.append((url, payload))
            if "/yonbip/scm/stock/currentstock/list" in url:
                return HTTPResponse(
                    status=200,
                    headers={},
                    body=json.dumps({
                        "code": "200",
                        "data": {
                            "recordList": [
                                {
                                    "productCode": "MAT-1002",
                                    "productName": "PLC 控制主板 V3",
                                    "warehouseName": "电子料仓",
                                    "currentqty": 18,
                                    "availableqty": 12,
                                    "safetyStockQty": 30,
                                }
                            ]
                        },
                    }).encode("utf-8"),
                )
            if "/yonbip/fi/arap/list" in url:
                return HTTPResponse(
                    status=200,
                    headers={},
                    body=json.dumps({
                        "code": "200",
                        "data": {
                            "recordList": [
                                {
                                    "code": "AR-YY-01",
                                    "kind": "AR",
                                    "counterpartyName": "宁波海通装备",
                                    "dueDate": "2026-11-01",
                                    "totalAmount": 64500.0,
                                    "unsettledAmount": 32250.0,
                                }
                            ]
                        },
                    }).encode("utf-8"),
                )
            if "/yonbip/cpu/pureq/save" in url:
                return HTTPResponse(
                    status=200,
                    headers={},
                    body=json.dumps({"code": "200", "data": {"code": "PUREQ-202611-09"}}).encode("utf-8"),
                )
            raise AssertionError(f"unexpected URL: {url}")

        adapter = YonyouAdapter(
            base_url="https://api.yonyou.test",
            app_key="yk-app-1",
            app_secret="yk-secret-99",
            data_center="dc-01",
            transport=fake_transport,
            clock=lambda: now_box["t"],
            today_fn=lambda: date(2026, 11, 21),
        )

        # 独立验证 HMAC-SHA256 + Base64 + URL 编码
        expected_ts = str(int(1700000000.0 * 1000))
        expected_msg = f"appKeyyk-app-1timestamp{expected_ts}".encode("utf-8")
        expected_b64 = base64.b64encode(
            hmac.new(b"yk-secret-99", expected_msg, hashlib.sha256).digest()
        ).decode("ascii")
        self.assertEqual(
            compute_self_app_signature("yk-app-1", "yk-secret-99", expected_ts),
            expected_b64,
        )

        inv = adapter.query_inventory(low_stock_only=True)
        self.assertEqual(len(inv), 1)
        self.assertEqual(inv[0]["material_code"], "MAT-1002")
        self.assertTrue(inv[0]["low_stock"])
        self.assertEqual(len(token_calls), 1)

        parsed_q = urllib.parse.parse_qs(urllib.parse.urlparse(token_calls[0]).query)
        self.assertEqual(parsed_q["appKey"], ["yk-app-1"])
        self.assertEqual(parsed_q["timestamp"], [expected_ts])
        self.assertEqual(parsed_q["signature"], [expected_b64])

        # 缓存生效：未过期前不再调用 getAccessToken
        now_box["t"] += 1000
        arap = adapter.query_ar_ap_summary(kind="ar")
        self.assertEqual(len(token_calls), 1)
        self.assertEqual(arap["receivable"]["overdue_count"], 1)
        self.assertEqual(arap["receivable"]["items"][0]["overdue_days"], 20)
        self.assertIn("access_token=yy-tok-1", api_calls[-1][0])

        # 超过缓存有效期后自动续期（7200 - 60 = 7140s）
        now_box["t"] += 7000
        draft = adapter.create_purchase_requisition_draft(
            material_code="MAT-1002",
            qty=25,
            need_date="2026-12-03",
            reason="主板安全库存不足",
        )
        self.assertEqual(len(token_calls), 2)
        self.assertIn("access_token=yy-tok-2", api_calls[-1][0])
        self.assertEqual(draft["bill_no"], "PUREQ-202611-09")
        self.assertEqual(draft["status"], "draft_saved_pending_erp_audit")
        self.assertFalse(draft["auto_audited"])
        self.assertIs(api_calls[-1][1]["data"]["isDraft"], True)
        self.assertIs(api_calls[-1][1]["data"]["autoSubmit"], False)


class TestMCPServerRegistrationAndAuth(unittest.TestCase):
    def test_six_tools_registered(self) -> None:
        async def _list() -> list[str]:
            tools = await erp_server.mcp.list_tools()
            return [t.name for t in tools]

        names = asyncio.run(_list())
        expected = {
            "erp_adapter_status",
            "erp_query_inventory",
            "erp_query_sales_orders",
            "erp_query_purchase_orders",
            "erp_query_ar_ap_summary",
            "erp_create_purchase_requisition",
        }
        self.assertEqual(set(names), expected)
        self.assertEqual(len(names), 6)

    def test_bearer_auth_middleware(self) -> None:
        seen_status: list[int] = []

        async def downstream(scope, receive, send):
            await send({"type": "http.response.start", "status": 200, "headers": []})
            await send({"type": "http.response.body", "body": b"ok"})

        mw = erp_server.MCPAuthMiddleware(downstream, "secret-token-123")

        async def _call(auth_header: bytes | None) -> int:
            seen_status.clear()
            headers = []
            if auth_header is not None:
                headers.append((b"authorization", auth_header))

            async def receive():
                return {"type": "http.request", "body": b""}

            async def send(msg):
                if msg["type"] == "http.response.start":
                    seen_status.append(msg["status"])

            await mw({"type": "http", "headers": headers}, receive, send)
            return seen_status[0]

        self.assertEqual(asyncio.run(_call(None)), 401)
        self.assertEqual(asyncio.run(_call(b"Bearer wrong")), 401)
        self.assertEqual(asyncio.run(_call(b"Bearer secret-token-123")), 200)

    def test_healthz_bypasses_auth_and_env_token_precedence(self) -> None:
        import os

        seen: list[tuple[int, bytes]] = []

        async def downstream(scope, receive, send):
            await send({"type": "http.response.start", "status": 500, "headers": []})
            await send({"type": "http.response.body", "body": b"should-not-reach"})

        mw = erp_server.MCPAuthMiddleware(downstream, "secret-token-123")

        async def _call_health(path: str) -> tuple[int, bytes]:
            seen.clear()
            status_code = 0
            body_bytes = b""

            async def receive():
                return {"type": "http.request", "body": b""}

            async def send(msg):
                nonlocal status_code, body_bytes
                if msg["type"] == "http.response.start":
                    status_code = msg["status"]
                elif msg["type"] == "http.response.body":
                    body_bytes += msg.get("body", b"")

            await mw({"type": "http", "path": path, "headers": []}, receive, send)
            return status_code, body_bytes

        code, body = asyncio.run(_call_health("/healthz"))
        self.assertEqual(code, 200)
        self.assertEqual(json.loads(body.decode("utf-8")), {"status": "ok"})

        old_erp = os.environ.get("ERP_MCP_API_KEY")
        old_mcp = os.environ.get("MCP_SERVER_AUTH_TOKEN")
        try:
            os.environ["ERP_MCP_API_KEY"] = "erp-key-priority"
            os.environ["MCP_SERVER_AUTH_TOKEN"] = "fallback-token"
            self.assertEqual(erp_server.network_transport_auth_token(), "erp-key-priority")
            os.environ.pop("ERP_MCP_API_KEY", None)
            self.assertEqual(erp_server.network_transport_auth_token(), "fallback-token")
        finally:
            if old_erp is None:
                os.environ.pop("ERP_MCP_API_KEY", None)
            else:
                os.environ["ERP_MCP_API_KEY"] = old_erp
            if old_mcp is None:
                os.environ.pop("MCP_SERVER_AUTH_TOKEN", None)
            else:
                os.environ["MCP_SERVER_AUTH_TOKEN"] = old_mcp

    def test_env_port_and_transport_passthrough_and_dockerfiles(self) -> None:
        env_keys = ("PORT", "MCP_SERVER_PORT", "MCP_PORT", "MCP_TRANSPORT", "MCP_HOST")
        backup = {k: os.environ.get(k) for k in env_keys}
        try:
            for k in env_keys:
                os.environ.pop(k, None)
            with mock.patch.object(sys, "argv", ["server.py"]):
                args = erp_server.parse_args()
                self.assertEqual(args.port, 8021)
                self.assertEqual(args.transport, "http")

                os.environ["MCP_PORT"] = "9120"
                self.assertEqual(erp_server.parse_args().port, 9120)

                os.environ["MCP_SERVER_PORT"] = "9221"
                self.assertEqual(erp_server.parse_args().port, 9221)

                os.environ["PORT"] = "9333"
                os.environ["MCP_TRANSPORT"] = "sse"
                os.environ["MCP_HOST"] = "0.0.0.0"
                overridden = erp_server.parse_args()
                self.assertEqual(overridden.port, 9333)
                self.assertEqual(overridden.transport, "sse")
                self.assertEqual(overridden.host, "0.0.0.0")
        finally:
            for k, val in backup.items():
                if val is None:
                    os.environ.pop(k, None)
                else:
                    os.environ[k] = val

        for rel_path, default_port in (
            ("Dockerfile", "8021"),
            ("../mcp-oa-server/Dockerfile", "8020"),
        ):
            content = (SERVER_DIR / rel_path).read_text(encoding="utf-8")
            self.assertNotIn(f'"--port", "{default_port}"', content)
            self.assertIn("${PORT:-", content)
            self.assertIn("${MCP_TRANSPORT:-http}", content)


if __name__ == "__main__":
    unittest.main(verbosity=2)
