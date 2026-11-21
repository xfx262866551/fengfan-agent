-- 回滚：移除演练只读角色与 Schema（任务124）。
DO $$
BEGIN
	IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'oa_readonly') THEN
		DROP ROLE IF EXISTS oa_readonly;
	END IF;
END $$;

DROP SCHEMA IF EXISTS oa_center CASCADE;
