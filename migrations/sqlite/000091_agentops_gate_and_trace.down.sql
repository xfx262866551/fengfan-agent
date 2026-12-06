-- 000091_agentops_gate_and_trace.down.sql

DROP INDEX IF EXISTS idx_llm_usage_tenant_req;
DROP INDEX IF EXISTS idx_llm_usage_tenant_session;
ALTER TABLE llm_usage DROP COLUMN request_id;

DROP INDEX IF EXISTS idx_workflow_runs_tenant_req;
DROP INDEX IF EXISTS idx_workflow_runs_tenant_session;
ALTER TABLE workflow_runs DROP COLUMN request_id;
ALTER TABLE workflow_runs DROP COLUMN session_id;

DROP INDEX IF EXISTS idx_agent_trajectories_tenant_req;
DROP INDEX IF EXISTS idx_agent_trajectories_tenant_session;
ALTER TABLE agent_trajectories DROP COLUMN request_id;

DROP INDEX IF EXISTS idx_eval_deep_runs_workflow_ver;
DROP INDEX IF EXISTS idx_eval_deep_runs_agent_ver;
ALTER TABLE eval_deep_runs DROP COLUMN workflow_version;
ALTER TABLE eval_deep_runs DROP COLUMN workflow_id;
ALTER TABLE eval_deep_runs DROP COLUMN prompt_version;
ALTER TABLE eval_deep_runs DROP COLUMN agent_id;
