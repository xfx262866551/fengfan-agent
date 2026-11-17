-- 任务63：借调申请队列（MySQL 版，对应 sqlite/000063 与 versioned/000155）。
-- 注意：截至本迁移，DB_DRIVER=mysql 尚未接线（见 migrations/mysql/README.md），
-- 本文件不会被 initDatabase() 执行；保留是为了让 MySQL schema 与 SQLite/
-- PostgreSQL 演进保持一致，接线时可直接纳入增量序列。
CREATE TABLE kb_borrow_requests (
    id VARCHAR(36) PRIMARY KEY,
    batch_id VARCHAR(36) NOT NULL,
    kb_id VARCHAR(36) NOT NULL,
    requester_user_id VARCHAR(36) NOT NULL,
    owner_tenant_id BIGINT NOT NULL,
    days INTEGER NULL,
    reason TEXT,
    status VARCHAR(16) NOT NULL DEFAULT 'pending',
    target VARCHAR(16) NULL,
    reviewed_by VARCHAR(36),
    reviewed_at TIMESTAMP NULL DEFAULT NULL,
    grant_id VARCHAR(36),
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK (status IN ('pending', 'approved', 'rejected')),
    CHECK (target IS NULL OR target IN ('self', 'department')),
    KEY idx_kb_borrow_requests_owner_status (owner_tenant_id, status),
    KEY idx_kb_borrow_requests_batch (batch_id),
    KEY idx_kb_borrow_requests_requester (requester_user_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='Department-KB borrow request queue; approval writes kb_access_grants (A56)';

-- 同一用户对同一库同时只有一条待审批申请（MySQL 8 函数索引实现部分唯一索引）
CREATE UNIQUE INDEX uq_kb_borrow_requests_pending
    ON kb_borrow_requests(kb_id, requester_user_id, (CASE WHEN status = 'pending' THEN 1 ELSE NULL END));
