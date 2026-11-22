#!/usr/bin/env python3
"""
WeKnora OA MCP Server 示例（任务82/A67③）

面向 PRD 7.2-53 的「外部系统 → MCP」通道：企业把自家的 OA/ERP 包装成
MCP server，WeKnora 不改代码即可接入。本示例内置 mock 数据，开箱即跑；
接真实系统时把 oa_data.json 的查询逻辑替换为对真实 OA 库/接口的调用。

默认以 Streamable HTTP 监听 http://127.0.0.1:8020/mcp

启动：
  export MCP_SERVER_AUTH_TOKEN=oa-demo-token
  python server.py

WeKnora 配置：
  传输：HTTP Streamable
  URL：http://127.0.0.1:8020/mcp
  认证：Bearer，令牌与 MCP_SERVER_AUTH_TOKEN 一致

与内置 tool 的关系（双轨）：
  WeKnora 内置的 query_external_db tool 走 NL2SQL 直连数据库；
  本 server 是另一条轨——字段映射、鉴权与业务规则都在企业侧。
  两者可同时启用，agent 按工具绑定与 MCP 服务关系选用。
"""

from __future__ import annotations

import argparse
import asyncio
import json
import logging
import os
import secrets
import sys
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

from mcp.server import MCPServer

logging.basicConfig(level=logging.INFO, format="%(levelname)s %(message)s")
logger = logging.getLogger("mcp-oa-server")

mcp = MCPServer("weknora-oa-server", version="0.1.0")

DATA_PATH = Path(__file__).with_name("oa_data.json")


def load_data() -> dict[str, Any]:
    """加载 mock OA 数据；接真实系统时替换为对 OA 库/接口的查询。"""
    with DATA_PATH.open(encoding="utf-8") as fh:
        return json.load(fh)


def network_transport_auth_token() -> str:
    return (
        os.getenv("OA_MCP_API_KEY", "").strip()
        or os.getenv("MCP_SERVER_AUTH_TOKEN", "").strip()
    )


def require_network_transport_auth(transport: str) -> str:
    token = network_transport_auth_token()
    if transport in ("sse", "http") and not token:
        logger.error(
            "OA_MCP_API_KEY or MCP_SERVER_AUTH_TOKEN is required for %s transport. "
            "Example: export MCP_SERVER_AUTH_TOKEN=oa-demo-token",
            transport,
        )
        sys.exit(1)
    return token


class MCPAuthMiddleware:
    """SSE / HTTP 传输的 Bearer 鉴权中间件（提供只读 /healthz 供容器探活）。"""

    def __init__(self, app, token: str):
        self.app = app
        self.token = token

    async def __call__(self, scope, receive, send):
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
def list_pending_approvals(employee: str) -> dict[str, Any]:
    """查询某员工名下的待审批单（OA 审批流）。employee 传员工姓名，如「李四」。

    返回审批单列表：单号、类型、标题、发起人、当前节点、发起时间。
    """
    data = load_data()
    keyword = employee.strip()
    rows = [
        row for row in data["approvals"]
        if row["current_owner"] == keyword and row["status"] == "pending"
    ]
    return {
        "employee": keyword,
        "count": len(rows),
        "approvals": rows,
        "source": "oa-mcp-server/mock",
    }


@mcp.tool()
def query_expense_reports(employee: str, status: str = "all") -> dict[str, Any]:
    """查询某员工的差旅报销单。status 可选 all/pending/approved/rejected。

    返回报销单列表：单号、金额、币种、行程、状态、提交时间，以及合计金额。
    """
    data = load_data()
    keyword = employee.strip()
    wanted = status.strip().lower()
    rows = [row for row in data["expense_reports"] if row["employee"] == keyword]
    if wanted != "all":
        rows = [row for row in rows if row["status"] == wanted]
    total = sum(row["amount"] for row in rows)
    return {
        "employee": keyword,
        "status_filter": wanted,
        "count": len(rows),
        "total_amount": total,
        "currency": "CNY",
        "reports": rows,
        "source": "oa-mcp-server/mock",
    }


