-- kb_access_requests_test_schema.sql
-- 镜像 migrations/versioned/000137_enterprise_kb_access.up.sql 的 SQLite 兼容形态
-- （JSONB/BIGINT → INTEGER/TEXT 经 GORM 往返等价；仅测试夹具，零用户输入）
CREATE TABLE IF NOT EXISTS kb_access_requests (
    id                VARCHAR(36) PRIMARY KEY,
    knowledge_base_id VARCHAR(36) NOT NULL,
    organization_id   VARCHAR(36) NOT NULL,
    requester_user_id VARCHAR(36) NOT NULL,
    tenant_id         INTEGER NOT NULL,
    permission        VARCHAR(32) NOT NULL DEFAULT 'viewer',
    status            VARCHAR(32) NOT NULL DEFAULT 'pending',
    reason            TEXT,
    reviewed_by       VARCHAR(36),
    reviewed_at       DATETIME,
    review_message    TEXT,
    expires_at        DATETIME,
    created_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_kar_kb ON kb_access_requests(knowledge_base_id);
CREATE INDEX IF NOT EXISTS idx_kar_status ON kb_access_requests(status);
