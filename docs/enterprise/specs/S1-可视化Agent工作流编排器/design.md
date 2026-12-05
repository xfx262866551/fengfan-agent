# S1 — 可视化 Agent 工作流编排器：架构与设计决策（design.md）

> 对应需求：[requirements.md](requirements.md)（S1-A1 ～ S1-A18）

---

## 1. 总体架构

```
┌─────────────────────────────────────────────────────────────────────────┐
│ Frontend (Lazy Chunk: /platform/workflows)                              │
│  WorkflowOrchestratorView.vue                                           │
│   ├─ WorkflowPalette (12 类节点拖拽/点选 + 3 套企业模板)                 │
│   ├─ Vue Flow Canvas (WorkflowNodeCard + MiniMap + Controls + 防环)     │
│   ├─ WorkflowNodeInspector (12 类节点专属表单 + 变量插值提示)            │
│   └─ WorkflowRunDrawer (试运行 + SSE 实时节点高亮 + 人工审批 + 历史日志) │
└───────────────────────────────┬─────────────────────────────────────────┘
                                │ REST JSON + SSE (/api/v1/workflows*)
                                ▼
┌─────────────────────────────────────────────────────────────────────────┐
│ Go API & Agent Tool Layer                                               │
│  AgentWorkflowHandler (RBAC + @x-agent)  │  Tool: run_agent_workflow    │
│  Webhook Endpoint (X-Workflow-Secret)    │  AgentWorkflowScheduler      │
└───────────────────────────────┬─────────────────────────────────────────┘
                                ▼
┌─────────────────────────────────────────────────────────────────────────┐
│ AgentWorkflowService (DAG Coordinator)                                  │
│  1. ValidateWorkflowGraph (Kahn 拓扑排序 + 环路检测 + 节点配置静态检查)   │
│  2. Asynq Task (TypeAgentWorkflowRun) / SyncExecutor 双模异步调度        │
│  3. Wave Parallelism + Condition Branch Skip + Loop Cap (≤50)           │
│  4. Human Approval Checkpoint (DB variables_json 持久化 + Resume)       │
│  5. In-Process Run Event Hub (SSE 广播节点实时状态)                      │
└───────┬───────────────┬────────────────┬──────────────┬─────────────────┘
        ▼               ▼                ▼              ▼
  ModelService   KB HybridSearch   ExternalDBQuery   SSRFSafeHTTPClient
  CustomAgent    Sandbox Executor  AuditLogService   PostgreSQL / SQLite
```

---

## 2. 核心设计决策

### D1：JSON DAG 图契约（Vue Flow 原生 + Temporal 预留兼容）
`workflow_definitions.graph_json` 统一采用以下 JSON 结构：
```json
{
  "nodes": [
    {
      "id": "node_trigger_1",
      "type": "trigger",
      "label": "开始触发",
      "position": { "x": 80, "y": 180 },
      "config": { "trigger_type": "manual", "input_schema": [] }
    }
  ],
  "edges": [
    {
      "id": "edge_1",
      "source": "node_trigger_1",
      "target": "node_llm_1",
      "sourceHandle": "default",
      "targetHandle": "default",
      "label": ""
    }
  ],
  "viewport": { "x": 0, "y": 0, "zoom": 1 }
}
```
- 每个节点仅关心 `id`、`type`、`label`、`position`、`config`，与前端 Vue Flow 节点一一映射，后端无需做二次图结构转换。
- 状态与断点持久化在关系表中，未来接入 Temporal 时只需替换调度协调层，无需迁移任何已有工作流定义。

### D2：Kahn 拓扑协调 + 波次并发 + 分支跳过传播
- **静态校验**：`ValidateWorkflowGraph` 检查节点数（`1..100`）、边数（`<=300`）、节点 ID 唯一、类型在 12 种白名单内、有且仅有 1 个 `trigger` 节点、边端点均存在、且 Kahn 拓扑排序访问数等于总节点数（严格无环）。
- **动态路由与跳过传播**：
  - 维护每个节点的入边激活态：普通节点执行完毕后，将其所有出边标记为 `active`；`condition` 节点执行完毕后，仅将 `sourceHandle == matchedHandle` 的出边标记为 `active`，其余出边标记为 `skipped`。
  - 当某节点的全部入边都已有结论（`active` 或 `skipped`）：若至少有一条入边为 `active`，该节点就绪并进入本轮并发波次（默认波次并发度上限 4）；若全部入边均为 `skipped`，该节点自动标为 `skipped` 并将出边继续传播为 `skipped`。
- **模板变量解析**：支持 `{{input.key}}`、`{{vars.key}}`、`{{node_id.field}}`、`{{node_id}}` 嵌套点路径插值，同时保留单值表达式的原始类型（便于 `loop` 的 `for_each` 直接取数组、`condition` 做数值比较）。

