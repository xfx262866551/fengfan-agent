-- 任务54：组织架构与知识库授权底座（MySQL 版，对应 sqlite/000062 与 versioned/000154）。
-- 出处：docs/enterprise/specs/阶段1d-组织架构与知识库授权（design D1/D5/D6）。
--
-- 注意：截至本迁移，DB_DRIVER=mysql 尚未接线（见 migrations/mysql/README.md），
-- 本文件不会被 initDatabase() 执行；保留它是为了让 MySQL schema 与 SQLite/
-- PostgreSQL 演进保持一致，接线时可直接纳入增量序列。
--
-- 单一根租户约束三套写法差异说明（将来加第四种数据库时先看这段）：
--   - PostgreSQL 用部分唯一索引索引常量 (1)（见 versioned/000154）；
--   - SQLite 的部分唯一索引不允许纯常量表达式，用 COALESCE(parent_id, -1)
--     引用列绕开限制（见 sqlite/000062）；
--   - MySQL 没有部分唯一索引，本迁移改用生成列 is_root_tenant：
--     活着的根租户（parent_id IS NULL 且未软删）表达式为 1，其余为 NULL；
--     MySQL 唯一索引对 NULL 不去重，因此等价于"最多一个活着的根租户"。
-- 三级租户（部门再挂部门）是跨行引用，索引拦不住，由应用层校验
-- （tenantService.validateTenantParentHierarchy，design D1）。
--
-- 本迁移只落库结构，不改运行行为；所有新功能由 enterprise.org_structure
-- 开关（默认 false）控制，接线在任务 55+。

ALTER TABLE tenants
    ADD COLUMN is_root_tenant TINYINT
        GENERATED ALWAYS AS (CASE WHEN parent_id IS NULL AND deleted_at IS NULL THEN 1 ELSE NULL END) STORED;

CREATE UNIQUE INDEX uq_tenants_single_root ON tenants(is_root_tenant);

-- 统一授权表（design D5）：借调 borrow / 分享 share / 再分配 assign。
-- 三种来源在检索时的效果完全一样（"这个人能看这个库"），一张表让
-- buildSearchTargets 一次查询搞定，不分表。
CREATE TABLE kb_access_grants (
    id VARCHAR(36) PRIMARY KEY,
    kb_id VARCHAR(36) NOT NULL,
    -- 授权来源：borrow=借调, share=个人库分享, assign=借到本部门后的再分配
    grant_kind VARCHAR(16) NOT NULL,
    -- 授予对象（二选一）：借给个人 / 借到部门
    grantee_user_id VARCHAR(36),
    grantee_tenant_id BIGINT,
    -- 权限级别：本期只有只读
    access_level VARCHAR(16) NOT NULL DEFAULT 'read',
    -- 有效期：NULL 表示永久（借调天数最小 1 天、最大永久）
    expires_at TIMESTAMP NULL DEFAULT NULL,
    -- 二次转授禁令：非 NULL 表示本授权来自另一条授权，禁止再转
    parent_grant_id VARCHAR(36),
    -- 授权人 / 审批人（借调场景 approved_by = 部门管理者）
    granted_by VARCHAR(36) NOT NULL,
    approved_by VARCHAR(36),
    status VARCHAR(16) NOT NULL DEFAULT 'active',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    revoked_at TIMESTAMP NULL DEFAULT NULL,
    -- 授予对象必须二选一（不能都空，也不能都填）；CHECK 需 MySQL 8.0.16+，
    -- 更早版本解析但忽略，应用层仍会校验
    CHECK (
        (CASE WHEN grantee_user_id IS NOT NULL THEN 1 ELSE 0 END)
      + (CASE WHEN grantee_tenant_id IS NOT NULL THEN 1 ELSE 0 END) = 1
    ),
    CHECK (grant_kind IN ('borrow', 'share', 'assign')),
    CHECK (status IN ('active', 'revoked', 'expired')),
    KEY idx_kb_access_grants_grantee_user (grantee_user_id, status),
    KEY idx_kb_access_grants_grantee_tenant (grantee_tenant_id, status),
    KEY idx_kb_access_grants_kb (kb_id, status),
    KEY idx_kb_access_grants_parent (parent_grant_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='Unified KB access grants: borrow/share/assign; feeds buildSearchTargets (A59)';

-- 部门加入申请与审批（design D6）。
-- 注意：organization_join_requests 是「共享空间」的，与部门无关，本期不动。
CREATE TABLE department_join_requests (
    id VARCHAR(36) PRIMARY KEY,
    user_id VARCHAR(36) NOT NULL,
    dept_tenant_id BIGINT NOT NULL,
    reason TEXT,
    status VARCHAR(16) NOT NULL DEFAULT 'pending',
    reviewed_by VARCHAR(36),
    reviewed_at TIMESTAMP NULL DEFAULT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK (status IN ('pending', 'approved', 'rejected')),
    KEY idx_department_join_requests_dept_status (dept_tenant_id, status),
    KEY idx_department_join_requests_user (user_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='Department join requests: new users apply to a department sub-tenant (A51)';

-- 同一用户对同一部门同时只允许一条待审批申请（拒绝后可重新申请，A51⑤）
CREATE UNIQUE INDEX uq_department_join_requests_pending
    ON department_join_requests(user_id, dept_tenant_id, (CASE WHEN status = 'pending' THEN 1 ELSE NULL END));
