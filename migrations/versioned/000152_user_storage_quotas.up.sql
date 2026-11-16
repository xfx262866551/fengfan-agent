-- 任务36/A36：个人存储额度台账（PRD 7.2-38）。
--
-- 个人库（hierarchy='personal'）的上传按库主记账；部门/企业库继续使用
-- tenants.storage_quota / storage_used，两者互不影响。
--
-- quota_bytes 默认 3 GiB。0 表示禁止继续上传（不是“不限”），这样管理员
-- 降额时不会误把限制变成放开。used_bytes 只随内容写入/删除变化，降额本身
-- 绝不修改它，也不删除任何内容。
CREATE TABLE IF NOT EXISTS user_storage_quotas (
    user_id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL DEFAULT 0,
    quota_bytes BIGINT NOT NULL DEFAULT 3221225472,
    used_bytes BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_user_storage_quotas_tenant
    ON user_storage_quotas(tenant_id);
