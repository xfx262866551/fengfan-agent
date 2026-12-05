# S1 — 可视化 Agent 工作流编排器（含 S6 多 Agent 协作子 Agent 节点）

> 阶段：下一代能力 · S1（合并 S6）
> 类型：Tier C（完整架构与需求规格套件）
> 状态：实施中（2026-12-05 立项并先建文档）
> 配套文档：[requirements.md](requirements.md) ｜ [design.md](design.md) ｜ [tasks.md](tasks.md) ｜ [验收自查表.md](验收自查表.md)

---

## 1. 目标与背景

让企业团队能够在风帆平台内以拖拽连线（DAG 有向无环图）的方式编排多步骤 AI 业务流程，替代此前仅有的固定线性文档工作流，并与现有知识库、容灾模型池、外部只读数据库（NL2SQL）、代码沙箱、人工审批门禁及多 Agent 协作系统（S6）原生打通。

## 2. 技术选型结论

| 层级 | 选型 | 说明 |
| :--- | :--- | :--- |
| 前端编排画布 | **Vue Flow**（`@vue-flow/core` + `background`/`controls`/`minimap`，MIT） | Vue 3 原生、路由级懒加载，内置缩放/小地图，配合拓扑分层自动布局、Undo/Redo 与连线成环拦截 |
| 后端 DAG 执行引擎 | **Go 原生 DAG Coordinator + Asynq / SyncExecutor 双模调度** | 零新基础设施；Kahn 拓扑排序 + 同层就绪节点并发执行 + 分支跳过传播；JSON 图定义预留 Temporal 迁移兼容性 |
| 持久层 | **PostgreSQL（`000184`）+ SQLite（`000087`）双迁移** | `workflow_definitions`、`workflow_runs`、`workflow_node_executions` 三张租户隔离表 |
| Agent 对话调用（三分法） | **内置 Tool `run_agent_workflow` + `@x-agent` OpenAPI 操作** | 风帆助手及任意 Agent 可在对话中检索并调用本租户已发布的工作流 |

## 3. 12 类标准节点全景

| 类别 | 节点类型（`type`） | 能力说明 | 复用既有模块 |
| :--- | :--- | :--- | :--- |
| 触发与结束 | `trigger` | 手动 / Cron 定时 / Webhook / 事件触发 | `internal/automation/trigger.go` |
| 触发与结束 | `output` | 结构化结果映射与最终输出汇总 | 新建 |
| AI 与知识 | `llm` | 调用租户模型池，支持系统/用户提示词模板与计量 | `interfaces.ModelService` |
| AI 与知识 | `kb_retrieval` | 租户权限裁剪的混合检索（返回片段与引用） | `interfaces.KnowledgeBaseService.HybridSearch` |
| AI 与知识 | `sub_agent` | 调用本租户其他智能体（**S6 合并能力**） | `interfaces.CustomAgentService` / `collaboration` |
| 数据与工具 | `external_db` | 外部业务库只读 NL2SQL 查询 | `service.ExternalDBQueryService` |
| 数据与工具 | `code` | 沙箱内安全代码执行（未启沙箱时显式拒止，绝不宿主机裸跑） | `internal/sandbox` |
| 数据与工具 | `http_request` | 出站 HTTP 调用（强制 SSRF 防护与体积/超时上限） | `utils.NewSSRFSafeHTTPClient` |
| 逻辑控制 | `condition` | `if/else` 与多路 `switch` 条件分支路由 | 新建 |
| 逻辑控制 | `loop` | `for_each` / `while` 受控循环（硬上限 50 次防死循环） | 新建 |
| 逻辑控制 | `variable` | 工作流上下文变量赋值、模板拼装与 JSON 解析 | 新建 |
| 人机协同 | `human_approval` | 暂停等待审批人在线批准或驳回，批准后从断点续跑下游 DAG | 新建（持久化断点 + 审计留痕） |

## 4. 分批交付规划

- **S1-a**：PG/SQLite 双迁移、类型与仓储层、DAG 校验与协调器、基础节点（`trigger`/`llm`/`condition`/`variable`/`output`）与 CRUD/Run REST API
- **S1-b**：Vue Flow 可视化画布、12 类自定义节点卡片、拖拽建点/连线防环/自动布局/撤销重做、节点属性检查器、保存/发布与内置模板库
- **S1-c**：高级节点执行器（`kb_retrieval`/`external_db`/`http_request`/`code`/`loop`/`human_approval`）+ 审批暂停/恢复闭环 + 实时运行 SSE 与审批抽屉
- **S1-d**：`sub_agent` 子 Agent 节点（S6 合并）、Webhook 与 Cron 定时触发调度、内置 `run_agent_workflow` Agent Tool、运行历史与全链路验证
