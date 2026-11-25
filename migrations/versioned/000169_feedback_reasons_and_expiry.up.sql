-- 任务156（A82）：点踩结构化原因与文档有效期生命周期治理。
--
-- 1) message_feedback.reason：点踩原因（outdated / missing_citation / wrong_scope /
--    irrelevant / other），空串 = 未分类。NOT NULL DEFAULT '' 保证旧客户端不传也不报错。
--    索引带 WHERE rating = 'down'：运营队列只查点踩，点赞行不占索引。
-- 2) knowledges.expires_at：可空，NULL = 永不过期。只做提醒，不自动删除
--    （删除必须人工，防 8# 数据丢失）。

DO $$ BEGIN RAISE NOTICE '[Migration 000169] feedback reasons + knowledge expiry...'; END $$;

ALTER TABLE message_feedback ADD COLUMN IF NOT EXISTS reason VARCHAR(32) NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_message_feedback_reason
    ON message_feedback(tenant_id, rating, reason)
    WHERE rating = 'down';

ALTER TABLE knowledges ADD COLUMN IF NOT EXISTS expires_at TIMESTAMPTZ;
-- 提醒去重（防坑 #10）：同一文档同一到期时间只提醒一次，避免每日扫描把
-- 管理员刷屏。文档改了 expires_at 时由写入路径清空该标记以重新提醒。
ALTER TABLE knowledges ADD COLUMN IF NOT EXISTS expiry_notified_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_knowledges_expires_at
    ON knowledges(tenant_id, expires_at)
    WHERE expires_at IS NOT NULL AND deleted_at IS NULL;

COMMENT ON COLUMN message_feedback.reason IS 'down-vote reason: outdated/missing_citation/wrong_scope/irrelevant/other; empty = uncategorized';
COMMENT ON COLUMN knowledges.expires_at IS 'Document validity deadline; NULL = never expires. Expiry only triggers a reminder, never a delete';
COMMENT ON COLUMN knowledges.expiry_notified_at IS 'Last expiry-reminder time; resets when expires_at changes. Prevents duplicate reminders';

DO $$ BEGIN RAISE NOTICE '[Migration 000169] feedback reasons + knowledge expiry ready.'; END $$;
