-- 000191_audit_20261207_schema_hardening.down.sql
-- 注意：仅回退外键约束与列类型；up.sql 中已清理的孤儿 kb_document_acl_rules 行不伪造恢复。

ALTER TABLE kb_document_acl_rules DROP CONSTRAINT IF EXISTS fk_kb_doc_acl_knowledge;
ALTER TABLE kb_document_acl_rules DROP CONSTRAINT IF EXISTS fk_kb_doc_acl_kb;

ALTER TABLE wiki_portals
    ALTER COLUMN tenant_id TYPE INTEGER;
