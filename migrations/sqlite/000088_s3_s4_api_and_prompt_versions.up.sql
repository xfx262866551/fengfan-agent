-- 000088_s3_s4_api_and_prompt_versions.up.sql (S3 + S4，对应 versioned/000182 + 000183)
-- 同步递增 internal/database/migration_sqlite_versioned_schema_test.go
-- expectedSQLiteMigrationVersion (87 -> 88)。

-- S3: tenant_api_keys 增加 agent_ids 白名单列
ALTER TABLE tenant_api_keys ADD COLUMN agent_ids TEXT NOT NULL DEFAULT '[]';

-- S3: 按 Key 聚合的 API 调用用量记录表
CREATE TABLE IF NOT EXISTS api_key_usage_records (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    api_key_id    INTEGER NOT NULL,
    tenant_id     INTEGER NOT NULL,
    agent_id      VARCHAR(36) NOT NULL DEFAULT '',
    input_tokens  INTEGER NOT NULL DEFAULT 0,
    output_tokens INTEGER NOT NULL DEFAULT 0,
    total_tokens  INTEGER NOT NULL DEFAULT 0,
    duration_ms   INTEGER NOT NULL DEFAULT 0,
    status        VARCHAR(16) NOT NULL DEFAULT 'ok',
    error_message TEXT DEFAULT '',
    created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_api_key_usage_key_time
    ON api_key_usage_records (api_key_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_api_key_usage_tenant_time
    ON api_key_usage_records (tenant_id, created_at DESC);

-- S4: 不可变 Prompt 版本记录表
CREATE TABLE IF NOT EXISTS agent_prompt_versions (
    id             VARCHAR(36) PRIMARY KEY,
    agent_id       VARCHAR(36) NOT NULL,
    tenant_id      INTEGER NOT NULL,
    version_number INTEGER NOT NULL,
    content        TEXT NOT NULL,
    description    VARCHAR(500) DEFAULT '',
    created_by     VARCHAR(36) NOT NULL DEFAULT '',
    created_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (agent_id, version_number)
);

CREATE INDEX IF NOT EXISTS idx_agent_prompt_versions_agent
    ON agent_prompt_versions (agent_id, version_number DESC);

-- S4: custom_agents 活跃版本指针与 A/B 测试配置列
ALTER TABLE custom_agents ADD COLUMN active_prompt_version INTEGER NULL;
ALTER TABLE custom_agents ADD COLUMN ab_test_config TEXT NULL;
