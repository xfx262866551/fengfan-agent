-- Rollback for 000062_org_structure (SQLite 版，对应 versioned/000154 down).
-- 授权表与申请表是阶段 1d 新增，直接删表即可回滚；
-- 单一根租户索引删除后回到"根租户数量不限"的旧行为。
DROP INDEX IF EXISTS uq_tenants_single_root;

DROP TABLE IF EXISTS department_join_requests;
DROP TABLE IF EXISTS kb_access_grants;
