-- P3-04 (Architecture #7b): PostgreSQL Row-Level Security defense in depth.
--
-- Policies are default-permissive: they only filter rows when a transaction
-- opts in with SET LOCAL app.rls_enforced = 'on' (see internal/database/rls/rls.go,
-- WithTenantRLSTx). Existing code paths, migrations and workers are therefore
-- unaffected. When enforced, rows are visible/writable only for the tenant in
-- app.current_tenant_id; an unset tenant fails closed. app.bypass_rls = 'on'
-- is the explicit escape hatch for cross-tenant system jobs.
--
-- NOTE: PostgreSQL superusers and roles with BYPASSRLS ignore all policies,
-- even with FORCE ROW LEVEL SECURITY. Enforcement requires the application to
-- connect as a NOBYPASSRLS, non-superuser role.

CREATE TABLE IF NOT EXISTS public.rls_policy_registry (
    table_name VARCHAR(64) PRIMARY KEY,
    tenant_column VARCHAR(64) NOT NULL,
    policy_name VARCHAR(128) NOT NULL DEFAULT 'tenant_isolation_rls_policy',
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

INSERT INTO public.rls_policy_registry (table_name, tenant_column) VALUES
    ('audit_logs', 'tenant_id'),
    ('budget_quotas', 'root_tenant_id'),
    ('custom_agents', 'tenant_id'),
    ('knowledge_bases', 'tenant_id'),
    ('knowledges', 'tenant_id'),
    ('outbox_events', 'tenant_id'),
    ('sessions', 'tenant_id'),
    ('tenant_api_keys', 'tenant_id'),
    ('workflow_definitions', 'tenant_id'),
    ('workflow_runs', 'tenant_id')
ON CONFLICT (table_name) DO UPDATE SET tenant_column = EXCLUDED.tenant_column, enabled = TRUE;

DO $rls$
DECLARE
    r RECORD;
BEGIN
    FOR r IN SELECT table_name, tenant_column, policy_name FROM public.rls_policy_registry WHERE enabled LOOP
        IF to_regclass('public.' || quote_ident(r.table_name)) IS NULL THEN
            RAISE NOTICE 'rls: table % does not exist, skipping', r.table_name;
            CONTINUE;
        END IF;
        IF NOT EXISTS (
            SELECT 1 FROM pg_attribute
            WHERE attrelid = to_regclass('public.' || quote_ident(r.table_name))
              AND attname = r.tenant_column
              AND NOT attisdropped
        ) THEN
            RAISE NOTICE 'rls: column %.% does not exist, skipping', r.table_name, r.tenant_column;
            CONTINUE;
        END IF;
        EXECUTE format('DROP POLICY IF EXISTS %I ON public.%I', r.policy_name, r.table_name);
        EXECUTE format(
            'CREATE POLICY %I ON public.%I AS PERMISSIVE FOR ALL '
            'USING ('
                'COALESCE(current_setting(''app.rls_enforced'', true), ''off'') <> ''on'' '
                'OR COALESCE(current_setting(''app.bypass_rls'', true), ''off'') = ''on'' '
                'OR %I = NULLIF(current_setting(''app.current_tenant_id'', true), '''')::bigint'
            ') WITH CHECK ('
                'COALESCE(current_setting(''app.rls_enforced'', true), ''off'') <> ''on'' '
                'OR COALESCE(current_setting(''app.bypass_rls'', true), ''off'') = ''on'' '
                'OR %I = NULLIF(current_setting(''app.current_tenant_id'', true), '''')::bigint'
            ')',
            r.policy_name, r.table_name, r.tenant_column, r.tenant_column
        );
        EXECUTE format('ALTER TABLE public.%I ENABLE ROW LEVEL SECURITY', r.table_name);
        EXECUTE format('ALTER TABLE public.%I FORCE ROW LEVEL SECURITY', r.table_name);
    END LOOP;
END
$rls$;
