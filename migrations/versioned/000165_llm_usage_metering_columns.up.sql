-- 任务148/149（PRD 7.2-59 / A74 / A75）：llm_usage 全链路计量扩列。
--
-- 纯增量无破坏：所有新列可空或带默认值，历史数据不受影响；既有列的语义不变。
--
-- 为什么现在就要加（属于任务 148 而非 149）：池内下沉计量（UsageRecorder）
-- 是真实模型归因的主通道，它写入的 model_id / pool_id / failover_from_model_id
-- 必须有列可落——否则「真实命中哪个成员」又只能靠猜。

ALTER TABLE llm_usage ADD COLUMN IF NOT EXISTS model_id VARCHAR(64);
ALTER TABLE llm_usage ADD COLUMN IF NOT EXISTS model_type VARCHAR(24);
ALTER TABLE llm_usage ADD COLUMN IF NOT EXISTS pool_id VARCHAR(64);
ALTER TABLE llm_usage ADD COLUMN IF NOT EXISTS failover_from_model_id VARCHAR(64);
ALTER TABLE llm_usage ADD COLUMN IF NOT EXISTS agent_id VARCHAR(64);
ALTER TABLE llm_usage ADD COLUMN IF NOT EXISTS agent_name VARCHAR(128);
ALTER TABLE llm_usage ADD COLUMN IF NOT EXISTS tools_used TEXT;
ALTER TABLE llm_usage ADD COLUMN IF NOT EXISTS reasoning_effort VARCHAR(16);
ALTER TABLE llm_usage ADD COLUMN IF NOT EXISTS unit_count BIGINT NOT NULL DEFAULT 0;
ALTER TABLE llm_usage ADD COLUMN IF NOT EXISTS duration_ms BIGINT NOT NULL DEFAULT 0;
ALTER TABLE llm_usage ADD COLUMN IF NOT EXISTS estimated_cost_micros BIGINT NOT NULL DEFAULT 0;

-- 三个联合索引分别服务三类查询：
--   (tenant, user, time)  员工消耗榜与单人流水钻取
--   (model, time)         按真实模型/供应商统计与切备率
--   (scene, time)         场景分布（问答/查数/出图…）
CREATE INDEX IF NOT EXISTS idx_llm_usage_user_time
    ON llm_usage (tenant_id, user_id, created_at);
CREATE INDEX IF NOT EXISTS idx_llm_usage_model_time
    ON llm_usage (model_id, created_at);
CREATE INDEX IF NOT EXISTS idx_llm_usage_scene_time
    ON llm_usage (scene, created_at);

COMMENT ON COLUMN llm_usage.model_id IS '真实命中的 models.id（走池时是成员 ID，绝不写 pool:<id>）';
COMMENT ON COLUMN llm_usage.pool_id IS '调度所经容灾池（直连单模型为空）';
COMMENT ON COLUMN llm_usage.failover_from_model_id IS '首包前容灾切备时原失败成员';
COMMENT ON COLUMN llm_usage.tools_used IS '工具名 JSON 数组，只存名字不存参数';
COMMENT ON COLUMN llm_usage.estimated_cost_micros IS '落库瞬间按当时单价冻结的估算成本（微元）';
