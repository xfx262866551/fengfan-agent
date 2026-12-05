-- 000091_agentops_gate_and_trace.up.sql (阶段 10 任务 200-201，与 PostgreSQL 000187 对齐)
-- 同步递增 internal/database/migration_sqlite_versioned_schema_test.go expectedSQLiteMigrationVersion (90 -> 91)。

-- 1. 任务 200 (A107): eval_deep_runs 绑定发布目标
ALTER TABLE eval_deep_runs ADD COLUMN agent_id VARCHAR(64) NOT NULL DEFAULT '';
ALTER TABLE eval_deep_runs ADD COLUMN prompt_version INTEGER NOT NULL DEFAULT 0;
ALTER TABLE eval_deep_runs ADD COLUMN workflow_id VARCHAR(64) NOT NULL DEFAULT '';
ALTER TABLE eval_deep_runs ADD COLUMN workflow_version INTEGER NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS idx_eval_deep_runs_agent_ver
    ON eval_deep_runs (tenant_id, agent_id, prompt_version, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_eval_deep_runs_workflow_ver
    ON eval_deep_runs (tenant_id, workflow_id, workflow_version, created_at DESC);

-- 2. 任务 201 (A108): agent_trajectories 补齐 request_id 与索引
ALTER TABLE agent_trajectories ADD COLUMN request_id VARCHAR(64) NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_agent_trajectories_tenant_session
    ON agent_trajectories (tenant_id, session_id);
CREATE INDEX IF NOT EXISTS idx_agent_trajectories_tenant_req
    ON agent_trajectories (tenant_id, request_id);

-- 3. 任务 201 (A108): workflow_runs 补齐 session_id / request_id 与索引
ALTER TABLE workflow_runs ADD COLUMN session_id VARCHAR(64) NOT NULL DEFAULT '';
ALTER TABLE workflow_runs ADD COLUMN request_id VARCHAR(64) NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_workflow_runs_tenant_session
    ON workflow_runs (tenant_id, session_id);
CREATE INDEX IF NOT EXISTS idx_workflow_runs_tenant_req
    ON workflow_runs (tenant_id, request_id);

-- 4. 任务 201 (A108): llm_usage 补齐 request_id 与索引
ALTER TABLE llm_usage ADD COLUMN request_id VARCHAR(64) NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_llm_usage_tenant_session
    ON llm_usage (tenant_id, session_id);
CREATE INDEX IF NOT EXISTS idx_llm_usage_tenant_req
    ON llm_usage (tenant_id, request_id);
