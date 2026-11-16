-- Migration: 000060_user_storage_quotas
-- Description: 个人存储额度台账（SQLite 版，对应 versioned/000152）
-- quota_bytes 默认 3 GiB；0 = 禁止继续上传（不是不限）；降额不删内容。
CREATE TABLE IF NOT EXISTS user_storage_quotas (
    user_id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL DEFAULT 0,
    quota_bytes BIGINT NOT NULL DEFAULT 3221225472,
    used_bytes BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_user_storage_quotas_tenant
    ON user_storage_quotas(tenant_id);
