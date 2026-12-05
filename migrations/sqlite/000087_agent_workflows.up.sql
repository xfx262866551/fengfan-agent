-- 000087_agent_workflows.up.sql (S1 可视化 Agent 工作流编排器，对应 versioned/000184)
-- 同步递增 internal/database/migration_sqlite_versioned_schema_test.go
-- expectedSQLiteMigrationVersion (86 -> 87)。

CREATE TABLE IF NOT EXISTS workflow_definitions (
    id              VARCHAR(36) PRIMARY KEY,
    tenant_id       INTEGER NOT NULL,
    name            VARCHAR(200) NOT NULL,
    description     TEXT NOT NULL DEFAULT '',
    graph_json      TEXT NOT NULL DEFAULT '{"nodes":[],"edges":[]}',
    trigger_type    VARCHAR(32) NOT NULL DEFAULT 'manual',
    trigger_config  TEXT NOT NULL DEFAULT '{}',
    webhook_secret  VARCHAR(128) NOT NULL DEFAULT '',
    version         INTEGER NOT NULL DEFAULT 1,
    is_published    INTEGER NOT NULL DEFAULT 0,
    created_by      VARCHAR(36) NOT NULL DEFAULT '',
    created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at      DATETIME NULL
);

CREATE INDEX IF NOT EXISTS idx_workflow_definitions_tenant_active
    ON workflow_definitions (tenant_id, deleted_at, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_workflow_definitions_published_trigger
    ON workflow_definitions (is_published, trigger_type);

CREATE TABLE IF NOT EXISTS workflow_runs (
    id                VARCHAR(36) PRIMARY KEY,
    workflow_id       VARCHAR(36) NOT NULL,
    workflow_version  INTEGER NOT NULL DEFAULT 1,
    tenant_id         INTEGER NOT NULL,
    trigger_type      VARCHAR(32) NOT NULL DEFAULT 'manual',
    status            VARCHAR(32) NOT NULL DEFAULT 'pending',
    input_json        TEXT NOT NULL DEFAULT '{}',
    output_json       TEXT NOT NULL DEFAULT '{}',
    variables_json    TEXT NOT NULL DEFAULT '{}',
    error_message     TEXT NOT NULL DEFAULT '',
    started_at        DATETIME NULL,
    completed_at      DATETIME NULL,
    created_by        VARCHAR(36) NOT NULL DEFAULT '',
    created_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_workflow_runs_tenant_workflow
    ON workflow_runs (tenant_id, workflow_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_workflow_runs_tenant_status
    ON workflow_runs (tenant_id, status, created_at DESC);

CREATE TABLE IF NOT EXISTS workflow_node_executions (
    id                VARCHAR(36) PRIMARY KEY,
    run_id            VARCHAR(36) NOT NULL,
    tenant_id         INTEGER NOT NULL,
    node_id           VARCHAR(100) NOT NULL,
    node_type         VARCHAR(32) NOT NULL,
    node_label        VARCHAR(200) NOT NULL DEFAULT '',
    status            VARCHAR(32) NOT NULL DEFAULT 'pending',
    attempt           INTEGER NOT NULL DEFAULT 1,
    input_json        TEXT NOT NULL DEFAULT '{}',
    output_json       TEXT NOT NULL DEFAULT '{}',
    error_message     TEXT NOT NULL DEFAULT '',
    approval_status   VARCHAR(32) NOT NULL DEFAULT '',
    approved_by       VARCHAR(36) NOT NULL DEFAULT '',
    approval_comment  TEXT NOT NULL DEFAULT '',
    started_at        DATETIME NULL,
    completed_at      DATETIME NULL,
    duration_ms       INTEGER NOT NULL DEFAULT 0,
    created_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_workflow_node_exec_run_node
    ON workflow_node_executions (run_id, node_id);
CREATE INDEX IF NOT EXISTS idx_workflow_node_exec_tenant_status
    ON workflow_node_executions (tenant_id, status);
