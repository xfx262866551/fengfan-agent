-- 000088_s3_s4_api_and_prompt_versions.down.sql

ALTER TABLE custom_agents DROP COLUMN ab_test_config;
ALTER TABLE custom_agents DROP COLUMN active_prompt_version;
DROP TABLE IF EXISTS agent_prompt_versions;
DROP TABLE IF EXISTS api_key_usage_records;
ALTER TABLE tenant_api_keys DROP COLUMN agent_ids;
