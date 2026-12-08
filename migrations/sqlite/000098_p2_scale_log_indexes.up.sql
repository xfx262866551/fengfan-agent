-- P2 SQLite parity migration (SQLite INTEGER PRIMARY KEY is already 64-bit signed).
-- Ensure created_at indexes exist on high-frequency log/usage tables for retention sweeps.

CREATE INDEX IF NOT EXISTS idx_audit_logs_created_at ON audit_logs (created_at);
CREATE INDEX IF NOT EXISTS idx_llm_usage_created_at ON llm_usage (created_at);
CREATE INDEX IF NOT EXISTS idx_no_answer_records_created_at ON no_answer_records (created_at);
CREATE INDEX IF NOT EXISTS idx_sync_logs_created_at ON sync_logs (created_at);