### D3：人工审批断点（`human_approval`）持久化与恢复
- 节点执行到 `human_approval` 时：
  1. 在 `workflow_node_executions` 写入 `status = 'waiting_approval'`、`approval_status = 'pending'` 及提示说明与待审摘要；
  2. 将当前共享变量快照序列化回写 `workflow_runs.variables_json`，并将 `workflow_runs.status` 置为 `waiting_approval`；
  3. 协调器干净退出当前执行协程，不占 goroutine 或锁资源。
- 当审批人调用 `POST /api/v1/workflow-runs/:id/nodes/:node_id/approve`：
  1. 在事务/乐观更新内校验租户归属与 `status == 'waiting_approval'`，防止重复审批并发竞态；
  2. 将该节点更新为 `completed`（`approval_status = 'approved'`，写入 `approved_by`、`approval_comment`、`output_json`），并重新触发协调器加载已完成节点集合与 `variables_json` 继续执行下游波次。
- 调用 `reject` 时：若该节点存在 `sourceHandle == "rejected"` 的出边则沿驳回分支继续；否则将运行置为 `failed`（附驳回理由）并记录审计。

### D4：双模异步执行（Asynq + SyncExecutor / Goroutine Fallback）
- 在 `internal/types/task.go` 新增 `TypeAgentWorkflowRun = "agent_workflow:run"`。
- `StartRun` 创建 `workflow_runs` 记录后：
  - 若 `sync=true`（例如内置 Agent Tool 同步等待结果或单测）：在当前请求上下文（受超时保护）直接执行 DAG 协调器并返回结果；
  - 若 `sync=false`（默认异步）：优先入队 `Asynq` 任务（由 `task.go` / `sync_task.go` 消费）；若队列未配置则回落为带超时上下文的后台受控协程，确保 Lite/SQLite 与 Docker/Redis 环境 100% 一致可用。

### D5：安全边界与零匿名断言依赖注入
- **SSRF 防护**：`http_request` 节点复用 `utils.NewSSRFSafeHTTPClient`，显式校验仅允许 `http`/`https` 协议，单次超时上限 30s、响应体上限 1MB。
- **KB 物理隔离**：`kb_retrieval` 节点以执行发起人的 `Caller` 上下文校验目标 `kb_ids` 归属与可读权，严禁绕过租户隔离读取他库。
- **沙箱边界**：`code` 节点仅通过显式注入的 `WorkflowCodeRunner` 窄接口调用隔离沙箱；未装配沙箱时明确报错，绝不在宿主机裸跑脚本。
- **循环上限**：`loop` 节点 `max_iterations` 强制钳制在 `[1, 50]`，防止恶意图导致 CPU/Token 爆炸。
- **Webhook 鉴权**：仅允许 `is_published == true` 且触发器为 `webhook` 的工作流接收外部调用，并使用 `crypto/subtle.ConstantTimeCompare` 校验 `X-Workflow-Secret`。
- **容器装配**：所有依赖均定义具名窄接口或具体指针注入 `internal/container/container.go`，严格满足 `TestContainerHasZeroAnonymousInterfaceTypeAssertions` AST 静态守卫。

### D6：能力接入三分法（内置 Tool `run_agent_workflow`）
- 在 `internal/agent/tools/agent_workflow.go` 实现 `RunAgentWorkflowTool`（归类为「核心能力 → 内置 Tool」）：
  - 支持 `action: "list"` 列出本租户已发布的工作流清单（含名称、描述、输入字段提示）；
  - 支持 `action: "run"` 指定 `workflow_id` 与 `inputs` 同步触发执行并返回输出摘要或人工审批等待提示。
- 在 `AgentWorkflowHandler` 读/写端点补充 `@x-agent` OpenAPI 注解，与风帆助手 `run_operation` 体系互通。

### D7：前端架构与性能守卫
- **路由懒加载**：`/platform/workflows` 路由使用动态 `import()`，Vue Flow 独立打包为异步 chunk，绝不进入主入口包，亦不触发 `threeLazyBundle.test.mjs` 告警。
- **风格与国际化**：全部 UI 样式使用 `--app-radius-*`、`--app-text-*`、`--app-motion-*` 与 `--td-*` 令牌，严格通过 `styleGuard.test.mjs`；所有文案纳入 `zh-CN.ts`（并同步多语言回落），通过 `npm run check-i18n`。

---

## 3. 数据库设计（PG `000184` + SQLite `000087`）

