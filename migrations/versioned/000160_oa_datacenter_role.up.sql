-- 任务124/A21,24,25：风帆轻量数据中台 · 本地只读 OA 演练角色与 Schema。
--
-- 角色与 Schema 属一次性基础设施（非业务表结构），随迁移一次性建立：
--   - 角色 oa_readonly：物理只读（NOSUPERUSER），search_path=oa_center，
--     对 public 全 REVOKE —— WeKnora 自身系统表对该角色不可见；
--   - 密码为演练固定值（与任务书一致），仅用于本机演练库连接；
--     生产部署不会执行此迁移连接的任何业务库之外的对象（见 IF 分支）。
--
-- 幂等：全部 DO $$ IF NOT EXISTS 形态。

DO $$
BEGIN
	IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'oa_readonly') THEN
		CREATE ROLE oa_readonly LOGIN PASSWORD 'oa_readonly_2026'
			NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT;
	END IF;
END $$;

DO $$
BEGIN
	IF NOT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = 'oa_center') THEN
		CREATE SCHEMA oa_center;
	END IF;
END $$;

REVOKE ALL ON SCHEMA public FROM oa_readonly;
REVOKE ALL ON SCHEMA oa_center FROM oa_readonly;
GRANT USAGE ON SCHEMA oa_center TO oa_readonly;
ALTER ROLE oa_readonly SET search_path TO oa_center;
