-- 000186_s1_s4_audit_remediation.up.sql (S1–S4 审计修复：执行身份、运行图快照、API Key 归属与计量关联、评测运行唯一锁，对应 sqlite/000090)

-- 1. S1: workflow_definitions 记录发布人，Cron/Webhook 按发布人身份运行并校验在职状态
ALTER TABLE workflow_definitions
    ADD COLUMN IF NOT EXISTS published_by VARCHAR(36) NOT NULL DEFAULT '';

UPDATE workflow_definitions
SET published_by = created_by
WHERE is_published = TRUE AND published_by = '' AND created_by <> '';

-- 2. S1: workflow_runs 冻结启动时的流程图快照，避免审批暂停期间编辑定义破坏续跑
ALTER TABLE workflow_runs
    ADD COLUMN IF NOT EXISTS graph_snapshot JSONB NOT NULL DEFAULT '{"nodes":[],"edges":[]}'::jsonb;

-- 3. S3: tenant_api_keys 记录创建人，支持离职/调岗秒级级联吊销与私有智能体属主校验
ALTER TABLE tenant_api_keys
    ADD COLUMN IF NOT EXISTS created_by VARCHAR(36) NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_tenant_api_keys_created_by
    ON tenant_api_keys (created_by);

-- 4. S3: api_key_usage_records 放宽 agent_id 长度并增加 session_id / request_id / is_estimated 对账关联列
ALTER TABLE api_key_usage_records
    ALTER COLUMN agent_id TYPE VARCHAR(128);

ALTER TABLE api_key_usage_records
    ADD COLUMN IF NOT EXISTS session_id VARCHAR(64) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS request_id VARCHAR(64) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS is_estimated BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX IF NOT EXISTS idx_api_key_usage_request_id
    ON api_key_usage_records (request_id);

-- 5. S2: 评测运行表按租户加活跃 running 局部唯一索引，防止并发先查后插竞态
UPDATE eval_deep_runs
SET status = 'failed',
    error_message = 'superseded before unique running lock migration',
    finished_at = COALESCE(finished_at, NOW())
WHERE status = 'running'
  AND id NOT IN (
      SELECT DISTINCT ON (tenant_id) id
      FROM eval_deep_runs
      WHERE status = 'running'
      ORDER BY tenant_id, created_at DESC
  );

CREATE UNIQUE INDEX IF NOT EXISTS uq_eval_deep_runs_tenant_running
    ON eval_deep_runs (tenant_id)
    WHERE status = 'running';

UPDATE eval_runs
SET status = 'failed',
    error_message = 'superseded before unique running lock migration',
    finished_at = COALESCE(finished_at, NOW())
WHERE status = 'running'
  AND id NOT IN (
      SELECT DISTINCT ON (tenant_id) id
      FROM eval_runs
      WHERE status = 'running'
      ORDER BY tenant_id, created_at DESC
  );

CREATE UNIQUE INDEX IF NOT EXISTS uq_eval_runs_tenant_running
    ON eval_runs (tenant_id)
    WHERE status = 'running';