### 3.1 `workflow_definitions`
| 列名 | PG 类型 | SQLite 类型 | 说明 |
| :--- | :--- | :--- | :--- |
| `id` | `VARCHAR(36) PK` | `TEXT PK` | UUID |
| `tenant_id` | `BIGINT NOT NULL` | `INTEGER NOT NULL` | 所属租户 |
| `name` | `VARCHAR(200) NOT NULL` | `TEXT NOT NULL` | 工作流名称 |
| `description` | `TEXT NOT NULL DEFAULT ''` | `TEXT NOT NULL DEFAULT ''` | 简介 |
| `graph_json` | `JSONB NOT NULL` | `TEXT NOT NULL` | Vue Flow `{nodes, edges, viewport}` |
| `trigger_type` | `VARCHAR(32) NOT NULL DEFAULT 'manual'` | `TEXT NOT NULL DEFAULT 'manual'` | 冗余自开始节点，便于定时/Webhook 索引 |
| `trigger_config` | `JSONB NOT NULL DEFAULT '{}'` | `TEXT NOT NULL DEFAULT '{}'` | Cron / 时区 / 事件配置 |
| `webhook_secret` | `VARCHAR(128) NOT NULL DEFAULT ''` | `TEXT NOT NULL DEFAULT ''` | Webhook 鉴权密钥（响应默认脱敏，支持重置） |
| `version` | `INT NOT NULL DEFAULT 1` | `INTEGER NOT NULL DEFAULT 1` | 单调递增版本号 |
| `is_published` | `BOOLEAN NOT NULL DEFAULT FALSE` | `INTEGER NOT NULL DEFAULT 0` | 是否已发布 |
| `created_by` | `VARCHAR(36) NOT NULL` | `TEXT NOT NULL` | 创建人 |
| `created_at` / `updated_at` / `deleted_at` | `TIMESTAMPTZ` | `DATETIME` | 标准时间戳与软删 |

### 3.2 `workflow_runs`
| 列名 | 说明 |
| :--- | :--- |
| `id`, `workflow_id`, `workflow_version`, `tenant_id` | 主键、工作流关联与版本快照、租户隔离键 |
| `trigger_type` | `manual` / `scheduled` / `webhook` / `event` / `agent_tool` |
| `status` | `pending` / `running` / `waiting_approval` / `completed` / `failed` / `cancelled` |
| `input_json`, `output_json`, `variables_json` | 入参、最终出参、断点续跑变量快照 |
| `error_message`, `started_at`, `completed_at`, `created_by`, `created_at`, `updated_at` | 错误摘要、起止时间与发起人 |

### 3.3 `workflow_node_executions`
| 列名 | 说明 |
| :--- | :--- |
| `id`, `run_id`, `tenant_id`, `node_id`, `node_type`, `node_label` | 节点执行标识与快照 |
| `status` | `pending` / `running` / `waiting_approval` / `completed` / `failed` / `skipped` / `cancelled` |
| `attempt`, `input_json`, `output_json`, `error_message` | 重试次数、输入输出与错误 |
| `approval_status`, `approved_by`, `approval_comment` | 人工审批状态（`pending`/`approved`/`rejected`）与审批人意见 |
| `started_at`, `completed_at`, `duration_ms`, `created_at` | 耗时与时间轴 |

---

## 4. REST & SSE API 契约

| 方法 | 路径 | 权限 | 说明 |
| :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/workflows/templates` | Viewer | 获取内置工作流起步模板 |
| `POST` | `/api/v1/workflows/validate` | Viewer | 校验 DAG 图结构（环路/节点/边） |
| `GET` | `/api/v1/workflows` | Viewer | 分页列出本租户工作流 |
| `POST` | `/api/v1/workflows` | Contributor | 创建工作流草稿 |
| `GET` | `/api/v1/workflows/:id` | Viewer | 获取工作流定义详情 |
| `PUT` | `/api/v1/workflows/:id` | Contributor | 更新工作流（自动递增 `version`） |
| `DELETE` | `/api/v1/workflows/:id` | Admin | 软删除工作流 |
| `POST` | `/api/v1/workflows/:id/publish` | Admin | 发布 / 取消发布工作流（含可选重置 Webhook 密钥） |
| `POST` | `/api/v1/workflows/:id/run` | Contributor | 手动运行工作流（支持 `sync: true/false`） |
| `GET` | `/api/v1/workflows/:id/runs` | Viewer | 查询该工作流运行历史 |
| `GET` | `/api/v1/workflow-runs/:run_id` | Viewer | 获取单次运行及全部节点执行明细 |
| `GET` | `/api/v1/workflow-runs/:run_id/stream` | Viewer | SSE 实时推送运行与节点状态变化 |
| `POST` | `/api/v1/workflow-runs/:run_id/cancel` | Contributor | 取消运行中/待审批的任务 |
| `POST` | `/api/v1/workflow-runs/:run_id/nodes/:node_id/approve` | Contributor | 批准人工审批节点并续跑下游 DAG |
| `POST` | `/api/v1/workflow-runs/:run_id/nodes/:node_id/reject` | Contributor | 驳回人工审批节点 |
| `POST` | `/api/v1/workflows/:id/webhook` | Secret Header | 外部 Webhook 触发（校验 `X-Workflow-Secret`） |
