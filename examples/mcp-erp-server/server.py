#!/usr/bin/env python3
"""
WeKnora 标准 ERP MCP Server（双适配器：金蝶云星空 K3Cloud / 用友 YonBIP & U8+ / Mock）

通过 `ERP_ADAPTER` 环境变量切换真实厂商适配器或本地开箱即用演练数据：
  - mock（默认）：读取 erp_data.json，开箱即跑
  - kingdee：直连金蝶云星空 K3Cloud WebAPI（LoginByAppSecret / ExecuteBillQuery / Save）
  - yonyou：直连用友 YonBIP / U8+ OpenAPI（selfAppAuth HMAC-SHA256 + REST）

默认以 Streamable HTTP 监听 http://127.0.0.1:8021/mcp
"""

from __future__ import annotations

import argparse
import asyncio
import logging
import os
import secrets
import sys
from typing import Any

from mcp.server import MCPServer

from adapters import ERPAdapter, KingdeeAdapter, MockERPAdapter, YonyouAdapter

logging.basicConfig(level=logging.INFO, format="%(levelname)s %(message)s")
logger = logging.getLogger("mcp-erp-server")

mcp = MCPServer("weknora-erp-server", version="0.1.0")

_ADAPTER_SINGLETON: ERPAdapter | None = None


def build_adapter(adapter_name: str | None = None) -> ERPAdapter:
    """按 ERP_ADAPTER 构建对应的 ERP 适配器实例（mock | kingdee | yonyou）。"""
    selected = (
        adapter_name if adapter_name is not None else os.getenv("ERP_ADAPTER", "mock")
    ).strip().lower()
    if selected == "mock":
        return MockERPAdapter()
    if selected == "kingdee":
        return KingdeeAdapter()
    if selected == "yonyou":
        return YonyouAdapter()
    raise ValueError(f"Unsupported ERP_ADAPTER={selected!r}; expected mock, kingdee, or yonyou")


def get_adapter() -> ERPAdapter:
    """获取进程级适配器单例，复用登录态（Session Cookie / Access Token）与草稿状态。"""
    global _ADAPTER_SINGLETON
    if _ADAPTER_SINGLETON is None:
        _ADAPTER_SINGLETON = build_adapter()
    return _ADAPTER_SINGLETON


def set_adapter(adapter: ERPAdapter | None) -> None:
    """允许测试或调用方显式注入适配器实例。"""
    global _ADAPTER_SINGLETON
    _ADAPTER_SINGLETON = adapter


def network_transport_auth_token() -> str:
    return (
        os.getenv("ERP_MCP_API_KEY", "").strip()
        or os.getenv("MCP_SERVER_AUTH_TOKEN", "").strip()
    )


def require_network_transport_auth(transport: str) -> str:
    token = network_transport_auth_token()
    if transport in ("sse", "http") and not token:
        logger.error(
            "ERP_MCP_API_KEY or MCP_SERVER_AUTH_TOKEN is required for %s transport. "
            "Set it in the environment before starting the server.",
            transport,
        )
        sys.exit(1)
    return token


class MCPAuthMiddleware:
    """SSE / HTTP 传输的 Bearer 鉴权中间件（提供只读 /healthz 供容器探活）。"""

    def __init__(self, app: Any, token: str) -> None:
        self.app = app
        self.token = token

    async def __call__(self, scope: dict[str, Any], receive: Any, send: Any) -> None:
        if scope.get("type") != "http":
            await self.app(scope, receive, send)
            return

        if scope.get("path") in ("/healthz", "/health"):
            await send(
                {
                    "type": "http.response.start",
                    "status": 200,
                    "headers": [[b"content-type", b"application/json"]],
                }
            )
            await send({"type": "http.response.body", "body": b'{"status":"ok"}'})
            return

        headers = {
            k.decode("latin-1").lower(): v.decode("latin-1")
            for k, v in scope.get("headers", [])
        }
        provided = ""
        auth = headers.get("authorization", "")
        if auth.lower().startswith("bearer "):
            provided = auth[7:].strip()
        elif "x-mcp-auth-token" in headers:
            provided = headers["x-mcp-auth-token"]

        if not provided or not secrets.compare_digest(provided, self.token):
            body = b'{"error":"unauthorized"}'
            await send(
                {
                    "type": "http.response.start",
                    "status": 401,
                    "headers": [[b"content-type", b"application/json"]],
                }
            )
            await send({"type": "http.response.body", "body": body})
            return

        await self.app(scope, receive, send)


