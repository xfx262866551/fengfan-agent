-- Down migration: 000057_tenants_parent_id
DROP INDEX IF EXISTS idx_tenants_parent_id;
ALTER TABLE tenants DROP COLUMN parent_id;
