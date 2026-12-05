# S3 — Agent API 对外发布

> 阶段：下一代能力 · S3
> 类型：Tier B+（规格 + 任务拆分 + 验收自查）
> 状态：✅ 已交付并全部验收通过（2026-12-05）

---

## 1. 需求概述

让企业管理员能够将内部 Agent 发布为标准 API 端点，供外部系统通过 OpenAI 兼容协议调用。包含：
1. Agent 范围的 API Key（限定 key 只能访问指定 Agent，支持创建与更新持久化）
2. OpenAI 兼容的 `POST /api/v1/chat/completions` 与标准路径别名 `POST /v1/chat/completions`（支持 `Authorization: Bearer sk-...`、X-API-Key 及 JWT，并支持 `stream=false` 与 `stream=true` SSE 流式响应）
3. 按 key 聚合的用量计量（PG `000183` + SQLite `000088` 双库兼容），以及强制租户隔离的按 key/按租户时间范围统计接口
4. 按 API Key 维度的滑动窗口限流（Redis + 本地互斥兜底）
5. 自动生成的 Per-Agent API 参考文档端点与前端配置界面

## 2. 验收标准

- **S3-A1**：`TenantAPIKey` 增加 `agent_ids` 字段，创建/更新/列表 API 与前端 API Key 管理抽屉完整支持配置、校验与持久化
- **S3-A2**：`POST /api/v1/chat/completions` 与 `POST /v1/chat/completions` 支持 `Authorization: Bearer sk-...` / `X-API-Key` / JWT 认证，`model` 字段映射 `agent-<id>` 或 `<id>`，接入真实 `AgentQA` / `KnowledgeQA` 对话管线并返回 OpenAI 标准响应
- **S3-A3**：同时支持 `stream=false`（`chat.completion` JSON）与 `stream=true`（`text/event-stream` 增量 `chat.completion.chunk` + `data: [DONE]`）两种模式
- **S3-A4**：`agent_ids` 范围检查与 `apiKeyGroup` 能力门控生效——API Key 需具备 `FullAccess` 或 `chat` 能力且只能访问 `agent_ids` 允许列表中的同租户智能体（空列表表示不限）；越权返回 403
- **S3-A5**：用量计量表 `api_key_usage_records`（PG `000183` + SQLite `000088`）异步可靠记录每次流式/非流式请求的 token 用量、耗时与错误状态（带超时保护与失败告警日志）
- **S3-A6**：用量统计 API：`GET /api/v1/tenants/:id/api-keys/:key_id/usage`（及兼容别名 `/api-usage/keys/:key_id`）与 `GET /api/v1/tenants/:id/api-usage/summary` 支持 `?from=&to=` 时间范围筛选并强制校验租户与 Key 归属（跨租户返 404）
- **S3-A7**：独立按 Key 滑动窗口限流中间件 `OpenAIChatRateLimit`（Redis sliding window + 本地兜底）应用于 `/chat/completions`，超限返回 429 与 `Retry-After`
- **S3-A8**：API 文档端点 `GET /api/v1/agents/:id/api-reference` 返回该 Agent 的 OpenAI 兼容接入参考（端点、认证头、`model` 标识、请求/响应 Schema、限流与 cURL / Python SDK 示例），并在智能体编辑页展示

## 3. 设计决策

- **D1**：复用已有 `TenantAPIKey` 体系，不新建 key 表——仅新增 `agent_ids` 字段并在 `CreateAPIKey`/`UpdateAPIKey` 全链路校验归属
- **D2**：在 `AuthWithRevocation` 中对 `Authorization: Bearer sk-...` 前缀直接走 API Key 认证，无缝兼容标准 OpenAI SDK（同时不影响非法 JWT 的原有 401 路径）
- **D3**：路由同时注册在 `/api/v1/chat/completions`（经 `g.apiKeyGroup(..., apiKeyChat(apiKeyFullAccess()))` 放行）与标准别名 `/v1/chat/completions`
- **D4**：复用 `EventBus`（`EventAgentFinalAnswer` / `EventAgentComplete` / `EventError`）驱动真实 `AgentQA` 与 `KnowledgeQA`，实现非流式聚合与流式实时 SSE chunk 推送
- **D5**：用量写入使用独立 5s 超时上下文异步执行并打 `logger.Warnf`；SQL 聚合使用 ANSI `CAST(COALESCE(AVG(duration_ms), 0) AS INTEGER)` 兼容 PG 与 SQLite

## 4. 数据库变更

- PostgreSQL：`migrations/versioned/000183_agent_api_publishing.{up,down}.sql`
- SQLite：`migrations/sqlite/000088_s3_s4_api_and_prompt_versions.{up,down}.sql`

## 5. API 契约

| 方法 | 路径 | 权限 | 说明 |
| :--- | :--- | :--- | :--- |
| `POST` | `/api/v1/chat/completions` | API Key (`chat`/FullAccess) 或 JWT | OpenAI 兼容对话补全（流式/非流式） |
| `POST` | `/v1/chat/completions` | API Key (`chat`/FullAccess) 或 JWT | OpenAI 标准路径别名 |
| `GET` | `/api/v1/tenants/:id/api-keys/:key_id/usage` | Admin+ (`PathTenantMatch`) | 单 Key 用量统计（支持 `from`/`to`） |
| `GET` | `/api/v1/tenants/:id/api-usage/summary` | Admin+ (`PathTenantMatch`) | 租户下全量 Key 用量汇总 |
| `GET` | `/api/v1/agents/:id/api-reference` | Viewer+（本租户可读） | Per-Agent API 接入参考文档 |
