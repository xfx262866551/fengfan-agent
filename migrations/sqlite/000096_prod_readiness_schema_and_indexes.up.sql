-- 000096_prod_readiness_schema_and_indexes.up.sql (任务229: PROD-P0-04 / PROD-P0-05 / PROD-P1-16，对应 versioned/000192)
-- 同步递增 expectedSQLiteMigrationVersion (95 -> 96)。

-- 1. 幂等收敛 organizations / kb_shares / agent_shares 中存量活跃（deleted_at IS NULL）重复记录，确保局部唯一索引平滑建立
UPDATE organizations
SET invite_code = NULL
WHERE invite_code = '' AND deleted_at IS NULL;

UPDATE organizations
SET deleted_at = CURRENT_TIMESTAMP
WHERE invite_code IS NOT NULL
  AND deleted_at IS NULL
  AND rowid NOT IN (
      SELECT keep.rid FROM (
          SELECT rowid AS rid,
                 ROW_NUMBER() OVER (
                     PARTITION BY invite_code
                     ORDER BY updated_at DESC, created_at DESC, rowid DESC
                 ) AS rn
          FROM organizations
          WHERE invite_code IS NOT NULL AND deleted_at IS NULL
      ) AS keep
      WHERE keep.rn = 1
  );

UPDATE kb_shares
SET deleted_at = CURRENT_TIMESTAMP
WHERE deleted_at IS NULL
  AND rowid NOT IN (
      SELECT keep.rid FROM (
          SELECT rowid AS rid,
                 ROW_NUMBER() OVER (
                     PARTITION BY knowledge_base_id, organization_id
                     ORDER BY updated_at DESC, created_at DESC, rowid DESC
                 ) AS rn
          FROM kb_shares
          WHERE deleted_at IS NULL
      ) AS keep
      WHERE keep.rn = 1
  );

UPDATE agent_shares
SET deleted_at = CURRENT_TIMESTAMP
WHERE deleted_at IS NULL
  AND rowid NOT IN (
      SELECT keep.rid FROM (
          SELECT rowid AS rid,
                 ROW_NUMBER() OVER (
                     PARTITION BY agent_id, source_tenant_id, organization_id
                     ORDER BY updated_at DESC, created_at DESC, rowid DESC
                 ) AS rn
          FROM agent_shares
          WHERE deleted_at IS NULL
      ) AS keep
      WHERE keep.rn = 1
  );

-- 2. 补齐与 PostgreSQL 000012_organizations 对齐的三张局部唯一索引
CREATE UNIQUE INDEX IF NOT EXISTS idx_organizations_invite_code
    ON organizations(invite_code) WHERE invite_code IS NOT NULL AND deleted_at IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS idx_kb_shares_kb_org
    ON kb_shares(knowledge_base_id, organization_id) WHERE deleted_at IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_shares_agent_org
    ON agent_shares(agent_id, source_tenant_id, organization_id) WHERE deleted_at IS NULL;
