-- Migration: 000141_user_memory_entries
-- Description: 用户级记忆条目（冲突仲裁的存储面；A14 判定）
DO $$ BEGIN RAISE NOTICE '[Migration 000141] Creating user_memory_entries...'; END $$;
CREATE TABLE IF NOT EXISTS user_memory_entries (
    id VARCHAR(36) PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id VARCHAR(36) NOT NULL,
    key VARCHAR(128) NOT NULL,
    value TEXT NOT NULL,
    source VARCHAR(32) NOT NULL DEFAULT 'conversation',
    confirmed BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_user_memory_user_key
    ON user_memory_entries(user_id, key) WHERE deleted_at IS NULL;
COMMENT ON TABLE user_memory_entries IS 'Per-user memory entries with conflict arbitration (confirmed writes only)';
COMMENT ON COLUMN user_memory_entries.confirmed IS 'TRUE after user confirms conflict resolution; FALSE = pending confirmation';
DO $$ BEGIN RAISE NOTICE '[Migration 000141] User memory entries ready.'; END $$;
