-- 000176_kb_expiry_retrieval_policy.up.sql (任务177/A88: 文档过期检索策略)
--
-- 承接任务156/A82 的 knowledge.expires_at：到期此前只触发管理员提醒，
-- 不干预检索。本列让每个知识库自己选一条**检索层**策略，三档语义见
-- design D2：
--   remind_only  默认。行为与任务156 完全一致，零回归。
--   demote       仍可检索，但过期分块在融合排序阶段乘降权因子（0.35），
--                引用返回 is_expired=true + expires_at。
--   exclude      默认问答与 search_knowledge 在召回阶段过滤掉过期分块。
--
-- ⚠️ 三档**都不删除** knowledges 行或底层文件：原文与管理列表始终保留，
-- 续期后立即恢复可检索。
--
-- 默认值必须是 remind_only：写成别的等于升级即行为变更。

ALTER TABLE knowledge_bases
  ADD COLUMN expiry_retrieval_policy VARCHAR(24) NOT NULL DEFAULT 'remind_only';

COMMENT ON COLUMN knowledge_bases.expiry_retrieval_policy IS
  '任务177/A88: remind_only|demote|exclude，仅作用于检索排序/可见性，绝不删档';
