-- 000192_prod_readiness_schema_and_indexes.up.sql (任务229: PROD-P0-04 / PROD-P0-05 / PROD-P1-16，对应 SQLite 000096)
-- 1. 放宽合成身份 user_id 列宽至 VARCHAR(64)，容纳 embed-<uuid> / mcp-<uuid> / api_platform:<id> 等非人类调用主体
ALTER TABLE llm_usage
    ALTER COLUMN user_id TYPE VARCHAR(64);

ALTER TABLE no_answer_records
    ALTER COLUMN user_id TYPE VARCHAR(64);

-- 2. 统一放宽全链路 request_id 追踪列宽至 VARCHAR(128)，对齐 X-Request-ID 校验上限与 agent_prompts.request_id
ALTER TABLE messages
    ALTER COLUMN request_id TYPE VARCHAR(128);

ALTER TABLE llm_usage
    ALTER COLUMN request_id TYPE VARCHAR(128);

ALTER TABLE workflow_runs
    ALTER COLUMN request_id TYPE VARCHAR(128);

ALTER TABLE api_key_usage_records
    ALTER COLUMN request_id TYPE VARCHAR(128);

ALTER TABLE agent_trajectories
    ALTER COLUMN request_id TYPE VARCHAR(128);
