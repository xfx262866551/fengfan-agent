-- Migration: 000058_automation_datasource
-- Description: 自动化支持外部库查询 + 阈值 + IM 推送（SQLite 版，对应 versioned/000150）
ALTER TABLE automations ADD COLUMN datasource_id VARCHAR(36) NOT NULL DEFAULT '';
ALTER TABLE automations ADD COLUMN threshold_config TEXT;
ALTER TABLE automations ADD COLUMN notify_channel VARCHAR(16) NOT NULL DEFAULT '';
ALTER TABLE automations ADD COLUMN notify_target TEXT NOT NULL DEFAULT '';
ALTER TABLE automations ADD COLUMN last_notify_at TIMESTAMP;
ALTER TABLE automations ADD COLUMN last_notify_status VARCHAR(32) NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_automations_datasource ON automations(datasource_id);

ALTER TABLE automation_runs ADD COLUMN metrics TEXT;
