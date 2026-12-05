# S4 — Prompt 版本管理与 A/B 测试：任务拆分表（tasks.md）

> 对应规格：[spec.md](spec.md)（S4-A1 ～ S4-A7）

| 任务编号 | 任务内容 | 对应验收 | 涉及产物 | 状态 |
| :--- | :--- | :--- | :--- | :--- |
| S4-0 | 完善规格、任务拆分与验收自查文档并登记索引 | 全部 | `docs/enterprise/specs/S4-*`、`specs/README.md`、`需求追踪矩阵.md` | ✅ 已完成 |
| S4-1 | 补齐 SQLite `000088` 迁移、UUID `BeforeCreate` 与双库安全 `ABTestConfig` Valuer/Scanner | S4-A1, S4-A2, S4-A3 | `migrations/sqlite/000088_*`、`internal/types/agent_prompt_version.go`、`custom_agent.go` | ✅ 已完成 |
| S4-2 | 修复 P0 跨租户越权漏洞（Repository / Adapter / Service / Handler 全链路强制 `tenant_id` 与私密可见性校验） | S4-A6 | `repository/agent_prompt_version.go`、`service/agent_prompt_adapter.go`、`agent_prompt_version_service.go`、`handler/agent_prompt_version.go` | ✅ 已完成 |
| S4-3 | 实现 `langfuse.Trace.AddMetadata` 并在 `session_agent_qa.go` 上报 `prompt_variant` 与 `prompt_version` | S4-A4, S4-A5, S4-A7 | `internal/tracing/langfuse/tracer.go`、`internal/application/service/session_agent_qa.go` | ✅ 已完成 |
| S4-4 | 通过 `container_wiring.go` 编译期强类型装配替换运行期类型断言 | S4-A4 | `internal/application/service/container_wiring.go`、`internal/container/container.go` | ✅ 已完成 |
| S4-5 | 构建前端 `AgentPromptVersionPanel.vue` 挂载至智能体编辑弹窗并同步 6 语言包 | S4-A6 | `frontend/src/api/agentPromptAndPublish.ts`、`AgentPromptVersionPanel.vue`、`AgentEditorModal.vue`、`locales/*.ts` | ✅ 已完成 |
| S4-6 | 补齐 Go `-race`（含跨租户负对照与 Langfuse metadata 单测）、前端测试、`verify-enterprise` 与实机验收 | 全部 | `agent_prompt_version_service_test.go`、`agent_prompt_version_test.go`、`验收自查表.md` | ✅ 已完成 |
