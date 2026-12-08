-- Revert P2 SQLite log created_at indexes added by 000098.

DROP INDEX IF EXISTS idx_sync_logs_created_at;
DROP INDEX IF EXISTS idx_no_answer_records_created_at;
DROP INDEX IF EXISTS idx_llm_usage_created_at;
