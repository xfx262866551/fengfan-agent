-- Down migration: 000060_user_storage_quotas
DROP INDEX IF EXISTS idx_user_storage_quotas_tenant;
DROP TABLE IF EXISTS user_storage_quotas;
