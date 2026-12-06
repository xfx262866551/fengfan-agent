-- 阶段14 / 阶段C（任务218、219 / A124、A125）：企业云文档增量权限连接器、文档级 ACL 镜像表与 MCP 统一安全治理网关（对应 SQLite 000094）

CREATE TABLE IF NOT EXISTS cloud_knowledge_connectors (
    id                  VARCHAR(36)  PRIMARY KEY,
    tenant_id           BIGINT       NOT NULL,
    knowledge_base_id   VARCHAR(36)  NOT NULL,
    provider            VARCHAR(32)  NOT NULL, -- feishu_docs | dingtalk_docs | wecom_drive | confluence
    name                VARCHAR(255) NOT NULL,
    base_url            VARCHAR(512) NOT NULL DEFAULT '',
    space_or_folder_id  VARCHAR(255) NOT NULL DEFAULT '',
    encrypted_config    TEXT         NOT NULL DEFAULT '',
    sync_interval_mins  INTEGER      NOT NULL DEFAULT 60,
    enabled             BOOLEAN      NOT NULL DEFAULT TRUE,
    sync_cursor         TEXT         NOT NULL DEFAULT '',
    last_sync_status    VARCHAR(32)  NOT NULL DEFAULT 'idle',
    last_sync_error     TEXT         NOT NULL DEFAULT '',
    last_synced_docs    INTEGER      NOT NULL DEFAULT 0,
    last_synced_at      TIMESTAMPTZ,
    created_by          VARCHAR(36)  NOT NULL DEFAULT '',
    created_at          TIMESTAMPTZ  NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at          TIMESTAMPTZ  NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at          TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_cloud_connectors_tenant_kb ON cloud_knowledge_connectors (tenant_id, knowledge_base_id);
CREATE INDEX IF NOT EXISTS idx_cloud_connectors_deleted_at ON cloud_knowledge_connectors (deleted_at);

CREATE TABLE IF NOT EXISTS kb_document_acl_rules (
    id                  VARCHAR(36)  PRIMARY KEY,
    tenant_id           BIGINT       NOT NULL,
    knowledge_base_id   VARCHAR(36)  NOT NULL,
    knowledge_id        VARCHAR(36)  NOT NULL,
    acl_mode            VARCHAR(24)  NOT NULL DEFAULT 'inherit', -- inherit | restricted
    allowed_user_ids    JSONB        NOT NULL DEFAULT '[]'::jsonb,
    allowed_dept_ids    JSONB        NOT NULL DEFAULT '[]'::jsonb,
    allowed_external_ids JSONB       NOT NULL DEFAULT '[]'::jsonb,
    allowed_roles       JSONB        NOT NULL DEFAULT '[]'::jsonb,
    source_provider     VARCHAR(32)  NOT NULL DEFAULT '',
    external_doc_id     VARCHAR(255) NOT NULL DEFAULT '',
    updated_at          TIMESTAMPTZ  NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_at          TIMESTAMPTZ  NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_kb_doc_acl_knowledge ON kb_document_acl_rules (knowledge_base_id, knowledge_id);
CREATE INDEX IF NOT EXISTS idx_kb_doc_acl_mode ON kb_document_acl_rules (knowledge_base_id, acl_mode);
CREATE INDEX IF NOT EXISTS idx_kb_doc_acl_tenant ON kb_document_acl_rules (tenant_id);
CREATE INDEX IF NOT EXISTS idx_kb_doc_acl_ext_doc ON kb_document_acl_rules (knowledge_base_id, source_provider, external_doc_id);

ALTER TABLE mcp_services ADD COLUMN IF NOT EXISTS governance_config JSONB NOT NULL DEFAULT '{}'::jsonb;
