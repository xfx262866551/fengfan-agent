DROP INDEX IF EXISTS idx_outbox_events_tenant_created;
DROP INDEX IF EXISTS idx_outbox_events_aggregate;
DROP INDEX IF EXISTS idx_outbox_events_processing_lease;
DROP INDEX IF EXISTS idx_outbox_events_poll;
DROP TABLE IF EXISTS outbox_events;
