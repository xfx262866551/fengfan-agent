-- 000090_s1_s4_audit_remediation.up.sql (S1–S4 审计修复，与 PostgreSQL 000186 对齐)
-- 同步递增 internal/database/migration_sqlite_versioned_schema_test.go expectedSQLiteMigrationVersion (89 -> 90)。

-- 1. S1: workflow_definitions 记录发布人，workflow_runs 冻结图快照
ALTER TABLE workflow_definitions ADD COLUMN published_by VARCHAR(36) NOT NULL DEFAULT '';
UPDATE workflow_definitions SET published_by = created_by WHERE is_published = 1 AND published_by = '' AND created_by <> '';

ALTER TABLE workflow_runs ADD COLUMN graph_snapshot TEXT NOT NULL DEFAULT '{"nodes":[],"edges":[]}';

-- 2. S3: tenant_api_keys 创建人与 api_key_usage_records 对账关联字段
ALTER TABLE tenant_api_keys ADD COLUMN created_by VARCHAR(36) NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_tenant_api_keys_created_by ON tenant_api_keys (created_by);

ALTER TABLE api_key_usage_records ADD COLUMN session_id VARCHAR(64) NOT NULL DEFAULT '';
ALTER TABLE api_key_usage_records ADD COLUMN request_id VARCHAR(64) NOT NULL DEFAULT '';
ALTER TABLE api_key_usage_records ADD COLUMN is_estimated INTEGER NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS idx_api_key_usage_request_id ON api_key_usage_records (request_id);

-- 3. S2: 评测同租户 running 局部唯一索引（建唯一索引前先幂等收敛存量同租户重复 running 行，防止从 <90 升级时变 dirty）
UPDATE eval_deep_runs
SET status = 'failed',
    error_message = 'superseded before unique running lock migration',
    finished_at = COALESCE(finished_at, CURRENT_TIMESTAMP)
WHERE status = 'running'
  AND rowid NOT IN (
      SELECT latest.rid FROM (
          SELECT rowid AS rid,
                 ROW_NUMBER() OVER (PARTITION BY tenant_id ORDER BY created_at DESC, rowid DESC) AS rn
          FROM eval_deep_runs
          WHERE status = 'running'
      ) AS latest
      WHERE latest.rn = 1
  );

CREATE UNIQUE INDEX IF NOT EXISTS uq_eval_deep_runs_tenant_running
    ON eval_deep_runs (tenant_id) WHERE status = 'running';

UPDATE eval_runs
SET status = 'failed',
    error_message = 'superseded before unique running lock migration',
    finished_at = COALESCE(finished_at, CURRENT_TIMESTAMP)
WHERE status = 'running'
  AND id NOT IN (
      SELECT latest.id FROM (
          SELECT id,
                 ROW_NUMBER() OVER (PARTITION BY tenant_id ORDER BY created_at DESC, id DESC) AS rn
          FROM eval_runs
          WHERE status = 'running'
      ) AS latest
      WHERE latest.rn = 1
  );

CREATE UNIQUE INDEX IF NOT EXISTS uq_eval_runs_tenant_running
    ON eval_runs (tenant_id) WHERE status = 'running';
