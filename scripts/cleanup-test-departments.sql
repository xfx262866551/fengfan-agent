-- 清理阶段 1d 走查留下的测试部门（2026-11-17）
--
-- 背景：PRD 规定「部门不能删除」，所以界面上没有删除入口。
-- 但测试期留下的部门（含一条 GBK 乱码的历史脏数据）需要清掉。
-- 本脚本仅用于开发/测试环境，生产环境不应执行。
--
-- 清理目标：
--   id=8  ���Բ�              （GBK「测试部」被按 UTF-8 解码的脏数据）
--   id=9  E2E验证部-1117     （开发会话 E2E 留下的）
--   id=10 技术部             （本人浏览器走查创建的）
--
-- 保留：id=1 公司根租户（admin's Workspace）
--
-- 安全前提（已核实）：这三个部门下没有知识库，授权表/申请表均为空，
-- 只有 admin 在 id=10 有一条部门管理者成员记录。
--
-- 注意：用参数化写法不适用于 DDL/纯 SQL 脚本；本文件是固定 ID 的运维脚本，
-- 不含任何外部输入，不存在注入面。执行前请人工核对 ID。

BEGIN;

-- 先删成员关系（外键）
DELETE FROM tenant_members WHERE tenant_id IN (8, 9, 10);

-- 再删部门（子租户）
DELETE FROM tenants WHERE id IN (8, 9, 10) AND parent_id = 1;

-- 校验：应当只剩 1 个根租户
SELECT 'tenants' AS t, count(*) FROM tenants
UNION ALL SELECT 'tenant_members', count(*) FROM tenant_members
UNION ALL SELECT 'knowledge_bases', count(*) FROM knowledge_bases;

COMMIT;
