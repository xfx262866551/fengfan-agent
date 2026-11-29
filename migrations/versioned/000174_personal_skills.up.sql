-- 000174_personal_skills.up.sql (任务172/A67: 纯指令型个人 Skill)
--
-- 员工自建的纯 Markdown 指令技能：仅本人可见可改，绝不进沙箱镜像、
-- 不落文件系统、不执行脚本。命名字段做部分唯一索引（deleted_at IS NULL），
-- 保证同一用户未删除的技能不重名。

CREATE TABLE IF NOT EXISTS personal_skills (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    name VARCHAR(64) NOT NULL,
    description VARCHAR(1024) NOT NULL DEFAULT '',
    instructions TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMPTZ
);

-- 同一用户未删除的个人技能不重名（软删后名字可复用）。
CREATE UNIQUE INDEX IF NOT EXISTS uq_personal_skills_tenant_user_name
    ON personal_skills (tenant_id, user_id, name)
    WHERE deleted_at IS NULL;

-- 运行期按 (tenant_id, user_id, enabled) 取启用中的个人技能。
CREATE INDEX IF NOT EXISTS idx_personal_skills_tenant_user_enabled
    ON personal_skills (tenant_id, user_id, enabled);

COMMENT ON TABLE personal_skills IS '任务172/A67：员工自建纯指令型个人技能，仅本人可见，不进沙箱镜像';
