-- 000083_wiki_portals.up.sql (任务179/A90，对应 versioned/000177)
-- Wiki 只读知识门户：一个知识库一个门户，slug 全局唯一寻址。
-- token_hash 只存 SHA-256 哈希（明文只在签发时返回一次，绝不回显）。
-- 同步递增 internal/database/migration_sqlite_versioned_schema_test.go
-- expectedSQLiteMigrationVersion (82 -> 83)。

CREATE TABLE IF NOT EXISTS wiki_portals (
    id            VARCHAR(36) PRIMARY KEY,
    kb_id         VARCHAR(36) NOT NULL,
    tenant_id     INTEGER NOT NULL,
    slug          VARCHAR(128) NOT NULL,
    title         VARCHAR(512) NOT NULL DEFAULT '',
    description   TEXT NOT NULL DEFAULT '',
    access_mode   VARCHAR(24) NOT NULL DEFAULT 'department_auth',
    token_hash    VARCHAR(64) NOT NULL DEFAULT '',
    expires_at    DATETIME NULL,
    status        VARCHAR(16) NOT NULL DEFAULT 'published',
    published_by  VARCHAR(64) NOT NULL DEFAULT '',
    created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_wiki_portals_kb_id
    ON wiki_portals (kb_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_wiki_portals_slug
    ON wiki_portals (slug);
CREATE INDEX IF NOT EXISTS idx_wiki_portals_tenant
    ON wiki_portals (tenant_id);
CREATE INDEX IF NOT EXISTS idx_wiki_portals_status
    ON wiki_portals (status);
