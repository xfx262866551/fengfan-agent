-- Migration: 000053_enterprise_platform
-- Description: 企业平台基础表（SQLite 版，对应 versioned/000137、000142-000145）：
--   外部身份/组织、KB 层级分级、跨库审批、LLM 计量、无答案登记、
--   企业设置单行、会话级临时文件、用户记忆条目。
-- SQLite 方言：无 uuid_generate_v4（应用层生成）、DATETIME、无 COMMENT。

-- 1) 外部身份映射（钉钉/飞书/企微 → 内部用户）
CREATE TABLE IF NOT EXISTS external_identities (
    id VARCHAR(36) PRIMARY KEY,
    user_id VARCHAR(36) NOT NULL,
    source VARCHAR(32) NOT NULL,
    external_user_id VARCHAR(128) NOT NULL,
    external_union_id VARCHAR(128),
    org_node_external_id VARCHAR(128),
    synced_at DATETIME,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at DATETIME
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_external_identities_source_external
    ON external_identities(source, external_user_id) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS uq_external_identities_user_source
    ON external_identities(user_id, source) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_external_identities_user_id ON external_identities(user_id);
CREATE INDEX IF NOT EXISTS idx_external_identities_org_node ON external_identities(org_node_external_id);

-- 2) 外部组织节点（部门 → 子租户）
CREATE TABLE IF NOT EXISTS external_org_nodes (
    id VARCHAR(36) PRIMARY KEY,
    source VARCHAR(32) NOT NULL,
    external_dept_id VARCHAR(128) NOT NULL,
    parent_external_dept_id VARCHAR(128),
    name VARCHAR(255) NOT NULL DEFAULT '',
    tenant_id BIGINT,
    is_root BOOLEAN NOT NULL DEFAULT 0,
    synced_at DATETIME,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_external_org_nodes_source_dept
    ON external_org_nodes(source, external_dept_id);
CREATE INDEX IF NOT EXISTS idx_external_org_nodes_tenant ON external_org_nodes(tenant_id);

-- 3) KB 层级与数据分级
ALTER TABLE knowledge_bases ADD COLUMN hierarchy VARCHAR(16) NOT NULL DEFAULT 'department';
ALTER TABLE knowledge_bases ADD COLUMN data_level VARCHAR(16) NOT NULL DEFAULT 'normal';
CREATE INDEX IF NOT EXISTS idx_knowledge_bases_hierarchy ON knowledge_bases(hierarchy);
CREATE INDEX IF NOT EXISTS idx_knowledge_bases_data_level ON knowledge_bases(data_level);

-- 4) 跨库读取审批
CREATE TABLE IF NOT EXISTS kb_access_requests (
    id VARCHAR(36) PRIMARY KEY,
    knowledge_base_id VARCHAR(36) NOT NULL REFERENCES knowledge_bases(id) ON DELETE CASCADE,
    requester_user_id VARCHAR(36) NOT NULL,
    requester_tenant_id BIGINT NOT NULL,
    owner_tenant_id BIGINT NOT NULL,
    permission VARCHAR(32) NOT NULL DEFAULT 'viewer',
    status VARCHAR(32) NOT NULL DEFAULT 'pending',
    reason TEXT,
    reviewed_by VARCHAR(36),
    reviewed_at DATETIME,
    review_message TEXT,
    expires_at DATETIME,
    remind_24h_sent_at DATETIME,
    escalate_72h_sent_at DATETIME,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_kb_access_requests_pending
    ON kb_access_requests(knowledge_base_id, requester_user_id, requester_tenant_id) WHERE status = 'pending';
CREATE INDEX IF NOT EXISTS idx_kb_access_requests_kb ON kb_access_requests(knowledge_base_id);
CREATE INDEX IF NOT EXISTS idx_kb_access_requests_status ON kb_access_requests(status);
CREATE INDEX IF NOT EXISTS idx_kb_access_requests_requester ON kb_access_requests(requester_user_id);
CREATE INDEX IF NOT EXISTS idx_kb_access_requests_owner_tenant ON kb_access_requests(owner_tenant_id, status);
CREATE INDEX IF NOT EXISTS idx_kar_pending_created
    ON kb_access_requests(status, created_at) WHERE status = 'pending';

-- 5) LLM 调用计量
CREATE TABLE IF NOT EXISTS llm_usage (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    user_id VARCHAR(36),
    provider VARCHAR(64) NOT NULL,
    model VARCHAR(128),
    input_tokens BIGINT NOT NULL DEFAULT 0,
    output_tokens BIGINT NOT NULL DEFAULT 0,
    cache_read_tokens BIGINT NOT NULL DEFAULT 0,
    cache_creation_tokens BIGINT NOT NULL DEFAULT 0,
    web_search_requests INTEGER NOT NULL DEFAULT 0,
    web_fetch_requests INTEGER NOT NULL DEFAULT 0,
    scene VARCHAR(64),
    session_id VARCHAR(64),
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_llm_usage_tenant_time ON llm_usage(tenant_id, created_at);
CREATE INDEX IF NOT EXISTS idx_llm_usage_user ON llm_usage(user_id);

-- 6) 企业设置（单行）
CREATE TABLE IF NOT EXISTS enterprise_platform_settings (
    id INTEGER PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    enterprise_agreement_signed BOOLEAN NOT NULL DEFAULT 0,
    updated_by VARCHAR(36) DEFAULT '',
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
INSERT INTO enterprise_platform_settings (id) VALUES (1) ON CONFLICT DO NOTHING;

-- 7) 无答案登记
CREATE TABLE IF NOT EXISTS no_answer_records (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    question TEXT NOT NULL,
    session_id VARCHAR(64) DEFAULT '',
    channel VARCHAR(32) DEFAULT 'web',
    reason VARCHAR(32) NOT NULL DEFAULT 'no_results',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_no_answer_tenant_time ON no_answer_records(tenant_id, created_at);
CREATE INDEX IF NOT EXISTS idx_no_answer_user ON no_answer_records(user_id);

-- 8) 会话级临时文件（不入知识库索引）
CREATE TABLE IF NOT EXISTS ephemeral_session_files (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    session_id VARCHAR(64) NOT NULL,
    file_name VARCHAR(512) NOT NULL DEFAULT '',
    content_text TEXT NOT NULL DEFAULT '',
    file_size_bytes BIGINT NOT NULL DEFAULT 0,
    parse_status VARCHAR(32) NOT NULL DEFAULT 'pending',
    expires_at DATETIME NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_ephemeral_files_session ON ephemeral_session_files(session_id);
CREATE INDEX IF NOT EXISTS idx_ephemeral_files_expires ON ephemeral_session_files(expires_at);

-- 9) 用户记忆条目（冲突仲裁）
CREATE TABLE IF NOT EXISTS user_memory_entries (
    id VARCHAR(36) PRIMARY KEY,
    user_id VARCHAR(36) NOT NULL,
    key VARCHAR(128) NOT NULL,
    value TEXT NOT NULL,
    source VARCHAR(32) NOT NULL DEFAULT 'conversation',
    confirmed BOOLEAN NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at DATETIME
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_user_memory_user_key
    ON user_memory_entries(user_id, key) WHERE deleted_at IS NULL;