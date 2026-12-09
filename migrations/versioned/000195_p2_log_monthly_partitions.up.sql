-- P2-05 (Architecture #7a): Monthly range-partitioned log archive tables,
-- partition policy registry, and idempotent PL/pgSQL monthly partition helpers.
-- Existing OLTP log tables keep their single-column PKs untouched so live
-- queries and ON CONFLICT semantics remain 100% compatible.

CREATE TABLE IF NOT EXISTS public.log_partition_policies (
    table_name VARCHAR(64) PRIMARY KEY,
    archive_table_name VARCHAR(64) NOT NULL DEFAULT '',
    partition_interval VARCHAR(16) NOT NULL DEFAULT 'monthly',
    hot_retention_days INTEGER NOT NULL DEFAULT 90,
    archive_retention_months INTEGER NOT NULL DEFAULT 24,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    last_maintained_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

INSERT INTO public.log_partition_policies (
    table_name, archive_table_name, partition_interval, hot_retention_days, archive_retention_months, enabled
) VALUES
    ('audit_logs', 'audit_logs_monthly_archive', 'monthly', 90, 24, TRUE),
    ('llm_usage', 'llm_usage_monthly_archive', 'monthly', 90, 24, TRUE),
    ('api_key_usage_records', '', 'monthly', 90, 12, TRUE),
    ('no_answer_records', '', 'monthly', 90, 12, TRUE),
    ('sync_logs', '', 'monthly', 60, 12, TRUE)
ON CONFLICT (table_name) DO NOTHING;

CREATE TABLE IF NOT EXISTS public.audit_logs_monthly_archive (
    id VARCHAR(64) NOT NULL,
    tenant_id BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL,
    archived_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    payload JSONB NOT NULL,
    PRIMARY KEY (id, created_at)
) PARTITION BY RANGE (created_at);

CREATE TABLE IF NOT EXISTS public.audit_logs_monthly_archive_default
    PARTITION OF public.audit_logs_monthly_archive DEFAULT;

CREATE TABLE IF NOT EXISTS public.llm_usage_monthly_archive (
    id VARCHAR(64) NOT NULL,
    tenant_id BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL,
    archived_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    payload JSONB NOT NULL,
    PRIMARY KEY (id, created_at)
) PARTITION BY RANGE (created_at);

CREATE TABLE IF NOT EXISTS public.llm_usage_monthly_archive_default
    PARTITION OF public.llm_usage_monthly_archive DEFAULT;

CREATE OR REPLACE FUNCTION public.ensure_log_monthly_partition(parent_tbl TEXT, target_month DATE)
RETURNS TEXT
LANGUAGE plpgsql
AS $$
DECLARE
    month_ts    TIMESTAMP;
    month_start TIMESTAMPTZ;
    month_end   TIMESTAMPTZ;
    part_name   TEXT;
BEGIN
    IF parent_tbl IS NULL OR parent_tbl NOT IN ('audit_logs_monthly_archive', 'llm_usage_monthly_archive') THEN
        RAISE EXCEPTION 'unsupported partitioned archive table: %', parent_tbl;
    END IF;
    IF target_month IS NULL THEN
        RAISE EXCEPTION 'target_month is required';
    END IF;
    -- Truncate in pure TIMESTAMP (without time zone) BEFORE attaching UTC so session
    -- TIME ZONE (e.g. Asia/Shanghai or America/New_York) never shifts month boundaries.
    month_ts    := date_trunc('month', target_month::timestamp);
    month_start := month_ts AT TIME ZONE 'UTC';
    month_end   := (month_ts + INTERVAL '1 month') AT TIME ZONE 'UTC';
    part_name   := format('%s_y%s', parent_tbl, to_char(month_ts, 'YYYY"m"MM'));

    EXECUTE format(
        'CREATE TABLE IF NOT EXISTS public.%I PARTITION OF public.%I FOR VALUES FROM (%L) TO (%L)',
        part_name,
        parent_tbl,
        month_start,
        month_end
    );
    RETURN part_name;
END;
$$;

CREATE OR REPLACE FUNCTION public.drop_expired_log_monthly_partitions(parent_tbl TEXT, retain_months INTEGER)
RETURNS INTEGER
LANGUAGE plpgsql
AS $$
DECLARE
    cutoff      DATE;
    dropped     INTEGER := 0;
    rec         RECORD;
    part_suffix TEXT;
    part_date   DATE;
BEGIN
    IF parent_tbl IS NULL OR parent_tbl NOT IN ('audit_logs_monthly_archive', 'llm_usage_monthly_archive') THEN
        RAISE EXCEPTION 'unsupported partitioned archive table: %', parent_tbl;
    END IF;
    IF retain_months IS NULL OR retain_months < 1 THEN
        RETURN 0;
    END IF;
    cutoff := (date_trunc('month', CURRENT_TIMESTAMP AT TIME ZONE 'UTC') - make_interval(months => retain_months))::date;

    FOR rec IN
        SELECT c.relname
        FROM pg_inherits i
        JOIN pg_class p ON p.oid = i.inhparent
        JOIN pg_class c ON c.oid = i.inhrelid
        JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE n.nspname = 'public'
          AND p.relnamespace = n.oid
          AND p.relname = parent_tbl
          AND c.relname ~ ('^' || parent_tbl || '_y[0-9]{4}m[0-9]{2}$')
    LOOP
        part_suffix := substring(rec.relname FROM '_y([0-9]{4}m[0-9]{2})$');
        part_date := to_date(replace(part_suffix, 'm', '') || '01', 'YYYYMMDD');
        IF part_date < cutoff THEN
            EXECUTE format('DROP TABLE IF EXISTS public.%I', rec.relname);
            dropped := dropped + 1;
        END IF;
    END LOOP;
    RETURN dropped;
END;
$$;
