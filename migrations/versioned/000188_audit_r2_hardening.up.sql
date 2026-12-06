-- 000188_audit_r2_hardening.up.sql (任务 203 / R2-#12,#15,#17，与 SQLite 000092 对齐)

-- 1. R2-#17: 对齐 agent_prompt_versions.agent_id / created_by 列宽至 VARCHAR(64)
ALTER TABLE agent_prompt_versions
    ALTER COLUMN agent_id TYPE VARCHAR(64),
    ALTER COLUMN created_by TYPE VARCHAR(64);

-- 2. R2-#12: 清理潜在重复节点记录并建立 (run_id, node_id) 唯一索引支持原子 Upsert
DELETE FROM workflow_node_executions a
USING workflow_node_executions b
WHERE a.run_id = b.run_id
  AND a.node_id = b.node_id
  AND a.ctid < b.ctid;

CREATE UNIQUE INDEX IF NOT EXISTS uq_workflow_node_exec_run_node
    ON workflow_node_executions (run_id, node_id);

-- 3. R2-#15: 为跨租户/跨部门轨迹归属探针补齐以 session_id / request_id 为前导列的复合索引，避免 NOT IN 全表扫描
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
