-- 任务148 down（SQLite 版，对应 versioned/000164）。
DROP INDEX IF EXISTS idx_model_pool_members_pool;
DROP INDEX IF EXISTS uq_model_pool_members_model;
DROP TABLE IF EXISTS model_pool_members;

DROP INDEX IF EXISTS idx_model_pools_default;
DROP INDEX IF EXISTS uq_model_pools_name;
DROP TABLE IF EXISTS model_pools;
