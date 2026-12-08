-- 000097_prod_audit_schema_fixes.up.sql (对应 versioned/000193)
-- 同步递增 internal/database/migration_sqlite_versioned_schema_test.go expectedSQLiteMigrationVersion (96 -> 97)。

UPDATE eval_runs
SET status = 'failed',
    error_message = CASE WHEN COALESCE(error_message, '') = '' THEN 'soft-deleted while running' ELSE error_message END,
    finished_at = COALESCE(finished_at, CURRENT_TIMESTAMP)
WHERE status = 'running' AND deleted_at IS NOT NULL;

DROP INDEX IF EXISTS uq_eval_runs_tenant_running;

CREATE UNIQUE INDEX IF NOT EXISTS uq_eval_runs_tenant_running
    ON eval_runs (tenant_id)
    WHERE status = 'running' AND deleted_at IS NULL;
