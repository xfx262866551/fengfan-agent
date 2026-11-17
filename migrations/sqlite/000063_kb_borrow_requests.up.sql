-- Migration: 000063_kb_borrow_requests
-- Description: 借调申请队列（SQLite 版，对应 versioned/000155 / mysql/000063）
-- 出处：docs/enterprise/specs/阶段1d-组织架构与知识库授权（design D5）
CREATE TABLE IF NOT EXISTS kb_borrow_requests (
    id VARCHAR(36) PRIMARY KEY,
    -- 批量申请分组：一次勾选多个库 = 同一 batch_id 的多行（A56②）
    batch_id VARCHAR(36) NOT NULL,
    kb_id VARCHAR(36) NOT NULL REFERENCES knowledge_bases(id) ON DELETE CASCADE,
    requester_user_id VARCHAR(36) NOT NULL,
    -- 库所属部门（审批队列归属）
    owner_tenant_id BIGINT NOT NULL,
    -- 借调天数：NULL = 永久；最小 1（A56①）
    days INTEGER,
    reason TEXT,
    status VARCHAR(16) NOT NULL DEFAULT 'pending',
    -- 批准时确定的去向（仅部门管理者能选，A56④⑤）
    target VARCHAR(16),
    reviewed_by VARCHAR(36),
    reviewed_at DATETIME,
    -- 批准后生成的授权行（kb_access_grants.id）
    grant_id VARCHAR(36),
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK (status IN ('pending', 'approved', 'rejected')),
    CHECK (target IS NULL OR target IN ('self', 'department'))
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_kb_borrow_requests_pending
    ON kb_borrow_requests(kb_id, requester_user_id) WHERE status = 'pending';
CREATE INDEX IF NOT EXISTS idx_kb_borrow_requests_owner_status
    ON kb_borrow_requests(owner_tenant_id, status);
CREATE INDEX IF NOT EXISTS idx_kb_borrow_requests_batch ON kb_borrow_requests(batch_id);
CREATE INDEX IF NOT EXISTS idx_kb_borrow_requests_requester
    ON kb_borrow_requests(requester_user_id, status);
