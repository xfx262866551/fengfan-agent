-- 000091_agentops_gate_and_trace.down.sql

DROP INDEX IF EXISTS idx_llm_usage_tenant_req;
DROP INDEX IF EXISTS idx_llm_usage_tenant_session;
DROP INDEX IF EXISTS idx_workflow_runs_tenant_req;
DROP INDEX IF EXISTS idx_workflow_runs_tenant_session;
DROP INDEX IF EXISTS idx_agent_trajectories_tenant_req;
DROP INDEX IF EXISTS idx_agent_trajectories_tenant_session;
DROP INDEX IF EXISTS idx_eval_deep_runs_workflow_ver;
DROP INDEX IF EXISTS idx_eval_deep_runs_agent_ver;
