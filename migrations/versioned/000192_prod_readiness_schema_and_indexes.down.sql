-- 000192_prod_readiness_schema_and_indexes.down.sql (任务229 回滚脚本)
ALTER TABLE agent_trajectories
    ALTER COLUMN request_id TYPE VARCHAR(64) USING LEFT(request_id, 64);

ALTER TABLE api_key_usage_records
    ALTER COLUMN request_id TYPE VARCHAR(64) USING LEFT(request_id, 64);

ALTER TABLE workflow_runs
    ALTER COLUMN request_id TYPE VARCHAR(64) USING LEFT(request_id, 64);

ALTER TABLE llm_usage
    ALTER COLUMN request_id TYPE VARCHAR(64) USING LEFT(request_id, 64);

ALTER TABLE messages
    ALTER COLUMN request_id TYPE VARCHAR(36) USING LEFT(request_id, 36);

ALTER TABLE no_answer_records
    ALTER COLUMN user_id TYPE VARCHAR(36) USING LEFT(user_id, 36);

ALTER TABLE llm_usage
    ALTER COLUMN user_id TYPE VARCHAR(36) USING LEFT(user_id, 36);
