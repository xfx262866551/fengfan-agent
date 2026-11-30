-- 000082_kb_expiry_retrieval_policy.up.sql (任务177/A88，对应 versioned/000176)
-- 文档过期检索策略：remind_only（默认）/ demote / exclude。
-- 仅作用于检索排序与可见性，绝不删除 knowledges 行或底层文件。
-- 同步递增 internal/database/migration_sqlite_versioned_schema_test.go
-- expectedSQLiteMigrationVersion (81 -> 82)。
ALTER TABLE knowledge_bases
  ADD COLUMN expiry_retrieval_policy TEXT NOT NULL DEFAULT 'remind_only';
