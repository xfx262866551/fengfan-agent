#!/usr/bin/env python3
"""自检 WeKnora OA MCP Server（需先启动 server.py）。

列出工具并实际调用一次 server_time / query_leave_balance，确认发现与调用都通。
"""

from __future__ import annotations

import asyncio
import os
import sys

import httpx2 as httpx  # mcp 2.x 的 HTTP 客户端基于 httpx2
from mcp import ClientSession
from mcp.client.streamable_http import streamable_http_client


async def main() -> int:
    base = os.getenv("MCP_OA_URL", "http://127.0.0.1:8020/mcp")
    token = os.getenv("MCP_SERVER_AUTH_TOKEN", "oa-demo-token")

    async with httpx.AsyncClient(
        headers={"Authorization": f"Bearer {token}"},
        timeout=30.0,
    ) as http_client:
        async with streamable_http_client(base, http_client=http_client) as (read, write):
            async with ClientSession(read, write) as session:
                await session.initialize()
                tools = await session.list_tools()
                print(f"connected: {base}")
                print(f"tools ({len(tools.tools)}):")
                for tool in tools.tools:
                    print(f"  - {tool.name}: {tool.description}")

                result = await session.call_tool("server_time", {})
                print(f"call server_time -> {result.content}")

                result = await session.call_tool(
                    "query_leave_balance", {"employee": "李四", "leave_type": "annual"}
                )
                print(f"call query_leave_balance(李四, annual) -> {result.content}")
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(asyncio.run(main()))
    except Exception as exc:  # noqa: BLE001
        print(f"failed: {exc}", file=sys.stderr)
        print("start the server first: ./start.sh", file=sys.stderr)
        raise SystemExit(1) from exc
