-- Migration: 000056_external_db_schema
-- Description: 外部库 Schema 探测结果（SQLite 版，对应 versioned/000148）
CREATE TABLE IF NOT EXISTS external_db_tables (
    id             VARCHAR(36) PRIMARY KEY,
    tenant_id      BIGINT NOT NULL,
    data_source_id VARCHAR(36) NOT NULL,
    table_name     VARCHAR(255) NOT NULL,
    schema_name    VARCHAR(128) NOT NULL DEFAULT '',
    table_comment  TEXT NOT NULL DEFAULT '',
    enabled        INTEGER NOT NULL DEFAULT 0,
    row_estimate   INTEGER NOT NULL DEFAULT 0,
    created_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (data_source_id, schema_name, table_name)
);

CREATE INDEX IF NOT EXISTS idx_ext_tables_tenant
    ON external_db_tables(tenant_id, data_source_id);

CREATE TABLE IF NOT EXISTS external_db_columns (
    id             VARCHAR(36) PRIMARY KEY,
    tenant_id      BIGINT NOT NULL,
    data_source_id VARCHAR(36) NOT NULL,
    table_name     VARCHAR(255) NOT NULL,
    column_name    VARCHAR(255) NOT NULL,
    data_type      VARCHAR(64) NOT NULL DEFAULT '',
    column_comment TEXT NOT NULL DEFAULT '',
    business_name  VARCHAR(128) NOT NULL DEFAULT '',
    sensitive      INTEGER NOT NULL DEFAULT 0,
    created_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (data_source_id, table_name, column_name)
);

CREATE INDEX IF NOT EXISTS idx_ext_columns_tenant
    ON external_db_columns(tenant_id, data_source_id);
CREATE INDEX IF NOT EXISTS idx_ext_columns_sensitive
    ON external_db_columns(tenant_id, sensitive);
