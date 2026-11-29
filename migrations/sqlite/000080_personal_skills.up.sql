-- 000080_personal_skills.up.sql (任务172/A67，对应 versioned/000174)
-- 纯指令型个人 Skill：员工自建，仅本人可见可改，绝不进沙箱镜像、不执行脚本。
-- 同步递增 internal/database/migration_sqlite_versioned_schema_test.go
-- expectedSQLiteMigrationVersion (79 -> 80)。
CREATE TABLE IF NOT EXISTS personal_skills (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id INTEGER NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    name VARCHAR(64) NOT NULL,
    description VARCHAR(1024) NOT NULL DEFAULT '',
    instructions TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT 1,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    deleted_at DATETIME
);

-- 同一用户未删除的个人技能不重名（软删后名字可复用）。
CREATE UNIQUE INDEX IF NOT EXISTS uq_personal_skills_tenant_user_name
    ON personal_skills (tenant_id, user_id, name)
    WHERE deleted_at IS NULL;

-- 运行期按 (tenant_id, user_id, enabled) 取启用中的个人技能。
CREATE INDEX IF NOT EXISTS idx_personal_skills_tenant_user_enabled
    ON personal_skills (tenant_id, user_id, enabled);