@mcp.tool()
def erp_adapter_status() -> dict[str, Any]:
    """Check current ERP MCP adapter mode (mock / kingdee / yonyou) and connectivity status.
    检查当前 ERP MCP 适配器模式、对接厂商及连通性自检状态。
    """
    return get_adapter().adapter_status()


@mcp.tool()
def erp_query_inventory(
    keyword: str = "",
    warehouse: str = "",
    low_stock_only: bool = False,
) -> dict[str, Any]:
    """Query real-time ERP material inventory, available quantity, and safety-stock alerts.
    查询 ERP 物料即时库存、可用库存与安全水位预警。
    Args:
      keyword: 物料编码/名称/分类关键字（如 MAT-1001 或 伺服电机），留空查全部
      warehouse: 仓库名称关键字（如 电子料仓、成品总仓）
      low_stock_only: 设为 True 时仅返回低于安全库存水位的缺货预警物料
    """
    adapter = get_adapter()
    rows = adapter.query_inventory(
        keyword=keyword,
        warehouse=warehouse,
        low_stock_only=low_stock_only,
    )
    low_count = sum(1 for r in rows if r.get("low_stock"))
    return {
        "adapter": adapter.adapter_status().get("adapter", ""),
        "count": len(rows),
        "low_stock_count": low_count,
        "items": rows,
    }


@mcp.tool()
def erp_query_sales_orders(
    status: str = "",
    customer: str = "",
    overdue_only: bool = False,
) -> dict[str, Any]:
    """Query ERP sales orders, delivery deadlines, and overdue order risks.
    查询 ERP 销售订单、交期及逾期交付风险。
    Args:
      status: 单据状态过滤（如 已审核、部分发货、待审核、已关闭）
      customer: 客户名称关键字
      overdue_only: 设为 True 时仅返回已超交期且未关闭的逾期订单
    """
    adapter = get_adapter()
    rows = adapter.query_sales_orders(
        status=status,
        customer=customer,
        overdue_only=overdue_only,
    )
    overdue_count = sum(1 for r in rows if r.get("overdue"))
    total_amount = round(sum(float(r.get("amount", 0) or 0) for r in rows), 2)
    return {
        "adapter": adapter.adapter_status().get("adapter", ""),
        "count": len(rows),
        "overdue_count": overdue_count,
        "total_amount": total_amount,
        "currency": "CNY",
        "orders": rows,
    }


@mcp.tool()
def erp_query_purchase_orders(
    status: str = "",
    supplier: str = "",
) -> dict[str, Any]:
    """Query ERP purchase orders and supplier fulfillment progress.
    查询 ERP 采购订单与供应商到货履约进度。
    Args:
      status: 采购单状态过滤（如 已审核、在途、部分收货、已入库）
      supplier: 供应商名称关键字
    """
    adapter = get_adapter()
    rows = adapter.query_purchase_orders(status=status, supplier=supplier)
    total_amount = round(sum(float(r.get("amount", 0) or 0) for r in rows), 2)
    return {
        "adapter": adapter.adapter_status().get("adapter", ""),
        "count": len(rows),
        "total_amount": total_amount,
        "currency": "CNY",
        "orders": rows,
    }


