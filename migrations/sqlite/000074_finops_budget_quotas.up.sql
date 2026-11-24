-- 任务155（PRD 7.2-61 / 8-51 / A81）：FinOps 月度预算配额与预警去重（SQLite 版，对应 versioned/000168）。
-- 同步递增 internal/database/migration_sqlite_versioned_schema_test.go expectedSQLiteMigrationVersion (73 → 74)。

CREATE TABLE IF NOT EXISTS budget_quotas (
    id                        VARCHAR(36)  PRIMARY KEY,
    root_tenant_id            INTEGER      NOT NULL,
    scope_type                VARCHAR(16)  NOT NULL,
    scope_id                  VARCHAR(64)  NOT NULL,
    department_tenant_id      INTEGER,
    monthly_token_limit       INTEGER      NOT NULL DEFAULT 0,
    monthly_cost_limit_micros INTEGER      NOT NULL DEFAULT 0,
    warn_threshold_percent    INTEGER      NOT NULL DEFAULT 80,
    over_limit_action         VARCHAR(24)  NOT NULL DEFAULT 'warn_only',
    downgrade_pool_id         VARCHAR(36)  NOT NULL DEFAULT '',
    enabled                   INTEGER      NOT NULL DEFAULT 1,
    created_by_user_id        VARCHAR(36)  NOT NULL DEFAULT '',
    updated_by_user_id        VARCHAR(36)  NOT NULL DEFAULT '',
    created_at                DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at                DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at                DATETIME
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_budget_quotas_scope
    ON budget_quotas (root_tenant_id, scope_type, scope_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_budget_quotas_root_dept
    ON budget_quotas (root_tenant_id, department_tenant_id, scope_type)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS budget_alert_events (
    id                VARCHAR(36)  PRIMARY KEY,
    quota_id          VARCHAR(36)  NOT NULL,
    root_tenant_id    INTEGER      NOT NULL,
    scope_type        VARCHAR(16)  NOT NULL,
    scope_id          VARCHAR(64)  NOT NULL,
    month_key         VARCHAR(7)   NOT NULL,
    threshold         INTEGER      NOT NULL,
    used_tokens       INTEGER      NOT NULL DEFAULT 0,
    used_cost_micros  INTEGER      NOT NULL DEFAULT 0,
    limit_tokens      INTEGER      NOT NULL DEFAULT 0,
    limit_cost_micros INTEGER      NOT NULL DEFAULT 0,
    notified_channels VARCHAR(128) NOT NULL DEFAULT '',
    created_at        DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_budget_alert_events_once_per_month
    ON budget_alert_events (scope_type, scope_id, month_key, threshold);

CREATE INDEX IF NOT EXISTS idx_budget_alert_events_root_month
    ON budget_alert_events (root_tenant_id, month_key, created_at);

CREATE INDEX IF NOT EXISTS idx_llm_usage_user_time
    ON llm_usage (tenant_id, user_id, created_at);
