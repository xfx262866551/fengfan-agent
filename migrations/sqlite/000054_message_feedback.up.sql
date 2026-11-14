-- Migration: 000054_message_feedback
-- Description: 消息点踩/点赞反馈（SQLite 版，对应 versioned/000146）
CREATE TABLE IF NOT EXISTS message_feedback (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    session_id VARCHAR(64) NOT NULL DEFAULT '',
    message_id VARCHAR(36) NOT NULL DEFAULT '',
    question TEXT NOT NULL DEFAULT '',
    rating VARCHAR(8) NOT NULL DEFAULT 'down',
    comment TEXT NOT NULL DEFAULT '',
    used_in_golden BOOLEAN NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_message_feedback_tenant_time ON message_feedback(tenant_id, created_at);
CREATE INDEX IF NOT EXISTS idx_message_feedback_rating ON message_feedback(tenant_id, rating);