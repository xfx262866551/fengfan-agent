-- Migration: 000148_external_db_schema
-- Description: 外部库 Schema 探测结果与列白名单（阶段3 任务36）
--
-- 默认全部不可问（enabled=false）：客户的 OA 库通常有几十到几百张表，
-- 全开会让模型面对巨大 schema，既降低 NL2SQL 准确率，也扩大误查敏感数据的风险。
DO $$ BEGIN RAISE NOTICE '[Migration 000148] Creating external_db_tables/columns...'; END $$;

CREATE TABLE IF NOT EXISTS external_db_tables (
    id            VARCHAR(36) PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id     BIGINT NOT NULL,
    data_source_id VARCHAR(36) NOT NULL,
    table_name    VARCHAR(255) NOT NULL,
    schema_name   VARCHAR(128) NOT NULL DEFAULT '',
    table_comment TEXT NOT NULL DEFAULT '',
    enabled       BOOLEAN NOT NULL DEFAULT FALSE,
    row_estimate  BIGINT NOT NULL DEFAULT 0,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT uq_ext_table UNIQUE (data_source_id, schema_name, table_name)
);

CREATE INDEX IF NOT EXISTS idx_ext_tables_tenant ON external_db_tables(tenant_id, data_source_id);

CREATE TABLE IF NOT EXISTS external_db_columns (
    id             VARCHAR(36) PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id      BIGINT NOT NULL,
    data_source_id VARCHAR(36) NOT NULL,
    table_name     VARCHAR(255) NOT NULL,
    column_name    VARCHAR(255) NOT NULL,
    data_type      VARCHAR(64) NOT NULL DEFAULT '',
    column_comment TEXT NOT NULL DEFAULT '',
    business_name  VARCHAR(128) NOT NULL DEFAULT '',
    sensitive      BOOLEAN NOT NULL DEFAULT FALSE,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT uq_ext_column UNIQUE (data_source_id, table_name, column_name)
);

CREATE INDEX IF NOT EXISTS idx_ext_columns_tenant ON external_db_columns(tenant_id, data_source_id);
CREATE INDEX IF NOT EXISTS idx_ext_columns_sensitive ON external_db_columns(tenant_id, sensitive) WHERE sensitive;

COMMENT ON TABLE external_db_tables IS 'Discovered tables; enabled=FALSE means not queryable';
COMMENT ON TABLE external_db_columns IS 'Discovered columns with admin business names and sensitive flags';
COMMENT ON COLUMN external_db_columns.sensitive IS 'TRUE keeps the column out of prompts and rejects SQL mentioning it';

DO $$ BEGIN RAISE NOTICE '[Migration 000148] external_db schema tables ready.'; END $$;
