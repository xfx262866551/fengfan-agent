-- 任务157（A83）：用户令牌吊销水位列（SQLite 版，对应 versioned/000171）。
-- 同步递增 internal/database/migration_sqlite_versioned_schema_test.go expectedSQLiteMigrationVersion (76 -> 77)。
ALTER TABLE users ADD COLUMN tokens_revoked_after DATETIME;
