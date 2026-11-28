-- 000173_custom_agent_visibility.up.sql (任务171/A67: 自定义智能体「个人私密 / 部门共享」可见性)
--
-- 存量自定义智能体默认落 'department'，保证现有部门共享智能体不凭空消失；
-- 内置智能体（is_builtin = true）恒视为全局可见，不受 private 过滤。
-- 组合索引服务 ListAgents 的 (tenant_id, visibility, created_by) 过滤。

ALTER TABLE custom_agents ADD COLUMN IF NOT EXISTS visibility VARCHAR(32) NOT NULL DEFAULT 'department';

DO $$ BEGIN RAISE NOTICE '[Migration 000173] custom_agents.visibility ready.'; END $$;

CREATE INDEX IF NOT EXISTS idx_custom_agents_tenant_visibility_creator
    ON custom_agents (tenant_id, visibility, created_by);
