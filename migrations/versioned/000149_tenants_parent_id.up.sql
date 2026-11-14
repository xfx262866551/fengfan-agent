-- Migration: 000149_tenants_parent_id
-- Description: 租户层级（部门 = 子租户）落到 tenants 表本身
--
-- 背景：design D1 定的是"部门 = 子租户"，但层级此前只存在
-- external_org_nodes.parent_external_dept_id 里。后果：手工建的部门
-- （不走钉钉同步）没有父子关系，"按部门汇总用量"这类报表只能靠
-- external_org_nodes 反查，非同步场景直接失效。
--
-- parent_id 为 NULL 表示顶层（根租户）。
DO $$ BEGIN RAISE NOTICE '[Migration 000149] Adding tenants.parent_id...'; END $$;

ALTER TABLE tenants
    ADD COLUMN IF NOT EXISTS parent_id BIGINT NULL;

CREATE INDEX IF NOT EXISTS idx_tenants_parent_id ON tenants(parent_id);

COMMENT ON COLUMN tenants.parent_id IS
    'Parent workspace for department-as-sub-tenant hierarchy; NULL = top level';

DO $$ BEGIN RAISE NOTICE '[Migration 000149] tenants.parent_id ready.'; END $$;
