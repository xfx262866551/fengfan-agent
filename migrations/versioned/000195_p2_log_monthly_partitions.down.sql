-- Rollback P2-05 monthly log partitioning archive tables, helpers, and policy table.

DROP FUNCTION IF EXISTS public.drop_expired_log_monthly_partitions(TEXT, INTEGER);
DROP FUNCTION IF EXISTS public.ensure_log_monthly_partition(TEXT, DATE);
DROP TABLE IF EXISTS public.llm_usage_monthly_archive CASCADE;
DROP TABLE IF EXISTS public.audit_logs_monthly_archive CASCADE;
DROP TABLE IF EXISTS public.log_partition_policies;
