# WeKnora OA MCP Server 示例

面向 **PRD 7.2-53 / 任务 82（A67③）** 的可运行示例：企业把自己的 OA/ERP 包装成
MCP server，WeKnora **不改代码**即可接入。OA 厂商多、字段各异、变化快，这类
「外部系统」走 MCP，而不是塞进 WeKnora 的内置 tool。

内置 mock 数据，开箱即跑；接真实系统时替换 `oa_data.json` 的查询逻辑即可。

## 与内置 `query_external_db` 的关系（双轨，不是替换）

| 轨道 | 谁来做 | 适用 |
| --- | --- | --- |
| 内置 tool `query_external_db` | WeKnora 提供，NL2SQL 直连数据库 | 只读查询、企业愿意暴露只读库账号 |
| 本 MCP server | **企业自己写**，鉴权/字段映射/业务规则都在企业侧 | 有审批流、权限分级、写操作或不想暴露库 |

两条轨道**同时可用**：内置 tool 保持原样（任务 82 的负对照，不允许被改坏），
agent 按「工具绑定 + MCP 服务关联」自行选用。本示例不修改 WeKnora 的任何内置工具。

## 提供的工具

| 工具 | 作用 |
| --- | --- |
| `list_pending_approvals(employee)` | 查某员工名下的待审批单（审批流） |
| `query_expense_reports(employee, status)` | 查差旅报销单及合计金额 |
| `query_leave_balance(employee, leave_type)` | 查年假/病假/事假余额 |
| `get_approval_detail(approval_no)` | 按单号查审批详情与完整轨迹 |
| `server_time()` | 连通性自检 |

Mock 数据覆盖：李四的年假申请（待王经理审批）、赵六的差旅报销（待审批）、
李四的历史报销与假期余额。

## 1. 启动

### 1.1 Docker Compose 容器化一键启动（推荐）

`mcp-oa-server` 已纳入项目根目录 `docker-compose.yml` 的 `erp` / `oa` profile（非 root 运行 + `/healthz` 探活）：

```bash
# 同时启动 ERP + OA MCP Server
docker compose --profile erp up -d --build

# 或仅启动 OA MCP Server
docker compose --profile oa up -d --build
```

容器网络内 WeKnora 接入地址：`http://mcp-oa-server:8020/mcp`（宿主机映射 `http://127.0.0.1:8020/mcp`），鉴权令牌由 `OA_MCP_API_KEY`（或 `MCP_SERVER_AUTH_TOKEN`）指定。

### 1.2 本地虚拟环境启动

```bash
cd examples/mcp-oa-server
chmod +x start.sh
./start.sh
```

`start.sh` 自动创建 `.venv` 并安装依赖。默认监听 `http://127.0.0.1:8020/mcp`，
鉴权令牌 `oa-demo-token`。

自定义：

```bash
export MCP_SERVER_AUTH_TOKEN=my-secret
export MCP_PORT=9000
./start.sh
```

也可直接运行：

```bash
export MCP_SERVER_AUTH_TOKEN=oa-demo-token
python server.py --transport http --host 127.0.0.1 --port 8020
```

> 网络传输（http/sse）**强制要求** `MCP_SERVER_AUTH_TOKEN`，未设置会直接退出。

## 2. 自检

另开终端：

```bash
cd examples/mcp-oa-server
source .venv/bin/activate
python test_tools.py
```

应发现 5 个工具，并成功调用 `server_time` 与 `query_leave_balance(李四, annual)`
（返回年假 15 天、已用 5 天、剩余 10 天）。

## 3. 接入 WeKnora

### 3.1 界面方式

1. 打开 **设置 → MCP 服务 → 新建**
2. 填写：

| 字段 | 值 |
| --- | --- |
| 名称 | `OA MCP Server` |
| 传输 | **HTTP Streamable** |
| URL | `http://127.0.0.1:8020/mcp` |
| 认证 | **Bearer** |
| 令牌 | `oa-demo-token`（与 `MCP_SERVER_AUTH_TOKEN` 一致） |

3. 保存后点 **测试连接**，应发现 5 个工具。
4. 在 **智能体** 配置里勾选该 MCP 服务。
5. 对审批类写操作建议开启**人工审批**。

### 3.2 API 方式（管理员令牌）

```bash
curl -X POST http://127.0.0.1:8080/api/v1/mcp-services \
  -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{
    "name": "OA MCP Server",
    "transport_type": "http-streamable",
    "url": "http://127.0.0.1:8020/mcp",
    "auth_type": "bearer",
    "auth_token": "oa-demo-token"
  }'

# 测试连通性并发现工具
curl -X POST http://127.0.0.1:8080/api/v1/mcp-services/$SERVICE_ID/test \
  -H "Authorization: Bearer $TOKEN"
```

> 实际字段名以 `internal/mcp/` 的请求结构为准；界面创建会自动生成正确负载。

## 4. 验证 agent 能调用（验收②③）

1. 确认示例 server 已启动、WeKnora「测试连接」能发现 5 个工具。
2. 把 MCP 服务绑定到一个智能体。
3. 在对话里问：
   - 「查一下李四还剩几天年假」→ `query_leave_balance`
   - 「王经理名下还有哪些待审批」→ `list_pending_approvals`
   - 「OA-2026-0312 审批到哪一步了」→ `get_approval_detail`
4. 回复中应出现工具调用记录，参数与 mock 数据对得上。

## 5. 负对照：内置 tool 未被破坏（验收①）

任务要求「加 MCP 不能把 `query_external_db` 弄坏」。本示例**零改动** WeKnora
后端；验证方式：

1. `git log --oneline -- internal/agent/tools/external_db.go` 应看不到本批提交；
2. 在已配置外部数据库的智能体里提问，`query_external_db` 仍能返回结果；
3. 同一智能体可同时绑定内置 tool 与本 MCP 服务，两者互不影响。

## 6. 接真实 OA

`server.py` 中每个工具都是「读 mock JSON → 过滤 → 返回」。替换为真实系统时：

1. 把 `load_data()` 换成对 OA 库/HTTP API 的查询（建议只读账号）；
2. 保持工具名与参数不变，避免已配置的 agent 失效；
3. 鉴权令牌从环境变量注入，不要写进代码；
4. 生产环境加 TLS，并只监听内网地址。

## 7. 注意事项

- WeKnora UI **不支持 stdio** 传输；必须用 **HTTP Streamable** 或 **SSE**。
- 示例只绑定 `127.0.0.1`，不要直接暴露公网。
- mock 数据仅为演示，不含任何真实员工信息。

## 8. SSE 模式（可选）

```bash
MCP_TRANSPORT=sse MCP_PORT=8021 ./start.sh
```

WeKnora 里传输选 **SSE**，URL 填 `http://127.0.0.1:8021/sse`。
