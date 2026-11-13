-- Migration: 000139_no_answer_records
-- Description: 无答案登记（A8：查不到就说查不到并登记，知识缺口报告的数据源）
DO $$ BEGIN RAISE NOTICE '[Migration 000139] Creating no_answer_records...'; END $$;
CREATE TABLE IF NOT EXISTS no_answer_records (
    id VARCHAR(36) PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id BIGINT NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    question TEXT NOT NULL,
    session_id VARCHAR(64) DEFAULT '',
    channel VARCHAR(32) DEFAULT 'web',
    reason VARCHAR(32) NOT NULL DEFAULT 'no_results',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_no_answer_tenant_time ON no_answer_records(tenant_id, created_at);
CREATE INDEX IF NOT EXISTS idx_no_answer_user ON no_answer_records(user_id);
COMMENT ON TABLE no_answer_records IS 'Registered unanswered questions; feeds knowledge-gap reports (feedback loop)';
COMMENT ON COLUMN no_answer_records.reason IS 'no_results / low_confidence / gated';
DO $$ BEGIN RAISE NOTICE '[Migration 000139] No-answer records ready.'; END $$;
