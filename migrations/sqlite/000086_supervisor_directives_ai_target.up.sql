-- 任务194/A105：supervisor_directives 支持 AI 目标。
-- SQLite VARCHAR 无长度限制，无需拓宽 status/event_type。
ALTER TABLE supervisor_directives ADD COLUMN target_kind VARCHAR(24) NOT NULL DEFAULT 'human';
ALTER TABLE supervisor_directives ADD COLUMN target_entity_id VARCHAR(64) NOT NULL DEFAULT '';
ALTER TABLE supervisor_directives ADD COLUMN execution_session_id VARCHAR(64) NOT NULL DEFAULT '';
