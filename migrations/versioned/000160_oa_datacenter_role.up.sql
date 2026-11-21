-- 任务137/#3：原 oa_readonly 角色与 oa_center Schema 创建逻辑已剥离至独立演练脚本
-- scripts/seed-oa-datacenter.sql（或开启 ENABLE_DEMO_SEED=true 后由 SeedDemoOADataCenter 按需执行），
-- 避免云托管 PostgreSQL（阿里云/腾讯云 RDS，通常无 CREATEROLE 超级权限）启动自动迁移时卡死在 000160 dirty 状态，
-- 同时保留 000160 版本号连续性以兼容已跑过 000162/000163 的存量环境。
SELECT 1; -- moved to scripts/seed-oa-datacenter.sql for cloud RDS compatibility
