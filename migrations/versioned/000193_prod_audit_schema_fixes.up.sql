-- 000193_prod_audit_schema_fixes.up.sql
-- 1. Drop legacy per-user pending unique index on organization_join_requests left behind by 000012
--    after 000045 migrated org membership from per-user to per-tenant (uq_org_join_requests_pending_per_tenant).
-- 2. Recreate uq_eval_runs_tenant_running with `AND deleted_at IS NULL` so soft-deleted running
--    eval rows can never permanently wedge a tenant with 409 ErrEvalRunAlreadyRunning.

DROP INDEX IF EXISTS idx_org_join_requests_org_user_pending;

UPDATE eval_runs
SET status = 'failed',
    error_message = COALESCE(NULLIF(error_message, ''), 'soft-deleted while running'),
    finished_at = COALESCE(finished_at, NOW())
WHERE status = 'running' AND deleted_at IS NOT NULL;

DROP INDEX IF EXISTS uq_eval_runs_tenant_running;

CREATE UNIQUE INDEX IF NOT EXISTS uq_eval_runs_tenant_running
    ON eval_runs (tenant_id)
    WHERE status = 'running' AND deleted_at IS NULL;
