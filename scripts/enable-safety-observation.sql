-- 安全开关观察期配置（2026-11-18）
--
-- 目的：把三个可观测的安全件切到 record（只记录、不拦截），
--       观察 1-2 周收集"会拦什么"的数据，再逐个切 enforce。
--
-- 效果：
--   · 用户使用体验完全不变（record 不拦任何东西）
--   · 后台审计能看到 would_block / 命中记录
--   · 二次确认保持关闭（会改交互，观察期不碰）
--
-- 回滚：执行文件末尾的「回滚」段，或把下面每个 value 改回 false 即可。
--
-- 安全说明：本文件是固定 key 的运维脚本，不含外部输入，无注入面。
--           值均为字面量常量，不来自用户输入。

BEGIN;

-- 1) 输入过滤：开 + record（只记录命中，不 403）
INSERT INTO system_settings (key, value, value_type, category, updated_at)
VALUES ('enterprise.agent_input_filter', 'true', 'bool', 'security', now())
ON CONFLICT (key) DO UPDATE SET value = 'true', updated_at = now();

INSERT INTO system_settings (key, value, value_type, category, updated_at)
VALUES ('enterprise.agent_input_filter_mode', '"record"', 'string', 'security', now())
ON CONFLICT (key) DO UPDATE SET value = '"record"', updated_at = now();

-- 2) 输出审查：开 + record（只记录命中，不脱敏）
INSERT INTO system_settings (key, value, value_type, category, updated_at)
VALUES ('enterprise.agent_output_guard', 'true', 'bool', 'security', now())
ON CONFLICT (key) DO UPDATE SET value = 'true', updated_at = now();

INSERT INTO system_settings (key, value, value_type, category, updated_at)
VALUES ('enterprise.agent_output_guard_mode', '"record"', 'string', 'security', now())
ON CONFLICT (key) DO UPDATE SET value = '"record"', updated_at = now();

-- 3) 工具白名单：开 + record（只记录会裁掉谁，不实际裁）
INSERT INTO system_settings (key, value, value_type, category, updated_at)
VALUES ('enterprise.agent_tool_whitelist', 'true', 'bool', 'security', now())
ON CONFLICT (key) DO UPDATE SET value = 'true', updated_at = now();

INSERT INTO system_settings (key, value, value_type, category, updated_at)
VALUES ('enterprise.agent_tool_whitelist_mode', '"record"', 'string', 'security', now())
ON CONFLICT (key) DO UPDATE SET value = '"record"', updated_at = now();

-- 4) 二次确认：保持关闭（会改变交互，观察期不启用）
INSERT INTO system_settings (key, value, value_type, category, updated_at)
VALUES ('enterprise.agent_confirm_risky', 'false', 'bool', 'security', now())
ON CONFLICT (key) DO UPDATE SET value = 'false', updated_at = now();

COMMIT;

-- 校验：应看到三件 record、一件 false
SELECT key, value FROM system_settings
WHERE key LIKE 'enterprise.agent%'
ORDER BY key;

-- ============================================================
-- 回滚（需要时单独执行本段，把三件全部关回 false）：
-- ============================================================
-- UPDATE system_settings SET value = 'false', updated_at = now()
--  WHERE key IN ('enterprise.agent_input_filter',
--                'enterprise.agent_output_guard',
--                'enterprise.agent_tool_whitelist');
-- -- mode 行可保留（开关 false 时 mode 不生效）