@mcp.tool()
def erp_query_ar_ap_summary(
    kind: str = "all",
    counterparty: str = "",
) -> dict[str, Any]:
    """Query ERP accounts receivable (AR) and accounts payable (AP) balances and overdue aging.
    查询 ERP 应收应付账款汇总、未核销余额及逾期账龄明细。
    Args:
      kind: 往来类型，支持 all（全部）/ ar（应收）/ ap（应付）
      counterparty: 客户或供应商名称关键字
    """
    adapter = get_adapter()
    result = adapter.query_ar_ap_summary(kind=kind, counterparty=counterparty)
    result["adapter"] = adapter.adapter_status().get("adapter", "")
    return result


@mcp.tool()
def erp_create_purchase_requisition(
    material_code: str,
    qty: float,
    need_date: str,
    reason: str,
    requester: str = "",
) -> dict[str, Any]:
    """Create a DRAFT purchase requisition in ERP (never auto-audits; requires manual ERP approval).
    在 ERP 中创建采购申请草稿（仅保存草稿，绝不自动审核，需人工在 ERP 内核准）。
    Args:
      material_code: 物料编码（如 MAT-1001）
      qty: 申请采购数量（必须大于 0）
      need_date: 需求到货日期（YYYY-MM-DD）
      reason: 请购原因/用途说明
      requester: 申请人姓名（可选）
    """
    return get_adapter().create_purchase_requisition_draft(
        material_code=material_code,
        qty=qty,
        need_date=need_date,
        reason=reason,
        requester=requester,
    )


async def run_http(host: str, port: int) -> None:
    auth_token = require_network_transport_auth("http")
    try:
        import uvicorn
    except ImportError as exc:
        raise ImportError("HTTP transport requires: pip install starlette uvicorn") from exc

    starlette_app = MCPAuthMiddleware(
        mcp.streamable_http_app(host=host, stateless_http=True),
        auth_token,
    )
    logger.info(
        "ERP MCP server (adapter=%s) listening on http://%s:%d/mcp (Streamable HTTP)",
        get_adapter().adapter_status().get("adapter"),
        host,
        port,
    )
    config = uvicorn.Config(starlette_app, host=host, port=port, log_level="warning")
    server = uvicorn.Server(config)
    await server.serve()


async def run_sse(host: str, port: int) -> None:
    auth_token = require_network_transport_auth("sse")
    try:
        import uvicorn
    except ImportError as exc:
        raise ImportError("SSE transport requires: pip install starlette uvicorn") from exc

    starlette_app = MCPAuthMiddleware(
        mcp.sse_app(host=host, message_path="/sse/messages/"),
        auth_token,
    )
    logger.info(
        "ERP MCP server (adapter=%s) listening on http://%s:%d/sse (SSE)",
        get_adapter().adapter_status().get("adapter"),
        host,
        port,
    )
    config = uvicorn.Config(starlette_app, host=host, port=port, log_level="warning")
    server = uvicorn.Server(config)
    await server.serve()


def parse_args() -> argparse.Namespace:
    default_port = os.getenv("PORT") or os.getenv("MCP_SERVER_PORT") or os.getenv("MCP_PORT") or "8021"
    parser = argparse.ArgumentParser(description="WeKnora 标准 ERP MCP Server（金蝶/用友/Mock）")
    parser.add_argument(
        "--transport",
        choices=["http", "sse"],
        default=os.getenv("MCP_TRANSPORT") or "http",
        help="Network transport (default: http / Streamable HTTP)",
    )
    parser.add_argument("--host", default=os.getenv("MCP_HOST") or "127.0.0.1")
    parser.add_argument("--port", type=int, default=int(default_port))
    return parser.parse_args()


async def main() -> None:
    args = parse_args()
    # 启动前即校验 ERP_ADAPTER 配置合法性
    get_adapter()
    if args.transport == "http":
        await run_http(args.host, args.port)
    else:
        await run_sse(args.host, args.port)


if __name__ == "__main__":
    try:
        asyncio.run(main())
    except KeyboardInterrupt:
        logger.info("stopped")
