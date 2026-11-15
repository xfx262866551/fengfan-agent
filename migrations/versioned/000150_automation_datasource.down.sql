-- 回滚 000150：移除阶段3 自动化字段。
DROP INDEX IF EXISTS idx_automations_datasource;

ALTER TABLE automation_runs DROP COLUMN IF EXISTS metrics;

ALTER TABLE automations DROP COLUMN IF EXISTS last_notify_status;
ALTER TABLE automations DROP COLUMN IF EXISTS last_notify_at;
ALTER TABLE automations DROP COLUMN IF EXISTS notify_target;
ALTER TABLE automations DROP COLUMN IF EXISTS notify_channel;
ALTER TABLE automations DROP COLUMN IF EXISTS threshold_config;
ALTER TABLE automations DROP COLUMN IF EXISTS datasource_id;
