-- Down migration: 000058_automation_datasource
DROP INDEX IF EXISTS idx_automations_datasource;

ALTER TABLE automation_runs DROP COLUMN metrics;

ALTER TABLE automations DROP COLUMN last_notify_status;
ALTER TABLE automations DROP COLUMN last_notify_at;
ALTER TABLE automations DROP COLUMN notify_target;
ALTER TABLE automations DROP COLUMN notify_channel;
ALTER TABLE automations DROP COLUMN threshold_config;
ALTER TABLE automations DROP COLUMN datasource_id;
