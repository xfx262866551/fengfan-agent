-- 000191_audit_20261207_schema_hardening.up.sql (任务221 / A127，对应 SQLite 000095)
-- ⚠️ IRREVERSIBLE: 本迁移在挂载外键前会物理清理 kb_document_acl_rules 中指向不存在知识库或文档的孤儿记录，
-- 上线前请按运维规范完成常规数据库备份。

-- 1. wiki_portals.tenant_id 升级为 BIGINT，对齐全局 uint64/BIGINT 租户主键口径
ALTER TABLE wiki_portals
    ALTER COLUMN tenant_id TYPE BIGINT;

-- 2. 清理孤儿文档级 ACL 规则并补齐 ON DELETE CASCADE 外键约束
DELETE FROM kb_document_acl_rules
WHERE NOT EXISTS (
    SELECT 1 FROM knowledge_bases kb WHERE kb.id = kb_document_acl_rules.knowledge_base_id
)
   OR NOT EXISTS (
    SELECT 1 FROM knowledges k WHERE k.id = kb_document_acl_rules.knowledge_id
);

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'fk_kb_doc_acl_kb'
    ) THEN
        ALTER TABLE kb_document_acl_rules
            ADD CONSTRAINT fk_kb_doc_acl_kb
            FOREIGN KEY (knowledge_base_id) REFERENCES knowledge_bases(id) ON DELETE CASCADE;
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'fk_kb_doc_acl_knowledge'
    ) THEN
        ALTER TABLE kb_document_acl_rules
            ADD CONSTRAINT fk_kb_doc_acl_knowledge
            FOREIGN KEY (knowledge_id) REFERENCES knowledges(id) ON DELETE CASCADE;
    END IF;
END $$;
