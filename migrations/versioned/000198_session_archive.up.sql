ALTER TABLE sessions ADD COLUMN archived_at TIMESTAMPTZ NULL;

CREATE INDEX idx_sessions_tenant_user_kind_archived_updated
    ON sessions (tenant_id, user_id, kind, archived_at, updated_at DESC)
    WHERE deleted_at IS NULL;
