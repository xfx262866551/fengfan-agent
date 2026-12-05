-- S3 rollback

DROP INDEX IF EXISTS idx_api_key_usage_tenant_time;
DROP INDEX IF EXISTS idx_api_key_usage_key_time;
DROP TABLE IF EXISTS api_key_usage_records;

ALTER TABLE tenant_api_keys DROP COLUMN IF EXISTS agent_ids;
