-- 任务148 down（SQLite 版，对应 versioned/000165）。
-- SQLite 的 DROP COLUMN 在较老版本不可用，且该迁移只用于开发期回滚。
DROP INDEX IF EXISTS idx_llm_usage_scene_time;
DROP INDEX IF EXISTS idx_llm_usage_model_time;
DROP INDEX IF EXISTS idx_llm_usage_user_time;
