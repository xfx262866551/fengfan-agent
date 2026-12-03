-- 任务194/A105：supervisor_directives 支持 AI 数字员工工位目标。
-- 新增三列 + 拓宽 status/event_type 至 VARCHAR(32)（pending_confirmation 长 20）。

-- ① 拓宽 status 和 event_type（原 VARCHAR(16) 装不下 pending_confirmation）。
ALTER TABLE supervisor_directives ALTER COLUMN status TYPE VARCHAR(32);
ALTER TABLE directive_events ALTER COLUMN event_type TYPE VARCHAR(32);

-- ② 新增 AI 目标三列。
ALTER TABLE supervisor_directives ADD COLUMN target_kind VARCHAR(24) NOT NULL DEFAULT 'human';
ALTER TABLE supervisor_directives ADD COLUMN target_entity_id VARCHAR(64) NOT NULL DEFAULT '';
ALTER TABLE supervisor_directives ADD COLUMN execution_session_id VARCHAR(64) NOT NULL DEFAULT '';
