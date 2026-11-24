-- 任务154 回滚（SQLite 版，对应 versioned/000166.down）。
DROP INDEX IF EXISTS idx_workspace_scenario_cards_tenant;
DROP INDEX IF EXISTS uq_workspace_scenario_cards_title;
DROP TABLE IF EXISTS workspace_scenario_cards;

DROP INDEX IF EXISTS idx_prompt_templates_library_owner;
DROP INDEX IF EXISTS idx_prompt_templates_library_visible;
DROP INDEX IF EXISTS uq_prompt_templates_library_title;
DROP TABLE IF EXISTS prompt_templates_library;
