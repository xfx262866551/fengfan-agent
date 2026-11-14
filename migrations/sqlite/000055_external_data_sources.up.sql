-- Migration: 000055_external_data_sources
-- Description: 外部数据源（SQLite 版，对应 versioned/000147）
CREATE TABLE IF NOT EXISTS external_data_sources (
    id                VARCHAR(36) PRIMARY KEY,
    tenant_id         BIGINT NOT NULL,
    name              VARCHAR(128) NOT NULL,
    driver            VARCHAR(16) NOT NULL,
    host              VARCHAR(255) NOT NULL,
    port              INTEGER NOT NULL,
    database_name     VARCHAR(128) NOT NULL,
    username          VARCHAR(128) NOT NULL,
    password_cipher   TEXT NOT NULL DEFAULT '',
    tls_mode          VARCHAR(32) NOT NULL DEFAULT '',
    schema_scanned_at DATETIME,
    enabled           INTEGER NOT NULL DEFAULT 0,
    last_test_at      DATETIME,
    last_test_ok      INTEGER,
    last_test_error   TEXT NOT NULL DEFAULT '',
    created_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at        DATETIME
);

CREATE INDEX IF NOT EXISTS idx_external_data_sources_tenant
    ON external_data_sources(tenant_id);
