-- 阶段2：文档工作流（起草 → 人审 → 下发）。
--
-- 核心约束：「未审不得下发」。审批落在具体版本上，workflow 只镜像最新
-- 版本的状态；发布/导出端点强制检查 approved，避免出现「改完再审」的缝隙。
CREATE TABLE IF NOT EXISTS document_workflows (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    owner_user_id VARCHAR(36) NOT NULL,
    title VARCHAR(255) NOT NULL,
    doc_type VARCHAR(32) NOT NULL DEFAULT 'general',
    requirements TEXT NOT NULL DEFAULT '',
    model_id VARCHAR(64) NOT NULL DEFAULT '',
    status VARCHAR(20) NOT NULL DEFAULT 'draft',
    current_version INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_document_workflows_tenant
    ON document_workflows(tenant_id, updated_at);
CREATE INDEX IF NOT EXISTS idx_document_workflows_owner
    ON document_workflows(tenant_id, owner_user_id);

CREATE TABLE IF NOT EXISTS document_workflow_versions (
    id VARCHAR(36) PRIMARY KEY,
    workflow_id VARCHAR(36) NOT NULL,
    tenant_id BIGINT NOT NULL,
    version INTEGER NOT NULL,
    content TEXT NOT NULL DEFAULT '',
    note TEXT NOT NULL DEFAULT '',
    status VARCHAR(20) NOT NULL DEFAULT 'draft',
    author_user_id VARCHAR(36) NOT NULL,
    reviewer_user_id VARCHAR(36) NOT NULL DEFAULT '',
    review_comment TEXT NOT NULL DEFAULT '',
    reviewed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_document_workflow_versions_slot
    ON document_workflow_versions(workflow_id, version);
CREATE INDEX IF NOT EXISTS idx_document_workflow_versions_workflow
    ON document_workflow_versions(workflow_id);
