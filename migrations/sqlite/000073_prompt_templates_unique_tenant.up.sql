-- 任务154返工（P1-3 / SQLite 版，对应 versioned/000167）：
-- 将 prompt_templates_library 唯一索引扩展为包含 tenant_id。
-- 同步更新 internal/database/migration_sqlite_versioned_schema_test.go 的
-- expectedSQLiteMigrationVersion（72 -> 73）。

DROP INDEX IF EXISTS uq_prompt_templates_library_title;

CREATE UNIQUE INDEX IF NOT EXISTS uq_prompt_templates_library_title
    ON prompt_templates_library (
        tenant_id,
        scope,
        COALESCE(department_tenant_id, 0),
        COALESCE(owner_user_id, ''),
        lower(title)
    )
    WHERE deleted_at IS NULL;
