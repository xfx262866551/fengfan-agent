-- 000092_audit_r2_hardening.up.sql (任务 203 / R2-#12,#15,#17，与 PostgreSQL 000188 对齐)
-- 同步递增 internal/database/migration_sqlite_versioned_schema_test.go expectedSQLiteMigrationVersion (91 -> 92)。

-- 1. R2-#12: 清理潜在重复节点记录并建立 (run_id, node_id) 唯一索引支持原子 Upsert
DELETE FROM workflow_node_executions
WHERE rowid NOT IN (
    SELECT MAX(rowid) FROM workflow_node_executions GROUP BY run_id, node_id
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_workflow_node_exec_run_node
    ON workflow_node_executions (run_id, node_id);

-- 2. R2-#15: 补齐以 session_id / request_id 为前导列的复合索引
CREATE INDEX IF NOT EXISTS idx_agent_trajectories_session_tenant
    ON agent_trajectories (session_id, tenant_id);
CREATE INDEX IF NOT EXISTS idx_agent_trajectories_req_tenant
    ON agent_trajectories (request_id, tenant_id);

CREATE INDEX IF NOT EXISTS idx_workflow_runs_session_tenant
    ON workflow_runs (session_id, tenant_id);
CREATE INDEX IF NOT EXISTS idx_workflow_runs_req_tenant
    ON workflow_runs (request_id, tenant_id);

CREATE INDEX IF NOT EXISTS idx_llm_usage_session_tenant
    ON llm_usage (session_id, tenant_id);
CREATE INDEX IF NOT EXISTS idx_llm_usage_req_tenant
    ON llm_usage (request_id, tenant_id);
