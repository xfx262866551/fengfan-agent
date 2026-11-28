-- 000079_custom_agent_visibility.up.sql (任务171/A67，对应 versioned/000173)
-- 自定义智能体「个人私密 / 部门共享」可见性。
-- 存量自定义智能体默认落 'department'，保证现有部门共享智能体不凭空消失；
-- 内置智能体（is_builtin = 1）恒视为全局可见，不受 private 过滤。
-- 同步递增 internal/database/migration_sqlite_versioned_schema_test.go
-- expectedSQLiteMigrationVersion (78 -> 79)。
ALTER TABLE custom_agents ADD COLUMN visibility VARCHAR(32) NOT NULL DEFAULT 'department';

CREATE INDEX IF NOT EXISTS idx_custom_agents_tenant_visibility_creator
    ON custom_agents (tenant_id, visibility, created_by);
