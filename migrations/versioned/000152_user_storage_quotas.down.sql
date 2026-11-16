-- 回滚 000152：个人存储额度台账。
DROP INDEX IF EXISTS idx_user_storage_quotas_tenant;
DROP TABLE IF EXISTS user_storage_quotas;
