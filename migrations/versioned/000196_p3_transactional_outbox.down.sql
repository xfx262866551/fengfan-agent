DROP INDEX IF EXISTS public.idx_outbox_events_tenant_created;
DROP INDEX IF EXISTS public.idx_outbox_events_aggregate;
DROP INDEX IF EXISTS public.idx_outbox_events_processing_lease;
DROP INDEX IF EXISTS public.idx_outbox_events_poll;
DROP TABLE IF EXISTS public.outbox_events;
