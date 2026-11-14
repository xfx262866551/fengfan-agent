-- Down migration: 000149_tenants_parent_id
DROP INDEX IF EXISTS idx_tenants_parent_id;
ALTER TABLE tenants DROP COLUMN IF EXISTS parent_id;
