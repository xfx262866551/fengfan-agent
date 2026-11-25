-- 任务156（A82）回滚：移除点踩原因与文档有效期列。

DROP INDEX IF EXISTS idx_knowledges_expires_at;
ALTER TABLE knowledges DROP COLUMN IF EXISTS expiry_notified_at;
ALTER TABLE knowledges DROP COLUMN IF EXISTS expires_at;

DROP INDEX IF EXISTS idx_message_feedback_reason;
ALTER TABLE message_feedback DROP COLUMN IF EXISTS reason;
