-- 000084_supervisor_directives.up.sql (任务181/A92，对应 versioned/000178)
-- 上级交互指令与只追加事件流水。正文不可改、事件不可删——由服务层不提供
-- Update/Delete 保证（见 design D6）。
-- 同步递增 internal/database/migration_sqlite_versioned_schema_test.go
-- expectedSQLiteMigrationVersion (83 -> 84)。

CREATE TABLE IF NOT EXISTS supervisor_directives (
    id                     VARCHAR(36) PRIMARY KEY,
    company_tenant_id      INTEGER NOT NULL,
    sender_user_id         VARCHAR(36) NOT NULL,
    sender_role            VARCHAR(20) NOT NULL,
    target_user_id         VARCHAR(36) NOT NULL,
    target_dept_tenant_id  INTEGER NOT NULL DEFAULT 0,
    directive_type         VARCHAR(24) NOT NULL DEFAULT 'instruct',
    title                  VARCHAR(512) NOT NULL DEFAULT '',
    content                TEXT NOT NULL DEFAULT '',
    related_entity_type    VARCHAR(32) NOT NULL DEFAULT '',
    related_entity_id      VARCHAR(64) NOT NULL DEFAULT '',
    batch_id               VARCHAR(36) NOT NULL DEFAULT '',
    status                 VARCHAR(16) NOT NULL DEFAULT 'sent',
    reply_summary          TEXT NOT NULL DEFAULT '',
    sent_at                DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    delivered_at           DATETIME NULL,
    read_at                DATETIME NULL,
    replied_at             DATETIME NULL,
    completed_at           DATETIME NULL,
    created_at             DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at             DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_supervisor_directives_company_dept_sent
    ON supervisor_directives (company_tenant_id, target_dept_tenant_id, sent_at DESC);
CREATE INDEX IF NOT EXISTS idx_supervisor_directives_target_status
    ON supervisor_directives (target_user_id, status);
CREATE INDEX IF NOT EXISTS idx_supervisor_directives_batch
    ON supervisor_directives (batch_id);

CREATE TABLE IF NOT EXISTS directive_events (
    id             VARCHAR(36) PRIMARY KEY,
    directive_id   VARCHAR(36) NOT NULL,
    actor_user_id  VARCHAR(36) NOT NULL DEFAULT '',
    event_type     VARCHAR(16) NOT NULL,
    channel        VARCHAR(16) NOT NULL DEFAULT 'web_sse',
    note           TEXT NOT NULL DEFAULT '',
    created_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_directive_events_directive_created
    ON directive_events (directive_id, created_at);
