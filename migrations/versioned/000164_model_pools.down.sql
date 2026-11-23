-- 任务148 down：模型池成员先删，再删池（成员的 pool_id 是逻辑外键）。
DROP INDEX IF EXISTS idx_model_pool_members_pool;
DROP INDEX IF EXISTS uq_model_pool_members_model;
DROP TABLE IF EXISTS model_pool_members;

DROP INDEX IF EXISTS idx_model_pools_default;
DROP INDEX IF EXISTS uq_model_pools_name;
DROP TABLE IF EXISTS model_pools;
