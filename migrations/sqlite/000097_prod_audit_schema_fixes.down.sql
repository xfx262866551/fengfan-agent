-- 000097_prod_audit_schema_fixes.down.sql
DROP INDEX IF EXISTS uq_eval_runs_tenant_running;

CREATE UNIQUE INDEX IF NOT EXISTS uq_eval_runs_tenant_running
    ON eval_runs (tenant_id)
    WHERE status = 'running';
