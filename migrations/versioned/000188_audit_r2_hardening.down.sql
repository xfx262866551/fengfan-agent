-- 000188_audit_r2_hardening.down.sql

DROP INDEX IF EXISTS idx_llm_usage_req_tenant;
DROP INDEX IF EXISTS idx_llm_usage_session_tenant;
DROP INDEX IF EXISTS idx_workflow_runs_req_tenant;
DROP INDEX IF EXISTS idx_workflow_runs_session_tenant;
DROP INDEX IF EXISTS idx_agent_trajectories_req_tenant;
DROP INDEX IF EXISTS idx_agent_trajectories_session_tenant;
DROP INDEX IF EXISTS uq_workflow_node_exec_run_node;
