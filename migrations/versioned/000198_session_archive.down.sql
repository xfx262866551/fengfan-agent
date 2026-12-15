DROP INDEX IF EXISTS idx_sessions_tenant_user_kind_archived_updated;
ALTER TABLE sessions DROP COLUMN archived_at;
