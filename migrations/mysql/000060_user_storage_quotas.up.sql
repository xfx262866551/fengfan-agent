-- 任务36/A36：个人存储额度台账（MySQL 版，对应 sqlite/000060 与 versioned/000152）。
--
-- 注意：截至本迁移，DB_DRIVER=mysql 尚未接线（见 migrations/mysql/README.md），
-- 本文件不会被 initDatabase() 执行；保留它是为了让 MySQL schema 与 SQLite/
-- PostgreSQL 演进保持一致，接线时可直接纳入增量序列。
--
-- quota_bytes 默认 3 GiB；0 = 禁止继续上传（不是不限）；降额不删内容。
CREATE TABLE IF NOT EXISTS user_storage_quotas (
    user_id VARCHAR(36) NOT NULL,
    tenant_id BIGINT NOT NULL DEFAULT 0,
    quota_bytes BIGINT NOT NULL DEFAULT 3221225472,
    used_bytes BIGINT NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL,
    updated_at DATETIME NOT NULL,
    PRIMARY KEY (user_id),
    KEY idx_user_storage_quotas_tenant (tenant_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
