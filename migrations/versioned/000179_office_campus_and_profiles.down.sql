-- 000179_office_campus_and_profiles.down.sql (任务184/A95)
DROP INDEX IF EXISTS idx_automations_office_seat;
DROP INDEX IF EXISTS idx_custom_agents_office_seat;
DROP INDEX IF EXISTS idx_tenant_members_dept_seat;
ALTER TABLE automations DROP COLUMN IF EXISTS office_seat_enabled;
ALTER TABLE custom_agents DROP COLUMN IF EXISTS office_seat_enabled;
ALTER TABLE tenants DROP COLUMN IF EXISTS office_config;
ALTER TABLE tenant_members DROP COLUMN IF EXISTS seat_index;
ALTER TABLE tenant_members DROP COLUMN IF EXISTS job_category;
ALTER TABLE tenant_members DROP COLUMN IF EXISTS job_title;
