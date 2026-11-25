-- 任务156（A82）回滚（SQLite 版，对应 versioned/000169.down）。

DROP INDEX IF EXISTS idx_knowledges_expires_at;
ALTER TABLE knowledges DROP COLUMN expiry_notified_at;
ALTER TABLE knowledges DROP COLUMN expires_at;

DROP INDEX IF EXISTS idx_message_feedback_reason;
ALTER TABLE message_feedback DROP COLUMN reason;
