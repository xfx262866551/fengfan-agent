-- 000094_cloud_connectors_and_mcp_governance.up.sql (任务218、219 / A124、A125，对应 versioned/000190)
-- 同步递增 internal/database/migration_sqlite_versioned_schema_test.go expectedSQLiteMigrationVersion (93 -> 94)。

CREATE TABLE IF NOT EXISTS cloud_knowledge_connectors (
    id                   VARCHAR(36)  PRIMARY KEY,
    tenant_id            INTEGER      NOT NULL,
    knowledge_base_id    VARCHAR(36)  NOT NULL,
    provider             VARCHAR(32)  NOT NULL,
    name                 VARCHAR(255) NOT NULL,
    base_url             VARCHAR(512) NOT NULL DEFAULT '',
    space_or_folder_id   VARCHAR(255) NOT NULL DEFAULT '',
    encrypted_config     TEXT         NOT NULL DEFAULT '',
    sync_interval_mins   INTEGER      NOT NULL DEFAULT 60,
    enabled              BOOLEAN      NOT NULL DEFAULT 1,
    sync_cursor          TEXT         NOT NULL DEFAULT '',
    last_sync_status     VARCHAR(32)  NOT NULL DEFAULT 'idle',
    last_sync_error      TEXT         NOT NULL DEFAULT '',
    last_synced_docs     INTEGER      NOT NULL DEFAULT 0,
    last_synced_at       DATETIME,
    created_by           VARCHAR(36)  NOT NULL DEFAULT '',
    created_at           DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at           DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at           DATETIME
);

CREATE INDEX IF NOT EXISTS idx_cloud_connectors_tenant_kb ON cloud_knowledge_connectors (tenant_id, knowledge_base_id);
CREATE INDEX IF NOT EXISTS idx_cloud_connectors_deleted_at ON cloud_knowledge_connectors (deleted_at);

CREATE TABLE IF NOT EXISTS kb_document_acl_rules (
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

CREATE UNIQUE INDEX IF NOT EXISTS uq_kb_doc_acl_knowledge ON kb_document_acl_rules (knowledge_base_id, knowledge_id);
CREATE INDEX IF NOT EXISTS idx_kb_doc_acl_mode ON kb_document_acl_rules (knowledge_base_id, acl_mode);
CREATE INDEX IF NOT EXISTS idx_kb_doc_acl_tenant ON kb_document_acl_rules (tenant_id);
CREATE INDEX IF NOT EXISTS idx_kb_doc_acl_ext_doc ON kb_document_acl_rules (knowledge_base_id, source_provider, external_doc_id);

ALTER TABLE mcp_services ADD COLUMN governance_config TEXT NOT NULL DEFAULT '{}';
