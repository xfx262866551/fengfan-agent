-- 任务148/149（PRD 7.2-59 / A74 / A75）：llm_usage 全链路计量扩列（SQLite 版，
-- 对应 versioned/000165）。
--
-- SQLite 的 ADD COLUMN 不支持 IF NOT EXISTS，用「先建到临时表再复制」成本过高；
-- 这里依赖迁移框架的版本控制（同一版本只跑一次），列名与 PG 版严格一致。
--
-- 注意：新增本迁移后必须同步 internal/database/migration_sqlite_versioned_schema_test.go
-- 的 expectedSQLiteMigrationVersion（本次 70 → 71）。

ALTER TABLE llm_usage ADD COLUMN model_id VARCHAR(64);
ALTER TABLE llm_usage ADD COLUMN model_type VARCHAR(24);
ALTER TABLE llm_usage ADD COLUMN pool_id VARCHAR(64);
ALTER TABLE llm_usage ADD COLUMN failover_from_model_id VARCHAR(64);
ALTER TABLE llm_usage ADD COLUMN agent_id VARCHAR(64);
ALTER TABLE llm_usage ADD COLUMN agent_name VARCHAR(128);
ALTER TABLE llm_usage ADD COLUMN tools_used TEXT;
ALTER TABLE llm_usage ADD COLUMN reasoning_effort VARCHAR(16);
ALTER TABLE llm_usage ADD COLUMN unit_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE llm_usage ADD COLUMN duration_ms INTEGER NOT NULL DEFAULT 0;
ALTER TABLE llm_usage ADD COLUMN estimated_cost_micros INTEGER NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS idx_llm_usage_user_time
    ON llm_usage (tenant_id, user_id, created_at);
CREATE INDEX IF NOT EXISTS idx_llm_usage_model_time
    ON llm_usage (model_id, created_at);
CREATE INDEX IF NOT EXISTS idx_llm_usage_scene_time
    ON llm_usage (scene, created_at);
