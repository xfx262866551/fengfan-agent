# S4 — Prompt 版本管理与 A/B 测试

> 阶段：下一代能力 · S4
> 类型：Tier B+（规格 + 任务拆分 + 验收自查）
> 状态：✅ 已交付并全部验收通过（2026-12-05）

---

## 1. 需求概述

为 Agent 的系统提示词（System Prompt）增加版本管理和 A/B 流量分割能力，使运营人员能够：
1. 保存多个不可变提示词版本，随时查看历史与一键切换/回退
2. 配置 A/B 测试，基于会话 ID 哈希将固定比例对话流量稳定路由到候选版本
3. 将选中的 `prompt_variant` 与 `prompt_version` 上报至 Langfuse Trace Metadata，在现有看板按变体对比效果

## 2. 验收标准

- **S4-A1**：Agent 支持多个不可变 Prompt 版本（`version_number` 自动递增、`content`、`description`、`created_by`、`created_at`），PG `000182` 与 SQLite `000088` 双库兼容
- **S4-A2**：Agent 支持 `active_prompt_version` 指针，指向当前生产生效版本
- **S4-A3**：Agent 支持 `ab_test_config`（`control` + `variant` + `split` 0.0–1.0），校验版本存在且归属当前租户
- **S4-A4**：Chat pipeline 在 `buildAgentConfig` 中根据 A/B 配置或 `active_prompt_version` 自动选择对应版本的 System Prompt
- **S4-A5**：选中的 `prompt_variant` 与 `prompt_version` 通过 `langfuse.Trace.AddMetadata` 实时写入当前活跃 Trace 的 metadata（并保留在 `Finish` 合并结果中）
- **S4-A6**：提供 `/api/v1/agents/:id/prompt-versions`、`/active-prompt-version`、`/ab-test` CRUD 接口与前端智能体编辑面板，强制租户隔离与私密智能体可见性保护（跨租户与越权访问返回 404/403）
- **S4-A7**：A/B 分流基于 `session_id` FNV-1a 哈希确定性计算，同一会话恒命中同一版本

## 3. 设计决策

- **D1**：版本存独立表 `agent_prompt_versions`，`custom_agents` 增 `active_prompt_version` 与 `ab_test_config` 字段；Go 侧通过 `BeforeCreate` 生成 UUID 及双库安全的 `ABTestConfig` Valuer/Scanner 保证 PG/SQLite 一致
- **D2**：全链路（Handler → Service → Adapter → Repository）显式传递并过滤 `tenant_id`，禁止跨租户读取或篡改任意智能体的 Prompt 版本与 A/B 配置；内置智能体禁止写操作；任务 171 `private` 智能体仅创建者或 Admin/Owner 可访问
- **D3**：通过 `container_wiring.go` 命名窄接口进行编译期强类型注入，消除 `container.go` 运行期类型断言
- **D4**：在 `langfuse.Trace` 暴露并发安全的 `AddMetadata` 方法，供 `session_agent_qa.go` 写入 `prompt_variant` / `prompt_version`

## 4. API 契约

| 方法 | 路径 | 权限 | 说明 |
| :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/agents/:id/prompt-versions` | Viewer+（同租户） | 列出全部版本（最新在前） |
| `POST` | `/api/v1/agents/:id/prompt-versions` | Contributor+（同租户） | 创建新的不可变版本 |
| `GET` | `/api/v1/agents/:id/prompt-versions/:version` | Viewer+（同租户） | 获取指定版本详情 |
| `PUT` | `/api/v1/agents/:id/active-prompt-version` | Contributor+（同租户） | 切换生产活跃版本 |
| `GET` | `/api/v1/agents/:id/ab-test` | Viewer+（同租户） | 获取当前 A/B 测试配置 |
| `PUT` | `/api/v1/agents/:id/ab-test` | Contributor+（同租户） | 设置或清除 A/B 测试配置 |
