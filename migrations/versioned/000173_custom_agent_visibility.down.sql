DROP INDEX IF EXISTS idx_custom_agents_tenant_visibility_creator;

ALTER TABLE custom_agents DROP COLUMN IF EXISTS visibility;
