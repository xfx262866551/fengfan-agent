-- 000085_office_campus_and_profiles.up.sql (任务184/A95，对应 versioned/000179)
-- 同步递增 internal/database/migration_sqlite_versioned_schema_test.go
-- expectedSQLiteMigrationVersion (84 -> 85)。

ALTER TABLE tenant_members ADD COLUMN job_title VARCHAR(64) NOT NULL DEFAULT '';
ALTER TABLE tenant_members ADD COLUMN job_category VARCHAR(32) NOT NULL DEFAULT 'general';
ALTER TABLE tenant_members ADD COLUMN seat_index INTEGER NOT NULL DEFAULT 0;

ALTER TABLE tenants ADD COLUMN office_config TEXT;

ALTER TABLE custom_agents ADD COLUMN office_seat_enabled BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE automations ADD COLUMN office_seat_enabled BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX IF NOT EXISTS idx_tenant_members_dept_seat
    ON tenant_members (tenant_id, seat_index);
CREATE INDEX IF NOT EXISTS idx_custom_agents_office_seat
    ON custom_agents (tenant_id, office_seat_enabled);
CREATE INDEX IF NOT EXISTS idx_automations_office_seat
    ON automations (tenant_id, office_seat_enabled);
