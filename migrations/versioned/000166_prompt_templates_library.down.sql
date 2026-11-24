-- 任务154 回滚：删掉三级提示词模板库与场景卡两张表。
--
-- 顺序：先删索引再删表不是必须的（DROP TABLE 会连带索引），但显式列出
-- 便于 diff 时看清删了什么。场景卡必须是独立表：它有独立的 RBAC 与回退
-- 语义（未配即回退前端默认 4 卡），塞进模板库会让两种生命周期纠缠。

DROP INDEX IF EXISTS idx_workspace_scenario_cards_tenant;
DROP INDEX IF EXISTS uq_workspace_scenario_cards_title;
DROP TABLE IF EXISTS workspace_scenario_cards;

DROP INDEX IF EXISTS idx_prompt_templates_library_owner;
DROP INDEX IF EXISTS idx_prompt_templates_library_visible;
DROP INDEX IF EXISTS uq_prompt_templates_library_title;
DROP TABLE IF EXISTS prompt_templates_library;
