-- 任务148 down（SQLite 版，对应 versioned/000165）。
DROP INDEX IF EXISTS idx_llm_usage_scene_time;
DROP INDEX IF EXISTS idx_llm_usage_model_time;
DROP INDEX IF EXISTS idx_llm_usage_user_time;

ALTER TABLE llm_usage DROP COLUMN estimated_cost_micros;
ALTER TABLE llm_usage DROP COLUMN duration_ms;
ALTER TABLE llm_usage DROP COLUMN unit_count;
ALTER TABLE llm_usage DROP COLUMN reasoning_effort;
ALTER TABLE llm_usage DROP COLUMN tools_used;
ALTER TABLE llm_usage DROP COLUMN agent_name;
ALTER TABLE llm_usage DROP COLUMN agent_id;
ALTER TABLE llm_usage DROP COLUMN failover_from_model_id;
ALTER TABLE llm_usage DROP COLUMN pool_id;
ALTER TABLE llm_usage DROP COLUMN model_type;
ALTER TABLE llm_usage DROP COLUMN model_id;
