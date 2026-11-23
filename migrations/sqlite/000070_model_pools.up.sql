-- 任务148（PRD 7.2-59 / 8-49 / A74）：同类型多供应商容灾模型池（SQLite 版，
-- 对应 versioned/000164）。DDL 与 PG 版保持同构：列名、默认值、唯一索引的
-- 语义一致，只是类型按 SQLite 习惯取值。
--
-- 注意：新增本迁移后必须同步 internal/database/migration_sqlite_versioned_schema_test.go
-- 的 expectedSQLiteMigrationVersion（本次 69 → 70），否则三条迁移测试齐挂。

CREATE TABLE IF NOT EXISTS model_pools (
    id                VARCHAR(36) PRIMARY KEY,
    tenant_id         BIGINT       NOT NULL,
    name              VARCHAR(128) NOT NULL,
    model_type        VARCHAR(24)  NOT NULL,
    is_default        BOOLEAN      NOT NULL DEFAULT 0,
    default_for       VARCHAR(64),
    strategy          VARCHAR(32)  NOT NULL DEFAULT 'priority_weighted',
    failure_threshold INTEGER      NOT NULL DEFAULT 2,
    cooldown_seconds  INTEGER      NOT NULL DEFAULT 60,
    enabled           BOOLEAN      NOT NULL DEFAULT 1,
    created_at        DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at        DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at        DATETIME
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_model_pools_name
    ON model_pools (tenant_id, model_type, lower(name))
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_model_pools_default
    ON model_pools (tenant_id, model_type, is_default)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS model_pool_members (
    id         VARCHAR(36) PRIMARY KEY,
    pool_id    VARCHAR(36) NOT NULL,
    model_id   VARCHAR(64) NOT NULL,
    priority   INTEGER     NOT NULL DEFAULT 10,
    weight     INTEGER     NOT NULL DEFAULT 1,
    enabled    BOOLEAN     NOT NULL DEFAULT 1,
    created_at DATETIME    NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME    NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at DATETIME
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_model_pool_members_model
    ON model_pool_members (pool_id, model_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_model_pool_members_pool
    ON model_pool_members (pool_id, priority DESC, weight DESC)
    WHERE deleted_at IS NULL;
