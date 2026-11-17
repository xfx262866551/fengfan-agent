-- Migration: 000156_kb_borrow_review_comment
-- Description: 借调申请补审批意见列（阶段 1b / 任务39，A34）
-- 出处：docs/enterprise/specs/阶段1b-知识库隔离与权限（requirements A34）
--
-- A34：申请人可查「审批意见」。拒绝时部门管理者填写的理由存本列；
-- 批准时也可附带说明。NULL = 未填写。
ALTER TABLE kb_borrow_requests ADD COLUMN review_comment TEXT;
