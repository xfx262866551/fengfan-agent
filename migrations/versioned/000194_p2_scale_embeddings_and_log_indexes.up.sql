-- P2 data-layer scale hardening:
-- 1. Upgrade embeddings.id from 32-bit SERIAL (integer) to 64-bit BIGINT so high-volume
--    document ingestion cannot hit the 2.1B integer overflow ceiling (verified compatible
--    with ParadeDB pg_search BM25 key_field=id index).
-- 2. Add compact BRIN time-range indexes on append-only high-frequency log/telemetry tables
--    to accelerate retention purges and time-bounded analytics at 10M-100M+ rows.
--
-- ─────────────────────────────────────────────────────────────────────────────
-- OPERATIONAL PREREQUISITES — read before applying to a database with data.
--
-- golang-migrate sends this file as ONE implicit transaction, so every lock below
-- is held until the very end. Two statements dominate:
--
--   * ALTER COLUMN id TYPE BIGINT is not binary-coercible in PostgreSQL (int4 ->
--     int8 has castmethod 'f'), so it forces a full heap rewrite AND a rebuild of
--     every index on embeddings — including the ParadeDB BM25 index and any HNSW
--     vector index — under ACCESS EXCLUSIVE. Ingestion and retrieval on embeddings
--     are blocked for the duration. On a multi-GB table that is hours, not
--     seconds; the CI gate only proves it against an EMPTY database.
--   * The five BRIN builds take ShareLock on their log tables, blocking INSERTs
--     (audit logging) until the same transaction commits. They cannot use
--     CONCURRENTLY here because the file is a transaction block, although
--     docs/enterprise/migration-guidelines.md §1 asks for exactly that on tables
--     over 100k rows. Future index-only work belongs in its own single-statement
--     migration file.
--
-- Before running this against real data:
--   1. Back up (scripts/prod-backup.sh) and record
--      `SELECT version, dirty FROM schema_migrations`.
--   2. Ensure free disk >= 2x the embeddings table size plus WAL headroom; the
--      rewrite materialises a second copy of the heap and every index.
--   3. Run from a maintenance window, via a migration job with no startup or
--      liveness probe pressure and a generous activeDeadlineSeconds. The default
--      Helm startupProbe budget and the 10-minute job default will both kill this
--      mid-flight, and golang-migrate sets dirty=true BEFORE running the body, so
--      a kill leaves the deployment wedged pending a manual `force`.
--   4. Prefer expand/contract for zero downtime: add a nullable id_bigint,
--      backfill in batches, build indexes CONCURRENTLY on it, switch reads and
--      writes, then drop the old column across several releases.
--
-- lock_timeout bounds the wait for the initial ACCESS EXCLUSIVE instead of
-- queueing indefinitely behind a long transaction — a queued AX blocks every
-- subsequent query on the table, turning a slow migration into an outage. A
-- timeout aborts cleanly and the migration can simply be retried.
-- ─────────────────────────────────────────────────────────────────────────────

SET lock_timeout = '30s';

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
