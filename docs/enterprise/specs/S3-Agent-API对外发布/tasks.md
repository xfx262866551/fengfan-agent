# S3 — Agent API 对外发布：任务拆分表（tasks.md）

> 对应规格：[spec.md](spec.md)（S3-A1 ～ S3-A8）

| 任务编号 | 任务内容 | 对应验收 | 涉及产物 | 状态 |
| :--- | :--- | :--- | :--- | :--- |
| S3-0 | 完善规格、任务拆分与验收自查文档，清理容器草稿文件并登记索引 | 全部 | `docs/enterprise/specs/S3-*`、`specs/README.md`、`需求追踪矩阵.md` | ✅ 已完成 |
| S3-1 | 补齐 SQLite `000088` 双库迁移与 `api_key_usage_records` ANSI 聚合 + 租户隔离 | S3-A1, S3-A5, S3-A6 | `migrations/sqlite/000088_*`、`migration_sqlite_versioned_schema_test.go`、`repository/api_key_usage.go` | ✅ 已完成 |
| S3-2 | 打通 Tenant API Key `agent_ids` 创建/更新/列表校验与持久化 | S3-A1, S3-A4 | `interfaces/tenant.go`、`service/tenant_api_key.go`、`repository/tenant_api_key.go`、`handler/tenant.go` | ✅ 已完成 |
| S3-3 | 打通 `Authorization: Bearer sk-...` 认证、`apiKeyGroup` 路由白名单与 `/v1/chat/completions` 别名 | S3-A2, S3-A4 | `internal/middleware/auth.go`、`internal/router/routes_s3_s4.go`、`internal/router/router.go` | ✅ 已完成 |
| S3-4 | 重构 `SimpleChatService` 接入真实 `AgentQA`/`KnowledgeQA` 与 OpenAI SSE 流式/非流式响应 | S3-A2, S3-A3 | `internal/application/service/simple_chat_service.go`、`internal/handler/openai_compat.go` | ✅ 已完成 |
| S3-5 | 补齐独立按 Key 滑动窗口限流、可靠用量写入、时间范围统计与 `/api-reference` 端点 | S3-A5, S3-A6, S3-A7, S3-A8 | `middleware/auth_public_ratelimit.go`、`handler/openai_compat.go`、`router/routes_s3_s4.go` | ✅ 已完成 |
| S3-6 | 前端 API Key `agent_ids` 选择器、单 Key 用量弹窗与 Agent API 参考面板 + 6 语言同步 | S3-A1, S3-A6, S3-A8 | `ApiIntegrationSettings.vue`、`AgentApiReferencePanel.vue`、`api/tenant/index.ts`、`locales/*.ts` | ✅ 已完成 |
| S3-7 | 补齐 Go `-race` 单测、前端测试、`verify-enterprise` 9/9 门禁与 `:18080` 实机 API + 浏览器验收 | 全部 | `openai_compat_test.go`、`agentPromptAndPublish.test.ts`、`验收自查表.md` | ✅ 已完成 |
