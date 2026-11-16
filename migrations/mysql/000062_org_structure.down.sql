-- Rollback for 000062_org_structure (MySQL 版，对应 versioned/000154 down).
-- 授权表与申请表是阶段 1d 新增，直接删表即可回滚（表内索引随表删除）；
-- 单一根租户约束删除唯一索引与生成列后回到"根租户数量不限"的旧行为。
DROP INDEX uq_tenants_single_root ON tenants;

DROP TABLE IF EXISTS department_join_requests;
DROP TABLE IF EXISTS kb_access_grants;

ALTER TABLE tenants DROP COLUMN is_root_tenant;
