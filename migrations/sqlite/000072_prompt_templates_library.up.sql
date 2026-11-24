-- 任务154（PRD 7.2-61 / 8-51 / A80）：三级提示词模板库 + 部门可配首页场景卡
-- （SQLite 版，对应 versioned/000166）。DDL 与 PG 版同构：列名、默认值、
-- 唯一索引语义一致，类型按 SQLite 习惯取值。
--
-- 注意：新增本迁移后必须同步 internal/database/migration_sqlite_versioned_schema_test.go
-- 的 expectedSQLiteMigrationVersion（本次 71 → 72），否则三条迁移测试齐挂。

CREATE TABLE IF NOT EXISTS prompt_templates_library (
    id                    VARCHAR(36)  PRIMARY KEY,
    tenant_id             BIGINT       NOT NULL,
    scope                 VARCHAR(16)  NOT NULL,
    department_tenant_id  BIGINT,
    owner_user_id         VARCHAR(36),
    title                 VARCHAR(128) NOT NULL,
    group_name            VARCHAR(64),
    body                  TEXT         NOT NULL,
    variables             TEXT         NOT NULL DEFAULT '[]',
    sort_order            INTEGER      NOT NULL DEFAULT 100,
    enabled               BOOLEAN      NOT NULL DEFAULT 1,
    created_by_user_id    VARCHAR(36)  NOT NULL DEFAULT '',
    created_at            DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at            DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at            DATETIME
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_prompt_templates_library_title
    ON prompt_templates_library (
        scope,
        COALESCE(department_tenant_id, 0),
        COALESCE(owner_user_id, ''),
        lower(title)
    )
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_prompt_templates_library_visible
    ON prompt_templates_library (tenant_id, scope, department_tenant_id, sort_order)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_prompt_templates_library_owner
    ON prompt_templates_library (owner_user_id)
    WHERE deleted_at IS NULL AND owner_user_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS workspace_scenario_cards (
    id           VARCHAR(36)  PRIMARY KEY,
    tenant_id    BIGINT       NOT NULL,
    prompt       TEXT         NOT NULL,
    emoji        VARCHAR(32)  NOT NULL DEFAULT '',
    title        VARCHAR(64)  NOT NULL,
    description  VARCHAR(255) NOT NULL DEFAULT '',
    sort_order   INTEGER      NOT NULL DEFAULT 100,
    enabled      BOOLEAN      NOT NULL DEFAULT 1,
    created_by_user_id VARCHAR(36) NOT NULL DEFAULT '',
    created_at   DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at   DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at   DATETIME
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_workspace_scenario_cards_title
    ON workspace_scenario_cards (tenant_id, lower(title))
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_workspace_scenario_cards_tenant
    ON workspace_scenario_cards (tenant_id, sort_order)
    WHERE deleted_at IS NULL;
