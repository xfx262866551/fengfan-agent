-- 000093_member_avatar_variant.up.sql (任务209/A115，对应 versioned/000189)
-- 同步递增 internal/database/migration_sqlite_versioned_schema_test.go expectedSQLiteMigrationVersion (92 -> 93)。

ALTER TABLE users ADD COLUMN avatar_variant VARCHAR(64) NOT NULL DEFAULT '';