@mcp.tool()
def query_leave_balance(employee: str, leave_type: str = "annual") -> dict[str, Any]:
    """查询某员工的假期余额。leave_type 可选 annual（年假）/sick（病假）/personal（事假）。

    返回该假期的总额度、已用、剩余（单位：天）。
    """
    data = load_data()
    keyword = employee.strip()
    wanted = leave_type.strip().lower()
    balances = [row for row in data["leave_balances"] if row["employee"] == keyword]
    if not balances:
        return {"employee": keyword, "found": False, "source": "oa-mcp-server/mock"}
    by_type = {row["leave_type"]: row for row in balances}
    row = by_type.get(wanted)
    if row is None:
        return {
            "employee": keyword,
            "found": False,
            "available_types": sorted(by_type),
            "source": "oa-mcp-server/mock",
        }
    return {
        "employee": keyword,
        "leave_type": wanted,
        "quota_days": row["quota_days"],
        "used_days": row["used_days"],
        "remaining_days": row["quota_days"] - row["used_days"],
        "source": "oa-mcp-server/mock",
    }


@mcp.tool()
def get_approval_detail(approval_no: str) -> dict[str, Any]:
    """按单号查询审批单详情（含审批轨迹）。approval_no 传单号，如 OA-2026-0312。

    返回单号、类型、标题、发起人、金额（如有）、状态、完整审批轨迹。
    """
    data = load_data()
    wanted = approval_no.strip()
    row = next((x for x in data["approvals"] if x["approval_no"] == wanted), None)
    if row is None:
        return {"approval_no": wanted, "found": False, "source": "oa-mcp-server/mock"}
    return {"found": True, "approval": row, "source": "oa-mcp-server/mock"}


@mcp.tool()
def server_time() -> dict[str, str]:
    """返回 OA MCP 服务器当前 UTC 时间（连通性自检）。"""
    now = datetime.now(timezone.utc)
    return {"iso": now.isoformat(), "unix": str(int(now.timestamp()))}


async def run_http(host: str, port: int) -> None:
    auth_token = require_network_transport_auth("http")
    try:
        import uvicorn
    except ImportError as e:
        raise ImportError("HTTP transport requires: pip install starlette uvicorn") from e

    starlette_app = MCPAuthMiddleware(
        mcp.streamable_http_app(host=host, stateless_http=True),
        auth_token,
    )
    logger.info("OA MCP server listening on http://%s:%d/mcp (Streamable HTTP)", host, port)
    config = uvicorn.Config(starlette_app, host=host, port=port, log_level="warning")
    server = uvicorn.Server(config)
    await server.serve()


async def run_sse(host: str, port: int) -> None:
    auth_token = require_network_transport_auth("sse")
    try:
        import uvicorn
    except ImportError as e:
        raise ImportError("SSE transport requires: pip install starlette uvicorn") from e

    starlette_app = MCPAuthMiddleware(
        mcp.sse_app(host=host, message_path="/sse/messages/"),
        auth_token,
    )
    logger.info("OA MCP server listening on http://%s:%d/sse (SSE)", host, port)
    config = uvicorn.Config(starlette_app, host=host, port=port, log_level="warning")
    server = uvicorn.Server(config)
    await server.serve()


def parse_args() -> argparse.Namespace:
    default_port = os.getenv("PORT") or os.getenv("MCP_PORT") or os.getenv("MCP_SERVER_PORT") or "8020"
    parser = argparse.ArgumentParser(description="WeKnora OA MCP server 示例")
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
    if args.transport == "http":
        await run_http(args.host, args.port)
    else:
        await run_sse(args.host, args.port)


if __name__ == "__main__":
    try:
        asyncio.run(main())
    except KeyboardInterrupt:
        logger.info("stopped")
