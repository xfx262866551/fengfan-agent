-- Migration: 000154_org_structure
-- Description: 组织架构与知识库授权底座（阶段 1d / 任务 54，A49①②）
-- 出处：docs/enterprise/specs/阶段1d-组织架构与知识库授权（design D1/D5/D6）
--
-- 内容：
--   1) tenants 单一根租户唯一约束（公司 = 唯一根租户，部门 = 子租户）
--   2) kb_access_grants 表（借调 borrow / 分享 share / 再分配 assign 统一授权，design D5）
--   3) department_join_requests 表（部门加入申请与审批，design D6）
--
-- 注意：本迁移只落库结构，不改运行行为；所有新功能由 enterprise.org_structure
-- 开关（默认 false）控制，接线在任务 55+。
DO $$ BEGIN RAISE NOTICE '[Migration 000154] Starting org structure setup...'; END $$;

-- 1) 单一根租户约束（A49②：公司内有且仅有 1 个主租户）
--
-- 三套迁移（versioned / sqlite / mysql）对同一约束用了三种写法，差异是数据库
-- 能力所致，将来加第四种数据库时先看这里：
--   - PostgreSQL 支持部分唯一索引，直接索引常量 (1) 并限定 WHERE；
--   - SQLite 的部分唯一索引不允许纯常量表达式（"expressions that may not
--     consist entirely of constant values"），所以用 COALESCE(parent_id, -1)
--     引用列绕开限制——命中 WHERE 的行表达式恒为 -1，唯一性等价于"最多一行"；
--   - MySQL 没有部分唯一索引，改用生成列 is_root_tenant（根租户为 1、
--     其余为 NULL；唯一索引对 NULL 不去重），见 mysql/000062。
-- 谓词带 deleted_at IS NULL：tenants 是 GORM 软删除，被删的旧根租户
-- 不能挡住新根租户。
--
-- 三级租户（部门再挂部门）是跨行引用，索引拦不住，由应用层校验
-- （tenantService.validateTenantParentHierarchy，design D1）。
DO $$ BEGIN RAISE NOTICE '[Migration 000154] Adding unique single-root index on tenants...'; END $$;

CREATE UNIQUE INDEX IF NOT EXISTS uq_tenants_single_root
    ON tenants((1)) WHERE parent_id IS NULL AND deleted_at IS NULL;

-- 2) 统一授权表（design D5）：三种来源在检索时的效果完全一样（"这个人能看这个库"），
--    一张表让 buildSearchTargets 一次查询搞定，不分表。
DO $$ BEGIN RAISE NOTICE '[Migration 000154] Creating table: kb_access_grants'; END $$;
CREATE TABLE IF NOT EXISTS kb_access_grants (
    id VARCHAR(36) PRIMARY KEY DEFAULT uuid_generate_v4(),
    kb_id VARCHAR(36) NOT NULL REFERENCES knowledge_bases(id) ON DELETE CASCADE,
    -- 授权来源：borrow=借调, share=个人库分享, assign=借到本部门后的再分配
    grant_kind VARCHAR(16) NOT NULL,
    -- 授予对象（二选一）：借给个人 / 借到部门
    grantee_user_id VARCHAR(36),
    grantee_tenant_id BIGINT,
    -- 权限级别：本期只有只读
    access_level VARCHAR(16) NOT NULL DEFAULT 'read',
    -- 有效期：NULL 表示永久（借调天数最小 1 天、最大永久）
    expires_at TIMESTAMPTZ,
    -- 二次转授禁令：非 NULL 表示本授权来自另一条授权，禁止再转
    parent_grant_id VARCHAR(36),
    -- 授权人 / 审批人（借调场景 approved_by = 部门管理者）
    granted_by VARCHAR(36) NOT NULL,
    approved_by VARCHAR(36),
    status VARCHAR(16) NOT NULL DEFAULT 'active',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    revoked_at TIMESTAMPTZ,
    -- 授予对象必须二选一（不能都空，也不能都填）
    CONSTRAINT ck_kb_access_grants_grantee CHECK (
        (CASE WHEN grantee_user_id IS NOT NULL THEN 1 ELSE 0 END)
      + (CASE WHEN grantee_tenant_id IS NOT NULL THEN 1 ELSE 0 END) = 1
    ),
    CONSTRAINT ck_kb_access_grants_kind CHECK (grant_kind IN ('borrow', 'share', 'assign')),
    CONSTRAINT ck_kb_access_grants_status CHECK (status IN ('active', 'revoked', 'expired'))
);
CREATE INDEX IF NOT EXISTS idx_kb_access_grants_grantee_user
    ON kb_access_grants(grantee_user_id, status);
CREATE INDEX IF NOT EXISTS idx_kb_access_grants_grantee_tenant
    ON kb_access_grants(grantee_tenant_id, status);
CREATE INDEX IF NOT EXISTS idx_kb_access_grants_kb
    ON kb_access_grants(kb_id, status);
CREATE INDEX IF NOT EXISTS idx_kb_access_grants_parent
    ON kb_access_grants(parent_grant_id);

COMMENT ON TABLE kb_access_grants IS
    'Unified KB access grants: borrow (department KB), share (personal KB), assign (re-assignment after borrow-to-department); feeds buildSearchTargets (A59)';
COMMENT ON COLUMN kb_access_grants.grant_kind IS 'borrow / share / assign';
COMMENT ON COLUMN kb_access_grants.expires_at IS 'Grant expiry; NULL = permanent';
COMMENT ON COLUMN kb_access_grants.parent_grant_id IS 'Non-NULL means this grant derives from another grant; re-granting is forbidden (A57③④)';
COMMENT ON COLUMN kb_access_grants.status IS 'active / revoked / expired';

-- 3) 部门加入申请与审批（design D6）。
--    注意：organization_join_requests 是「共享空间」的，与部门无关，本期不动。
DO $$ BEGIN RAISE NOTICE '[Migration 000154] Creating table: department_join_requests'; END $$;
CREATE TABLE IF NOT EXISTS department_join_requests (
    id VARCHAR(36) PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id VARCHAR(36) NOT NULL,
    dept_tenant_id BIGINT NOT NULL,
    reason TEXT,
    status VARCHAR(16) NOT NULL DEFAULT 'pending',
    reviewed_by VARCHAR(36),
    reviewed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT ck_department_join_requests_status CHECK (status IN ('pending', 'approved', 'rejected'))
);
-- 同一用户对同一部门同时只允许一条待审批申请（拒绝后可重新申请，A51⑤）
CREATE UNIQUE INDEX IF NOT EXISTS uq_department_join_requests_pending
    ON department_join_requests(user_id, dept_tenant_id) WHERE status = 'pending';
CREATE INDEX IF NOT EXISTS idx_department_join_requests_dept_status
    ON department_join_requests(dept_tenant_id, status);
CREATE INDEX IF NOT EXISTS idx_department_join_requests_user
    ON department_join_requests(user_id, status);

COMMENT ON TABLE department_join_requests IS
    'Department join requests: new users start department-less and apply to a department sub-tenant (A51)';
COMMENT ON COLUMN department_join_requests.status IS 'pending / approved / rejected';

DO $$ BEGIN RAISE NOTICE '[Migration 000154] org structure ready.'; END $$;
