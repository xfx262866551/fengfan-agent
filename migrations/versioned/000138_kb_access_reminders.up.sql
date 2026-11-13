-- Migration: 000138_kb_access_reminders
-- Description: 审批提醒状态列（24h 提醒 / 72h 升级各一次，防止 sweep 重复轰炸）
-- 出处：tasks.md 任务5（A3 审批提醒与升级）；设计见 design.md D1
DO $$ BEGIN RAISE NOTICE '[Migration 000138] Adding kb_access_requests reminder columns...'; END $$;
ALTER TABLE kb_access_requests
    ADD COLUMN IF NOT EXISTS remind_24h_sent_at TIMESTAMPTZ;
ALTER TABLE kb_access_requests
    ADD COLUMN IF NOT EXISTS escalate_72h_sent_at TIMESTAMPTZ;
CREATE INDEX IF NOT EXISTS idx_kar_pending_created
    ON kb_access_requests(status, created_at) WHERE status = 'pending';

COMMENT ON COLUMN kb_access_requests.remind_24h_sent_at IS '24h 未处理提醒发送时间；NULL = 未发';
COMMENT ON COLUMN kb_access_requests.escalate_72h_sent_at IS '72h 升级提醒发送时间；NULL = 未发';

DO $$ BEGIN RAISE NOTICE '[Migration 000138] Reminder columns added.'; END $$;
