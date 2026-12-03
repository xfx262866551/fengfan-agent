-- 任务194/A105 回滚（SQLite ≥3.35.0 支持 DROP COLUMN）。
ALTER TABLE supervisor_directives DROP COLUMN execution_session_id;
ALTER TABLE supervisor_directives DROP COLUMN target_entity_id;
ALTER TABLE supervisor_directives DROP COLUMN target_kind;
