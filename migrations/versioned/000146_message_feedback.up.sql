-- Migration: 000146_message_feedback
-- Description: 消息点踩/点赞反馈（A16 任务27：点踩自动进入黄金集候选）
DO $$ BEGIN RAISE NOTICE '[Migration 000146] Creating message_feedback...'; END $$;
CREATE TABLE IF NOT EXISTS message_feedback (
    id VARCHAR(36) PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id BIGINT NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    session_id VARCHAR(64) NOT NULL DEFAULT '',
    message_id VARCHAR(36) NOT NULL DEFAULT '',
    question TEXT NOT NULL DEFAULT '',
    rating VARCHAR(8) NOT NULL DEFAULT 'down',
    comment TEXT NOT NULL DEFAULT '',
    used_in_golden BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_message_feedback_tenant_time ON message_feedback(tenant_id, created_at);
CREATE INDEX IF NOT EXISTS idx_message_feedback_rating ON message_feedback(tenant_id, rating);
COMMENT ON TABLE message_feedback IS 'Answer feedback; disliked questions feed the golden eval set (task 27)';
COMMENT ON COLUMN message_feedback.rating IS 'up / down';
COMMENT ON COLUMN message_feedback.used_in_golden IS 'TRUE once exported into the golden set by the eval runner';
DO $$ BEGIN RAISE NOTICE '[Migration 000146] message_feedback ready.'; END $$;