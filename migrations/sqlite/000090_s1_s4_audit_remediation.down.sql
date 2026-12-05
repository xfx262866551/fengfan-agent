-- 000090_s1_s4_audit_remediation.down.sql

DROP INDEX IF EXISTS uq_eval_runs_tenant_running;
DROP INDEX IF EXISTS uq_eval_deep_runs_tenant_running;
DROP INDEX IF EXISTS idx_api_key_usage_request_id;
DROP INDEX IF EXISTS idx_tenant_api_keys_created_by;
