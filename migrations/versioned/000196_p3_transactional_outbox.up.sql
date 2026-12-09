-- P3-03 (Architecture #6): Transactional Outbox.
-- Business transactions insert a row here in the same transaction as their
-- state change; RelayWorker claims rows with an atomic CAS update and runs the
-- side effect in a transaction that also marks the row delivered.

CREATE TABLE IF NOT EXISTS public.outbox_events (
    id VARCHAR(64) PRIMARY KEY,
    tenant_id BIGINT NOT NULL DEFAULT 0,
    aggregate_type VARCHAR(64) NOT NULL DEFAULT '',
    aggregate_id VARCHAR(128) NOT NULL DEFAULT '',
    event_type VARCHAR(128) NOT NULL,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    status VARCHAR(16) NOT NULL DEFAULT 'pending',
    attempts INTEGER NOT NULL DEFAULT 0,
    max_attempts INTEGER NOT NULL DEFAULT 10,
    next_retry_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    locked_by VARCHAR(128),
    locked_until TIMESTAMPTZ,
    last_error TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    delivered_at TIMESTAMPTZ,
    CONSTRAINT chk_outbox_events_status CHECK (status IN ('pending', 'processing', 'delivered', 'dead')),
    CONSTRAINT chk_outbox_events_attempts CHECK (attempts >= 0 AND max_attempts > 0)
);

CREATE INDEX IF NOT EXISTS idx_outbox_events_poll
    ON public.outbox_events (status, next_retry_at);

CREATE INDEX IF NOT EXISTS idx_outbox_events_processing_lease
    ON public.outbox_events (locked_until)
    WHERE status = 'processing';

CREATE INDEX IF NOT EXISTS idx_outbox_events_aggregate
    ON public.outbox_events (aggregate_type, aggregate_id);

CREATE INDEX IF NOT EXISTS idx_outbox_events_tenant_created
    ON public.outbox_events (tenant_id, created_at DESC);
