-- 000095_audit_20261207_schema_hardening.down.sql
-- 注意：仅回退索引与外键结构约束；up.sql 中已清洗的孤儿行与重复 running 状态不伪造恢复。

CREATE TABLE kb_document_acl_rules_prev (
    id                   VARCHAR(36)  PRIMARY KEY,
    tenant_id            INTEGER      NOT NULL,
    knowledge_base_id    VARCHAR(36)  NOT NULL,
    knowledge_id         VARCHAR(36)  NOT NULL,
    acl_mode             VARCHAR(24)  NOT NULL DEFAULT 'inherit',
    allowed_user_ids     TEXT         NOT NULL DEFAULT '[]',
    allowed_dept_ids     TEXT         NOT NULL DEFAULT '[]',
    allowed_external_ids TEXT         NOT NULL DEFAULT '[]',
    allowed_roles        TEXT         NOT NULL DEFAULT '[]',
    source_provider      VARCHAR(32)  NOT NULL DEFAULT '',
    external_doc_id      VARCHAR(255) NOT NULL DEFAULT '',
    updated_at           DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_at           DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP
);

INSERT INTO kb_document_acl_rules_prev (
    id, tenant_id, knowledge_base_id, knowledge_id, acl_mode,
    allowed_user_ids, allowed_dept_ids, allowed_external_ids, allowed_roles,
    source_provider, external_doc_id, updated_at, created_at
)
SELECT
    id, tenant_id, knowledge_base_id, knowledge_id, acl_mode,
    allowed_user_ids, allowed_dept_ids, allowed_external_ids, allowed_roles,
    source_provider, external_doc_id, updated_at, created_at
FROM kb_document_acl_rules;

DROP TABLE kb_document_acl_rules;
ALTER TABLE kb_document_acl_rules_prev RENAME TO kb_document_acl_rules;

CREATE UNIQUE INDEX IF NOT EXISTS uq_kb_doc_acl_knowledge
    ON kb_document_acl_rules (knowledge_base_id, knowledge_id);
CREATE INDEX IF NOT EXISTS idx_kb_doc_acl_mode
    ON kb_document_acl_rules (knowledge_base_id, acl_mode);
CREATE INDEX IF NOT EXISTS idx_kb_doc_acl_tenant
    ON kb_document_acl_rules (tenant_id);
CREATE INDEX IF NOT EXISTS idx_kb_doc_acl_ext_doc
    ON kb_document_acl_rules (knowledge_base_id, source_provider, external_doc_id);

DROP INDEX IF EXISTS idx_workflow_definitions_published_trigger;
CREATE INDEX IF NOT EXISTS idx_workflow_definitions_published_trigger
    ON workflow_definitions (is_published, trigger_type);
