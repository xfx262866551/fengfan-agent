-- 000184_agent_workflows.up.sql (S1 可视化 Agent 工作流编排器，对应 sqlite/000087)

CREATE TABLE IF NOT EXISTS workflow_definitions (
    id              VARCHAR(36) PRIMARY KEY,
    tenant_id       BIGINT NOT NULL,
    name            VARCHAR(200) NOT NULL,
    description     TEXT NOT NULL DEFAULT '',
    graph_json      JSONB NOT NULL DEFAULT '{"nodes":[],"edges":[]}'::jsonb,
    trigger_type    VARCHAR(32) NOT NULL DEFAULT 'manual',
    trigger_config  JSONB NOT NULL DEFAULT '{}'::jsonb,
    webhook_secret  VARCHAR(128) NOT NULL DEFAULT '',
    version         INT NOT NULL DEFAULT 1,
    is_published    BOOLEAN NOT NULL DEFAULT FALSE,
    created_by      VARCHAR(36) NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at      TIMESTAMPTZ NULL
);

CREATE INDEX IF NOT EXISTS idx_workflow_definitions_tenant_active
    ON workflow_definitions (tenant_id, deleted_at, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_workflow_definitions_published_trigger
    ON workflow_definitions (is_published, trigger_type)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS workflow_runs (
    id                VARCHAR(36) PRIMARY KEY,
    workflow_id       VARCHAR(36) NOT NULL REFERENCES workflow_definitions(id),
    workflow_version  INT NOT NULL DEFAULT 1,
    tenant_id         BIGINT NOT NULL,
    trigger_type      VARCHAR(32) NOT NULL DEFAULT 'manual',
    status            VARCHAR(32) NOT NULL DEFAULT 'pending',
    input_json        JSONB NOT NULL DEFAULT '{}'::jsonb,
    output_json       JSONB NOT NULL DEFAULT '{}'::jsonb,
    variables_json    JSONB NOT NULL DEFAULT '{}'::jsonb,
    error_message     TEXT NOT NULL DEFAULT '',
    started_at        TIMESTAMPTZ NULL,
    completed_at      TIMESTAMPTZ NULL,
    created_by        VARCHAR(36) NOT NULL DEFAULT '',
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_workflow_runs_tenant_workflow
    ON workflow_runs (tenant_id, workflow_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_workflow_runs_tenant_status
    ON workflow_runs (tenant_id, status, created_at DESC);

CREATE TABLE IF NOT EXISTS workflow_node_executions (
    id                VARCHAR(36) PRIMARY KEY,
    run_id            VARCHAR(36) NOT NULL REFERENCES workflow_runs(id) ON DELETE CASCADE,
    tenant_id         BIGINT NOT NULL,
    node_id           VARCHAR(100) NOT NULL,
    node_type         VARCHAR(32) NOT NULL,
    node_label        VARCHAR(200) NOT NULL DEFAULT '',
    status            VARCHAR(32) NOT NULL DEFAULT 'pending',
    attempt           INT NOT NULL DEFAULT 1,
    input_json        JSONB NOT NULL DEFAULT '{}'::jsonb,
    output_json       JSONB NOT NULL DEFAULT '{}'::jsonb,
    error_message     TEXT NOT NULL DEFAULT '',
    approval_status   VARCHAR(32) NOT NULL DEFAULT '',
    approved_by       VARCHAR(36) NOT NULL DEFAULT '',
    approval_comment  TEXT NOT NULL DEFAULT '',
    started_at        TIMESTAMPTZ NULL,
    completed_at      TIMESTAMPTZ NULL,
    duration_ms       BIGINT NOT NULL DEFAULT 0,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_workflow_node_exec_run_node
    ON workflow_node_executions (run_id, node_id);
CREATE INDEX IF NOT EXISTS idx_workflow_node_exec_tenant_status
    ON workflow_node_executions (tenant_id, status);
