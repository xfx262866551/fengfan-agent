-- P2-05 SQLite parity migration: log_partition_policies metadata table
-- (monthly RANGE partitioning DDL is PostgreSQL-only; SQLite retains policy metadata for parity).

CREATE TABLE IF NOT EXISTS log_partition_policies (
    table_name VARCHAR(64) PRIMARY KEY,
    archive_table_name VARCHAR(64) NOT NULL DEFAULT '',
    partition_interval VARCHAR(16) NOT NULL DEFAULT 'monthly',
    hot_retention_days INTEGER NOT NULL DEFAULT 90,
    archive_retention_months INTEGER NOT NULL DEFAULT 24,
    enabled BOOLEAN NOT NULL DEFAULT 1,
    last_maintained_at DATETIME,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

INSERT OR IGNORE INTO log_partition_policies (
    table_name, archive_table_name, partition_interval, hot_retention_days, archive_retention_months, enabled
) VALUES
    ('audit_logs', 'audit_logs_monthly_archive', 'monthly', 90, 24, 1),
    ('llm_usage', 'llm_usage_monthly_archive', 'monthly', 90, 24, 1),
    ('api_key_usage_records', '', 'monthly', 90, 12, 1),
    ('no_answer_records', '', 'monthly', 90, 12, 1),
    ('sync_logs', '', 'monthly', 60, 12, 1);
