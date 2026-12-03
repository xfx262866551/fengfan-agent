# 企业平台逻辑数据模型与外键边界说明（#38 / #39）

> 架构裁定（对应审查工单 `#38` 方案 2 与 `#39`）：本系统采用 **「应用层事务 + 逻辑外键」** 维护跨表一致性，不在物理数据库层全面强制 `FOREIGN KEY` 约束，以避免与 GORM 软删除（`deleted_at`）、分表/异步归档及多租户批量迁移产生级联删除冲突。

## 1. GORM 结构体关联标注约定（#39）

`internal/types/` 中部分结构体（如 `User.Tenant`、`AuthToken.User`、`Session.Messages`、`Organization.*`、`KnowledgeBaseShare.*`、`AgentShare.*`）保留了 `gorm:"foreignKey:..."` 字段用于文档可读性与手动回填 DTO，但全仓不依赖隐式 `Preload()`；相关字段均已加注 `// GORM 关联标注（当前未 Preload，仅文档与逻辑关系用途，#39）`，跨表查询与级联清理统一由 repository/service 显式执行。

## 2. 核心实体逻辑关系图（Mermaid ER）

```mermaid
erDiagram
    tenants ||--o{ tenants : "parent_id (company -> dept)"
    tenants ||--o{ tenant_members : "tenant_id"
    users ||--o{ tenant_members : "user_id"
    users ||--o{ auth_tokens : "user_id"

    tenants ||--o{ knowledge_bases : "tenant_id"
    knowledge_bases ||--o{ knowledges : "knowledge_base_id"
    knowledges ||--o{ chunks : "knowledge_id"
    knowledge_bases ||--o{ kb_access_grants : "kb_id"
    knowledge_bases ||--o{ wiki_portals : "knowledge_base_id"

    tenants ||--o{ sessions : "tenant_id"
    users ||--o{ sessions : "user_id"
    sessions ||--o{ messages : "session_id"

    tenants ||--o{ custom_agents : "tenant_id"
    tenants ||--o{ automations : "tenant_id"
    automations ||--o{ automation_runs : "automation_id"

    tenants ||--o{ supervisor_directives : "company_tenant_id / target_dept_tenant_id"
    supervisor_directives ||--o{ directive_events : "directive_id"

    tenants ||--o{ budget_quotas : "root_tenant_id"
    budget_quotas ||--o{ budget_alert_events : "quota_id"
    tenants ||--o{ llm_usage : "tenant_id"
    tenants ||--o{ audit_logs : "tenant_id"
```

## 3. 应用层一致性保证清单

| 写路径 | 一致性机制 |
| :--- | :--- |
| 员工离职 / 跨部门调岗（任务 157） | 单事务清理 `kb_access_grants`、移交/归档个人库与非共享智能体、推进 `tokens_revoked_after` 吊销水位 |
| 上级 / AI 指令追溯（任务 181 / 194） | `supervisor_directives` 禁改正文/禁删 + `directive_events` 只追加 + `CASAdvanceStatus` 原子状态单调推进 |
| 知识库与分块删除 | 同步/异步清理 `chunks`、`embeddings`/`lite_embeddings` 与关联索引 |
| 过期数据留存（`EnterpriseRetentionRunner`） | 每日清理超 180 天会话消息、到期临时文件、到期借调授权及已吊销/过期超 7 天 `auth_tokens` |
