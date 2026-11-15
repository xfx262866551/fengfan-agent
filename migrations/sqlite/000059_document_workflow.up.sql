-- Migration: 000059_document_workflow
-- Description: 文档工作流（起草/人审/下发门禁，SQLite 版，对应 versioned/000151）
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
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL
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
    reviewed_at TIMESTAMP,
    created_at TIMESTAMP NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_document_workflow_versions_slot
    ON document_workflow_versions(workflow_id, version);
CREATE INDEX IF NOT EXISTS idx_document_workflow_versions_workflow
    ON document_workflow_versions(workflow_id);
