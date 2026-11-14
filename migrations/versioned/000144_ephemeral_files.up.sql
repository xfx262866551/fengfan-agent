-- Migration: 000140_ephemeral_files
-- Description: 会话级临时文件（不入知识库索引；A20：上传→提问→引用标注临时会话文件→TTL 清理）
DO $$ BEGIN RAISE NOTICE '[Migration 000140] Creating ephemeral_session_files...'; END $$;
CREATE TABLE IF NOT EXISTS ephemeral_session_files (
    id VARCHAR(36) PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id BIGINT NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    session_id VARCHAR(64) NOT NULL,
    file_name VARCHAR(512) NOT NULL DEFAULT '',
    content_text TEXT NOT NULL DEFAULT '',
    file_size_bytes BIGINT NOT NULL DEFAULT 0,
    parse_status VARCHAR(32) NOT NULL DEFAULT 'pending',
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_ephemeral_files_session ON ephemeral_session_files(session_id);
CREATE INDEX IF NOT EXISTS idx_ephemeral_files_expires ON ephemeral_session_files(expires_at);
COMMENT ON TABLE ephemeral_session_files IS 'Session-scoped file content for ephemeral Q&A; never indexed into knowledge_bases or vector stores';
COMMENT ON COLUMN ephemeral_session_files.parse_status IS 'pending / parsed / failed';
COMMENT ON COLUMN ephemeral_session_files.expires_at IS 'TTL: sweep job deletes rows past this time';
DO $$ BEGIN RAISE NOTICE '[Migration 000140] Ephemeral session files ready.'; END $$;
