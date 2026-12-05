-- S4 rollback: drop agent_prompt_versions table and custom_agents columns

ALTER TABLE custom_agents
    DROP COLUMN IF EXISTS ab_test_config,
    DROP COLUMN IF EXISTS active_prompt_version;

DROP INDEX IF EXISTS idx_agent_prompt_versions_agent;
DROP TABLE IF EXISTS agent_prompt_versions;
