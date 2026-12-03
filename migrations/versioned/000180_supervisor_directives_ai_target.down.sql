-- 任务194/A105 回滚。
ALTER TABLE supervisor_directives DROP COLUMN IF EXISTS execution_session_id;
ALTER TABLE supervisor_directives DROP COLUMN IF EXISTS target_entity_id;
ALTER TABLE supervisor_directives DROP COLUMN IF EXISTS target_kind;
ALTER TABLE directive_events ALTER COLUMN event_type TYPE VARCHAR(16);
ALTER TABLE supervisor_directives ALTER COLUMN status TYPE VARCHAR(16);
