-- Migration: 000064_kb_borrow_review_comment
-- Description: 借调申请补审批意见列（MySQL 版，对应 versioned/000156）
ALTER TABLE kb_borrow_requests ADD COLUMN review_comment TEXT NULL;
