-- Migration: 000155_kb_borrow_requests
-- Description: 借调申请队列（阶段 1d / 任务63，A56）
-- 出处：docs/enterprise/specs/阶段1d-组织架构与知识库授权（design D5）
--
-- kb_access_grants（000154）承载【授权结果】；本表承载【申请与审批队列】：
-- 员工批量提交（每库一行，batch_id 分组）→ 部门管理者批准/拒绝 → 批准时
-- 写入 kb_access_grants（target=self/department）。
-- 分享（share）无申请环节：库主直接建 grant，不走本表。
DO $$ BEGIN RAISE NOTICE '[Migration 000155] Creating table: kb_borrow_requests'; END $$;

CREATE TABLE IF NOT EXISTS kb_borrow_requests (
    id VARCHAR(36) PRIMARY KEY DEFAULT uuid_generate_v4(),
    -- 批量申请分组：一次勾选多个库 = 同一 batch_id 的多行（A56②）
    batch_id VARCHAR(36) NOT NULL,
    kb_id VARCHAR(36) NOT NULL REFERENCES knowledge_bases(id) ON DELETE CASCADE,
    requester_user_id VARCHAR(36) NOT NULL,
    -- 库所属部门（审批队列归属）
    owner_tenant_id BIGINT NOT NULL,
    -- 借调天数：NULL = 永久；最小 1（A56①）。批准时可由管理者调整。
    days INTEGER NULL,
    reason TEXT,
    status VARCHAR(16) NOT NULL DEFAULT 'pending',
    -- 批准时确定的去向（仅部门管理者能选，A56④⑤）：self=只给申请人 / department=借到本部门
    target VARCHAR(16),
    reviewed_by VARCHAR(36),
    reviewed_at TIMESTAMPTZ,
    -- 批准后生成的授权行（kb_access_grants.id），取消授权时同步回填状态
    grant_id VARCHAR(36),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT ck_kb_borrow_requests_status CHECK (status IN ('pending', 'approved', 'rejected')),
    CONSTRAINT ck_kb_borrow_requests_target CHECK (target IS NULL OR target IN ('self', 'department'))
);
-- 同一用户对同一库同时只有一条待审批申请
CREATE UNIQUE INDEX IF NOT EXISTS uq_kb_borrow_requests_pending
    ON kb_borrow_requests(kb_id, requester_user_id) WHERE status = 'pending';
CREATE INDEX IF NOT EXISTS idx_kb_borrow_requests_owner_status
    ON kb_borrow_requests(owner_tenant_id, status);
CREATE INDEX IF NOT EXISTS idx_kb_borrow_requests_batch ON kb_borrow_requests(batch_id);
CREATE INDEX IF NOT EXISTS idx_kb_borrow_requests_requester
    ON kb_borrow_requests(requester_user_id, status);

COMMENT ON TABLE kb_borrow_requests IS
    'Department-KB borrow request queue; approval writes kb_access_grants (A56)';
COMMENT ON COLUMN kb_borrow_requests.days IS 'Borrow duration in days; NULL = permanent, minimum 1';
COMMENT ON COLUMN kb_borrow_requests.target IS 'Approval destination: self (requester only) / department (owner tenant); chosen by the department manager at review time';

DO $$ BEGIN RAISE NOTICE '[Migration 000155] kb_borrow_requests ready.'; END $$;
