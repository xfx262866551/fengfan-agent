-- 000090_s1_s4_audit_remediation.down.sql

DROP INDEX IF EXISTS uq_eval_runs_tenant_running;
DROP INDEX IF EXISTS uq_eval_deep_runs_tenant_running;
DROP INDEX IF EXISTS idx_api_key_usage_request_id;
ALTER TABLE api_key_usage_records DROP COLUMN is_estimated;
ALTER TABLE api_key_usage_records DROP COLUMN request_id;
ALTER TABLE api_key_usage_records DROP COLUMN session_id;
DROP INDEX IF EXISTS idx_tenant_api_keys_created_by;
ALTER TABLE tenant_api_keys DROP COLUMN created_by;
ALTER TABLE workflow_runs DROP COLUMN graph_snapshot;
ALTER TABLE workflow_definitions DROP COLUMN published_by;
