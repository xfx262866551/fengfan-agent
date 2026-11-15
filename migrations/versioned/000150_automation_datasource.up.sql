-- 阶段3 任务41：自动化任务支持外部库查询、阈值与 IM 推送。
--
-- 复用上游 automations / automation_runs（任务 41 文字里叫 automation_tasks /
-- automation_runs，但仓库里已有同名能力，另建表就是重复造轮子）：
-- 这里只补阶段3 需要的列，既有普通助理自动化不受影响。
ALTER TABLE automations ADD COLUMN IF NOT EXISTS datasource_id VARCHAR(36) NOT NULL DEFAULT '';
ALTER TABLE automations ADD COLUMN IF NOT EXISTS threshold_config TEXT;
ALTER TABLE automations ADD COLUMN IF NOT EXISTS notify_channel VARCHAR(16) NOT NULL DEFAULT '';
ALTER TABLE automations ADD COLUMN IF NOT EXISTS notify_target TEXT NOT NULL DEFAULT '';
ALTER TABLE automations ADD COLUMN IF NOT EXISTS last_notify_at TIMESTAMPTZ;
ALTER TABLE automations ADD COLUMN IF NOT EXISTS last_notify_status VARCHAR(32) NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_automations_datasource ON automations(datasource_id);

-- 一次外部库执行的指标（行数/耗时/sql 摘要/阈值是否满足），供运行详情与推送判断。
ALTER TABLE automation_runs ADD COLUMN IF NOT EXISTS metrics TEXT;
