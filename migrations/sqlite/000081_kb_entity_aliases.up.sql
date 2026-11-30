-- 000081_kb_entity_aliases.up.sql (任务176/A87，对应 versioned/000175)
-- 企业实体别名归一词表：不引入 JitKnow 独立实例，原生落在风帆检索链路。
-- 读端仅加载 SearchTargets 交集内词条，写端复用层级写门 CheckWritableForKB。
-- 同步递增 internal/database/migration_sqlite_versioned_schema_test.go
-- expectedSQLiteMigrationVersion (80 -> 81)。
CREATE TABLE IF NOT EXISTS kb_entity_aliases (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id INTEGER NOT NULL,
    kb_id VARCHAR(36) NOT NULL DEFAULT '',
    scope_type VARCHAR(16) NOT NULL,
    canonical_name VARCHAR(128) NOT NULL,
    alias_name VARCHAR(128) NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT 1,
    created_by VARCHAR(36) NOT NULL DEFAULT '',
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    deleted_at DATETIME
);

-- 同一作用域内同一别名只允许绑定一个标准实体（软删后可复用）。
CREATE UNIQUE INDEX IF NOT EXISTS uq_kb_entity_aliases_scope_alias
    ON kb_entity_aliases (tenant_id, kb_id, alias_name)
    WHERE deleted_at IS NULL;

-- 检索期按 kb_id 集合 + 租户批量取生效词条。
CREATE INDEX IF NOT EXISTS idx_kb_entity_aliases_tenant_enabled
    ON kb_entity_aliases (tenant_id, enabled);

CREATE INDEX IF NOT EXISTS idx_kb_entity_aliases_kb_enabled
    ON kb_entity_aliases (kb_id, enabled);

-- 反查标准实体下的全部别名。
CREATE INDEX IF NOT EXISTS idx_kb_entity_aliases_canonical
    ON kb_entity_aliases (tenant_id, canonical_name);
