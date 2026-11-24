-- 任务155（PRD 7.2-61 / 8-51 / A81）：FinOps 月度预算配额与预警去重。
--
-- 三层配额（company / department / user）：
--   - 支持月度 Token 上限（monthly_token_limit）与微元金额上限（monthly_cost_limit_micros），
--     0 表示该维度不限，两项至少配置一项 > 0；
--   - 达 80%（warn_threshold_percent）时向 budget_alert_events 原子写入一次性告警记录，
--     依赖 uq_budget_alert_events_once_per_month 防止同月同档重复刷屏；
--   - 达 100% 时按 over_limit_action 执行：warn_only / downgrade_pool / block。

CREATE TABLE IF NOT EXISTS budget_quotas (
    id                        VARCHAR(36)  PRIMARY KEY,
    root_tenant_id            BIGINT       NOT NULL,
    -- company / department / user
    scope_type                VARCHAR(16)  NOT NULL,
    -- company=root_tenant_id 字符串，department=dept_tenant_id 字符串，user=user_id
    scope_id                  VARCHAR(64)  NOT NULL,
    -- department 作用域为该部门 ID；user 作用域为所属部门 ID；company 为 NULL
    department_tenant_id      BIGINT,
    monthly_token_limit       BIGINT       NOT NULL DEFAULT 0,
    monthly_cost_limit_micros BIGINT       NOT NULL DEFAULT 0,
    warn_threshold_percent    INT          NOT NULL DEFAULT 80,
    -- warn_only / downgrade_pool / block
    over_limit_action         VARCHAR(24)  NOT NULL DEFAULT 'warn_only',
    downgrade_pool_id         VARCHAR(36)  NOT NULL DEFAULT '',
    enabled                   BOOLEAN      NOT NULL DEFAULT TRUE,
    created_by_user_id        VARCHAR(36)  NOT NULL DEFAULT '',
    updated_by_user_id        VARCHAR(36)  NOT NULL DEFAULT '',
    created_at                TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at                TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    deleted_at                TIMESTAMPTZ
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
    root_tenant_id    BIGINT       NOT NULL,
    scope_type        VARCHAR(16)  NOT NULL,
    scope_id          VARCHAR(64)  NOT NULL,
    -- YYYY-MM
    month_key         VARCHAR(7)   NOT NULL,
    threshold         INT          NOT NULL,
    used_tokens       BIGINT       NOT NULL DEFAULT 0,
    used_cost_micros  BIGINT       NOT NULL DEFAULT 0,
    limit_tokens      BIGINT       NOT NULL DEFAULT 0,
    limit_cost_micros BIGINT       NOT NULL DEFAULT 0,
    notified_channels VARCHAR(128) NOT NULL DEFAULT '',
    created_at        TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_budget_alert_events_once_per_month
    ON budget_alert_events (scope_type, scope_id, month_key, threshold);

CREATE INDEX IF NOT EXISTS idx_budget_alert_events_root_month
    ON budget_alert_events (root_tenant_id, month_key, created_at);

-- 幂等兜底：确保月度员工聚合走复合索引。
CREATE INDEX IF NOT EXISTS idx_llm_usage_user_time
    ON llm_usage (tenant_id, user_id, created_at);
