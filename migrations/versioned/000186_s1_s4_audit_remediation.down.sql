-- 000186_s1_s4_audit_remediation.down.sql

DROP INDEX IF EXISTS uq_eval_runs_tenant_running;
DROP INDEX IF EXISTS uq_eval_deep_runs_tenant_running;
DROP INDEX IF EXISTS idx_api_key_usage_request_id;
DROP INDEX IF EXISTS idx_tenant_api_keys_created_by;

ALTER TABLE api_key_usage_records
    DROP COLUMN IF EXISTS is_estimated,
    DROP COLUMN IF EXISTS request_id,
    DROP COLUMN IF EXISTS session_id;

ALTER TABLE tenant_api_keys
    DROP COLUMN IF EXISTS created_by;

ALTER TABLE workflow_runs
    DROP COLUMN IF EXISTS graph_snapshot;

ALTER TABLE workflow_definitions
    DROP COLUMN IF EXISTS published_by;
