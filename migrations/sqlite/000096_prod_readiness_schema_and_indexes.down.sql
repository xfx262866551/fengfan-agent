-- 000096_prod_readiness_schema_and_indexes.down.sql (任务229 回滚脚本)
DROP INDEX IF EXISTS idx_agent_shares_agent_org;
DROP INDEX IF EXISTS idx_kb_shares_kb_org;
DROP INDEX IF EXISTS idx_organizations_invite_code;
