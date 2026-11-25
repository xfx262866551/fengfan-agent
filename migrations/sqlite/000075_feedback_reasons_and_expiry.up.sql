-- 任务156（A82）：点踩结构化原因与文档有效期（SQLite 版，对应 versioned/000169）。
-- 同步递增 internal/database/migration_sqlite_versioned_schema_test.go
-- expectedSQLiteMigrationVersion (74 → 75)。
--
-- SQLite 不支持 ADD COLUMN IF NOT EXISTS，且 reason/expires_at 在 SQLite 侧都是新列，
-- 直接 ADD COLUMN 即可（迁移只跑一次，由 golang-migrate 的版本表保证）。

ALTER TABLE message_feedback ADD COLUMN reason VARCHAR(32) NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_message_feedback_reason
    ON message_feedback(tenant_id, rating, reason)
    WHERE rating = 'down';

ALTER TABLE knowledges ADD COLUMN expires_at DATETIME;
-- 提醒去重（防坑 #10）：同一文档同一到期时间只提醒一次。
ALTER TABLE knowledges ADD COLUMN expiry_notified_at DATETIME;

CREATE INDEX IF NOT EXISTS idx_knowledges_expires_at
    ON knowledges(tenant_id, expires_at)
    WHERE expires_at IS NOT NULL AND deleted_at IS NULL;
