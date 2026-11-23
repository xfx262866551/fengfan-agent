-- 任务148 down：撤掉 llm_usage 的计量扩列。
DROP INDEX IF EXISTS idx_llm_usage_scene_time;
DROP INDEX IF EXISTS idx_llm_usage_model_time;
DROP INDEX IF EXISTS idx_llm_usage_user_time;

ALTER TABLE llm_usage DROP COLUMN IF EXISTS estimated_cost_micros;
ALTER TABLE llm_usage DROP COLUMN IF EXISTS duration_ms;
ALTER TABLE llm_usage DROP COLUMN IF EXISTS unit_count;
ALTER TABLE llm_usage DROP COLUMN IF EXISTS reasoning_effort;
ALTER TABLE llm_usage DROP COLUMN IF EXISTS tools_used;
ALTER TABLE llm_usage DROP COLUMN IF EXISTS agent_name;
ALTER TABLE llm_usage DROP COLUMN IF EXISTS agent_id;
ALTER TABLE llm_usage DROP COLUMN IF EXISTS failover_from_model_id;
ALTER TABLE llm_usage DROP COLUMN IF EXISTS pool_id;
ALTER TABLE llm_usage DROP COLUMN IF EXISTS model_type;
ALTER TABLE llm_usage DROP COLUMN IF EXISTS model_id;
