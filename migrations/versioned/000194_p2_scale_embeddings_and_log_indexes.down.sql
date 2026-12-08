-- Revert P2 BRIN log indexes.
-- Note: embeddings.id intentionally stays BIGINT on downgrade to prevent destructive
-- 64-bit -> 32-bit integer truncation when existing IDs exceed 2^31-1.

DROP INDEX IF EXISTS public.idx_audit_logs_created_at_brin;
DROP INDEX IF EXISTS public.idx_llm_usage_created_at_brin;
DROP INDEX IF EXISTS public.idx_api_key_usage_created_at_brin;
DROP INDEX IF EXISTS public.idx_no_answer_records_created_at_brin;
DROP INDEX IF EXISTS public.idx_sync_logs_created_at_brin;
