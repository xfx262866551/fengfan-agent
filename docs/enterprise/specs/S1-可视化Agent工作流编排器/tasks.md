# S1 — 可视化 Agent 工作流编排器：任务拆分表（tasks.md）

> 对应规格：[requirements.md](requirements.md) ｜ [design.md](design.md)
> 遵循《开发实施书：下一代能力规划》§3.5 四批拆分（S1-a / S1-b / S1-c / S1-d）

| 批次 | 任务编号 | 任务内容 | 对应验收 | 涉及产物 | 状态 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| 文档 | S1-0 | 先行落盘完整 Tier C 规格文档（`spec.md`、`requirements.md`、`design.md`、`tasks.md`、`验收自查表.md`）并登记索引 | 全部 | `docs/enterprise/specs/S1-可视化Agent工作流编排器/*`、`specs/README.md`、`需求追踪矩阵.md` | ✅ 已完成 |
| S1-a | S1-1 | PostgreSQL（`000184`）与 SQLite（`000087`）双套迁移脚本 + `internal/types/agent_workflow.go` 数据模型与 Asynq 任务常量 | S1-A1 | `migrations/versioned/000184_*`、`migrations/sqlite/000087_*`、`internal/types/agent_workflow.go`、`internal/types/task.go` | ✅ 已完成 |
| S1-a | S1-2 | 租户隔离仓储层 `AgentWorkflowRepository`（定义 CRUD、运行与节点执行持久化、断点快照读写） | S1-A1, S1-A2 | `internal/application/repository/agent_workflow.go` | ✅ 已完成 |
| S1-a | S1-3 | DAG 静态校验（Kahn 防环、节点/边/配置检查）、模板变量插值器、条件评估器与分支跳过引擎 | S1-A3, S1-A4, S1-A5 | `internal/application/service/agent_workflow_dag.go` | ✅ 已完成 |
| S1-a | S1-4 | Go DAG Coordinator（波次并发、Asynq/Sync 双模调度、取消与 SSE 广播）+ 基础节点执行器（`trigger`/`llm`/`condition`/`variable`/`output`） | S1-A4, S1-A5, S1-A13 | `internal/application/service/agent_workflow_service.go`、`agent_workflow_executors.go` | ✅ 已完成 |
| S1-c | S1-5 | 高级节点执行器：`kb_retrieval`（租户裁剪混合检索）、`external_db`（只读 NL2SQL）、`http_request`（SSRF 防护）、`code`（沙箱隔离）、`loop`（≤50 次硬上限） | S1-A6, S1-A7, S1-A8, S1-A9 | `internal/application/service/agent_workflow_executors.go` | ✅ 已完成 |
| S1-c | S1-6 | 人工审批节点 `human_approval` 持久化暂停、审批/驳回接口与下游 DAG 断点续跑 | S1-A10 | `agent_workflow_service.go`、`handler/agent_workflow.go` | ✅ 已完成 |
| S1-d | S1-7 | 子 Agent 节点 `sub_agent`（S6 合并）、Webhook 密钥触发、Cron 定时触发器与内置 Agent Tool `run_agent_workflow` | S1-A11, S1-A12, S1-A14 | `agent_workflow_executors.go`、`agent_workflow_scheduler.go`、`internal/agent/tools/agent_workflow.go` | ✅ 已完成 |
| S1-a/d | S1-8 | HTTP/SSE/Webhook Handler、RBAC 路由与零匿名断言 DI 容器装配 + 全量后端单测（含 `-race`） | S1-A2, S1-A13, S1-A18 | `internal/handler/agent_workflow.go`、`internal/router/routes_agent_workflow.go`、`container.go`、`*_test.go` | ✅ 已完成 |
| S1-b | S1-9 | 安装 Vue Flow（`@vue-flow/core` 等），构建 `api/agentWorkflow.ts`、`workflowModel.ts`（12 类节点目录、防环校验、自动布局、3 套模板）与 `WorkflowNodeCard.vue` | S1-A15 | `frontend/package.json`、`frontend/src/api/agentWorkflow.ts`、`frontend/src/components/workflow/*` | ✅ 已完成 |
| S1-b/c/d | S1-10 | 构建 `WorkflowNodeInspector.vue`（12 类节点配置面板）、`WorkflowRunDrawer.vue`（试运行、实时高亮、人工审批与历史）及主页面 `WorkflowOrchestratorView.vue` | S1-A15, S1-A16 | `frontend/src/components/workflow/*`、`frontend/src/views/workflow/WorkflowOrchestratorView.vue` | ✅ 已完成 |
| S1-b/d | S1-11 | 平台路由/控制台/顶栏/命令面板接入、多语言 i18n、样式令牌合规与前端单元测试 | S1-A17 | `router/index.ts`、`officeConsoleCatalog.ts`、`locales/*.ts`、`workflowModel.test.ts` | ✅ 已完成 |
| 验收 | S1-12 | Go 双端构建与 `-race` 测试、前端构建与 `web/` 同步、全量 `verify-enterprise.py` 门禁与实机浏览器闭环验收 | S1-A18 | `验收自查表.md`、实机浏览器证据（`:18080`） | ✅ 已完成 |
