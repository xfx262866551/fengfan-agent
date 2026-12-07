-- 000095_audit_20261207_schema_hardening.up.sql (任务221 / A127，对应 versioned/000191)
-- ⚠️ IRREVERSIBLE: 本迁移会收敛存量重复 status='running' 的评测记录为 failed，并清理 kb_document_acl_rules
-- 孤儿行后重建表补齐 ON DELETE CASCADE 外键。同步递增 expectedSQLiteMigrationVersion (94 -> 95)。

-- 1. 清理存量同租户重复 running 评测记录（仅保留最新一条），确保局部唯一索引一致生效（对齐 PG 000186）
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

-- 2. 补齐 workflow_definitions 发布触发器局部索引 WHERE deleted_at IS NULL（对齐 PG 000184）
DROP INDEX IF EXISTS idx_workflow_definitions_published_trigger;
CREATE INDEX IF NOT EXISTS idx_workflow_definitions_published_trigger
    ON workflow_definitions (is_published, trigger_type)
    WHERE deleted_at IS NULL;

-- 3. 清理 kb_document_acl_rules 孤儿行并通过标准重建表补齐 ON DELETE CASCADE 外键（对齐 PG 000191）
DELETE FROM kb_document_acl_rules
WHERE NOT EXISTS (
    SELECT 1 FROM knowledge_bases kb WHERE kb.id = kb_document_acl_rules.knowledge_base_id
)
   OR NOT EXISTS (
    SELECT 1 FROM knowledges k WHERE k.id = kb_document_acl_rules.knowledge_id
);

CREATE TABLE kb_document_acl_rules_new (
    id                   VARCHAR(36)  PRIMARY KEY,
    tenant_id            INTEGER      NOT NULL,
    knowledge_base_id    VARCHAR(36)  NOT NULL REFERENCES knowledge_bases(id) ON DELETE CASCADE,
    knowledge_id         VARCHAR(36)  NOT NULL REFERENCES knowledges(id) ON DELETE CASCADE,
    acl_mode             VARCHAR(24)  NOT NULL DEFAULT 'inherit',
    allowed_user_ids     TEXT         NOT NULL DEFAULT '[]',
    allowed_dept_ids     TEXT         NOT NULL DEFAULT '[]',
    allowed_external_ids TEXT         NOT NULL DEFAULT '[]',
    allowed_roles        TEXT         NOT NULL DEFAULT '[]',
    source_provider      VARCHAR(32)  NOT NULL DEFAULT '',
    external_doc_id      VARCHAR(255) NOT NULL DEFAULT '',
    updated_at           DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_at           DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP
);

INSERT INTO kb_document_acl_rules_new (
    id, tenant_id, knowledge_base_id, knowledge_id, acl_mode,
    allowed_user_ids, allowed_dept_ids, allowed_external_ids, allowed_roles,
    source_provider, external_doc_id, updated_at, created_at
)
SELECT
    id, tenant_id, knowledge_base_id, knowledge_id, acl_mode,
    allowed_user_ids, allowed_dept_ids, allowed_external_ids, allowed_roles,
    source_provider, external_doc_id, updated_at, created_at
FROM kb_document_acl_rules;

DROP TABLE kb_document_acl_rules;
ALTER TABLE kb_document_acl_rules_new RENAME TO kb_document_acl_rules;

CREATE UNIQUE INDEX IF NOT EXISTS uq_kb_doc_acl_knowledge
    ON kb_document_acl_rules (knowledge_base_id, knowledge_id);
CREATE INDEX IF NOT EXISTS idx_kb_doc_acl_mode
    ON kb_document_acl_rules (knowledge_base_id, acl_mode);
CREATE INDEX IF NOT EXISTS idx_kb_doc_acl_tenant
    ON kb_document_acl_rules (tenant_id);
CREATE INDEX IF NOT EXISTS idx_kb_doc_acl_ext_doc
    ON kb_document_acl_rules (knowledge_base_id, source_provider, external_doc_id);
