-- P2 data-layer scale hardening:
-- 1. Upgrade embeddings.id from 32-bit SERIAL (integer) to 64-bit BIGINT so high-volume
--    document ingestion cannot hit the 2.1B integer overflow ceiling (verified compatible
--    with ParadeDB pg_search BM25 key_field=id index).
-- 2. Add compact BRIN time-range indexes on append-only high-frequency log/telemetry tables
--    to accelerate retention purges and time-bounded analytics at 10M-100M+ rows.

DO $$
DECLARE
    col_type TEXT;
BEGIN
    IF to_regclass('public.embeddings') IS NOT NULL THEN
        SELECT data_type INTO col_type
        FROM information_schema.columns
        WHERE table_schema = 'public'
          AND table_name = 'embeddings'
          AND column_name = 'id';
        IF col_type = 'integer' THEN
            ALTER TABLE public.embeddings ALTER COLUMN id TYPE BIGINT;
        END IF;
        IF to_regclass('public.embeddings_id_seq') IS NOT NULL THEN
            ALTER SEQUENCE public.embeddings_id_seq AS BIGINT;
        END IF;
    END IF;

    IF to_regclass('public.audit_logs') IS NOT NULL THEN
        CREATE INDEX IF NOT EXISTS idx_audit_logs_created_at_brin
            ON public.audit_logs USING brin (created_at);
    END IF;

    IF to_regclass('public.llm_usage') IS NOT NULL THEN
        CREATE INDEX IF NOT EXISTS idx_llm_usage_created_at_brin
            ON public.llm_usage USING brin (created_at);
    END IF;

    IF to_regclass('public.api_key_usage_records') IS NOT NULL THEN
        CREATE INDEX IF NOT EXISTS idx_api_key_usage_created_at_brin
            ON public.api_key_usage_records USING brin (created_at);
    END IF;

    IF to_regclass('public.no_answer_records') IS NOT NULL THEN
        CREATE INDEX IF NOT EXISTS idx_no_answer_records_created_at_brin
            ON public.no_answer_records USING brin (created_at);
    END IF;

    IF to_regclass('public.sync_logs') IS NOT NULL THEN
        CREATE INDEX IF NOT EXISTS idx_sync_logs_created_at_brin
            ON public.sync_logs USING brin (created_at);
    END IF;
END $$;
