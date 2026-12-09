-- P3-04 SQLite parity migration: RLS policy registry metadata.
-- SQLite has no row-level security; Lite/desktop are single-tenant-per-process
-- deployments, so only the registry is kept for schema parity.

CREATE TABLE IF NOT EXISTS rls_policy_registry (
    table_name VARCHAR(64) PRIMARY KEY,
    tenant_column VARCHAR(64) NOT NULL,
    policy_name VARCHAR(128) NOT NULL DEFAULT 'tenant_isolation_rls_policy',
    enabled BOOLEAN NOT NULL DEFAULT 1,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

INSERT OR IGNORE INTO rls_policy_registry (table_name, tenant_column) VALUES
    ('audit_logs', 'tenant_id'),
    ('budget_quotas', 'root_tenant_id'),
    ('custom_agents', 'tenant_id'),
    ('knowledge_bases', 'tenant_id'),
    ('knowledges', 'tenant_id'),
    ('outbox_events', 'tenant_id'),
    ('sessions', 'tenant_id'),
    ('tenant_api_keys', 'tenant_id'),
    ('workflow_definitions', 'tenant_id'),
    ('workflow_runs', 'tenant_id');
