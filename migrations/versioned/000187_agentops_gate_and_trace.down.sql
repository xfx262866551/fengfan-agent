-- 000187_agentops_gate_and_trace.down.sql

DROP INDEX IF EXISTS idx_llm_usage_tenant_req;
DROP INDEX IF EXISTS idx_llm_usage_tenant_session;
DROP INDEX IF EXISTS idx_workflow_runs_tenant_req;
DROP INDEX IF EXISTS idx_workflow_runs_tenant_session;
DROP INDEX IF EXISTS idx_agent_trajectories_tenant_req;
DROP INDEX IF EXISTS idx_agent_trajectories_tenant_session;
DROP INDEX IF EXISTS idx_eval_deep_runs_workflow_ver;
DROP INDEX IF EXISTS idx_eval_deep_runs_agent_ver;

ALTER TABLE llm_usage
    DROP COLUMN IF EXISTS request_id;

ALTER TABLE workflow_runs
    DROP COLUMN IF EXISTS request_id,
    DROP COLUMN IF EXISTS session_id;

ALTER TABLE agent_trajectories
    DROP COLUMN IF EXISTS request_id;

ALTER TABLE eval_deep_runs
    DROP COLUMN IF EXISTS workflow_version,
    DROP COLUMN IF EXISTS workflow_id,
    DROP COLUMN IF EXISTS prompt_version,
    DROP COLUMN IF EXISTS agent_id;
