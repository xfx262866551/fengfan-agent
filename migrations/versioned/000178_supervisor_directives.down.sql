-- 000178_supervisor_directives.down.sql (任务181/A92)
DROP INDEX IF EXISTS idx_directive_events_directive_created;
DROP TABLE IF EXISTS directive_events;
DROP INDEX IF EXISTS idx_supervisor_directives_batch;
DROP INDEX IF EXISTS idx_supervisor_directives_target_status;
DROP INDEX IF EXISTS idx_supervisor_directives_company_dept_sent;
DROP TABLE IF EXISTS supervisor_directives;
