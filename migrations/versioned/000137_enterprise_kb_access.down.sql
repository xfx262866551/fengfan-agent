-- Migration: 000137_enterprise_kb_access (down)
-- 回滚顺序与 up 相反：先计量与审批（业务表），再 KB 列，再映射表
DO $$ BEGIN RAISE NOTICE '[Migration 000137 down] Rolling back enterprise kb access...'; END $$;

DROP TABLE IF EXISTS llm_usage;
DROP TABLE IF EXISTS kb_access_requests;
DROP INDEX IF EXISTS idx_knowledge_bases_data_level;
DROP INDEX IF EXISTS idx_knowledge_bases_hierarchy;
ALTER TABLE knowledge_bases DROP COLUMN IF EXISTS data_level;
ALTER TABLE knowledge_bases DROP COLUMN IF EXISTS hierarchy;
DROP TABLE IF EXISTS external_org_nodes;
DROP TABLE IF EXISTS external_identities;

DO $$ BEGIN RAISE NOTICE '[Migration 000137 down] Rollback completed.'; END $$;
