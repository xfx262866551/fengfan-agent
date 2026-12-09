DO $rls$
DECLARE
    r RECORD;
BEGIN
    IF to_regclass('public.rls_policy_registry') IS NULL THEN
        RETURN;
    END IF;
    FOR r IN SELECT table_name, policy_name FROM public.rls_policy_registry LOOP
        IF to_regclass('public.' || quote_ident(r.table_name)) IS NULL THEN
            CONTINUE;
        END IF;
        EXECUTE format('DROP POLICY IF EXISTS %I ON public.%I', r.policy_name, r.table_name);
        EXECUTE format('ALTER TABLE public.%I NO FORCE ROW LEVEL SECURITY', r.table_name);
        EXECUTE format('ALTER TABLE public.%I DISABLE ROW LEVEL SECURITY', r.table_name);
    END LOOP;
END
$rls$;

DROP TABLE IF EXISTS public.rls_policy_registry;
