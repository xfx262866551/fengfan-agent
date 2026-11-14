-- Migration: 000147_external_data_sources
-- Description: 外部数据源（OA 只读直连，阶段3 任务31）
--
-- 密码只以 AES-256 密文形态存在（password_cipher）：应用层用 SYSTEM_AES_KEY
-- 解密，接口永不回显明文，日志走 log_sanitize。之所以不存明文，是因为
-- 数据源表会被备份、被导出、被 DBA 查看——明文密码等于把客户 OA 库交出去。
DO $$ BEGIN RAISE NOTICE '[Migration 000147] Creating external_data_sources...'; END $$;

CREATE TABLE IF NOT EXISTS external_data_sources (
    id                VARCHAR(36) PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id         BIGINT NOT NULL,
    name              VARCHAR(128) NOT NULL,
    driver            VARCHAR(16) NOT NULL,
    host              VARCHAR(255) NOT NULL,
    port              INT NOT NULL,
    database_name     VARCHAR(128) NOT NULL,
    username          VARCHAR(128) NOT NULL,
    password_cipher   TEXT NOT NULL DEFAULT '',
    tls_mode          VARCHAR(32) NOT NULL DEFAULT '',
    -- 最近一次 Schema 探测时间（NULL = 从未探测）
    schema_scanned_at TIMESTAMPTZ,
    -- 默认不启用：新接入的数据源必须先通过只读校验再由管理员开启
    enabled           BOOLEAN NOT NULL DEFAULT FALSE,
    last_test_at      TIMESTAMPTZ,
    last_test_ok      BOOLEAN,
    last_test_error   TEXT NOT NULL DEFAULT '',
    created_at        TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at        TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_external_data_sources_tenant
    ON external_data_sources(tenant_id) WHERE deleted_at IS NULL;

COMMENT ON TABLE external_data_sources IS 'External read-only databases (customer OA); phase 3 task 31';
COMMENT ON COLUMN external_data_sources.driver IS 'mysql / postgres / sqlserver';
COMMENT ON COLUMN external_data_sources.password_cipher IS 'AES-256 ciphertext; plaintext is never stored, returned or logged';
COMMENT ON COLUMN external_data_sources.enabled IS 'FALSE until a read-only credential check passes and an admin enables it';
COMMENT ON COLUMN external_data_sources.last_test_ok IS 'Result of the last connection+read-only test';

DO $$ BEGIN RAISE NOTICE '[Migration 000147] external_data_sources ready.'; END $$;
