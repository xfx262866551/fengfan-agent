-- Migration: 000157_model_name_unique
-- Description: 模型同名唯一（任务84/A67，方案 A）：同租户 + 同类型 + 同名唯一，大小写不敏感
-- 出处：docs/enterprise/specs/阶段1d-组织架构与知识库授权/任务50-模型同名唯一.md
--
-- 规则（用户已确认）：
--   - (tenant_id, type, lower(name)) 唯一，deleted_at IS NULL 的行参与约束
--     → 软删除的旧记录不阻塞重建同名；
--   - 不同类型同名允许、跨租户同名允许；
--   - 名字是给人看的标识，不看 base_url 是否相同（边界 §5）。
--
-- 【顺序不能反】必须先清理存量重复，再加唯一索引；两者必须在同一迁移里，
-- 否则任何已有重复数据的库在迁移时会直接失败（风险 §6）。
--
-- 清理规则（通用，不只针对 glm）：
--   每个 (tenant_id, type, lower(name)) 组保留一行，优先级：
--   ① 被 tenants.default_settings 引用的（default_settings 任一槽位指向它）；
--   ② created_at 更早的；
--   其余软删除（deleted_at = now()，保留审计可追溯，不物理删除），同时清掉
--   is_default，避免「软删的默认」残留。

UPDATE models SET deleted_at = NOW(), is_default = FALSE, updated_at = NOW()
WHERE deleted_at IS NULL
  AND id IN (
    SELECT id FROM (
      SELECT m.id,
             ROW_NUMBER() OVER (
               PARTITION BY m.tenant_id, m.type, lower(m.name)
               ORDER BY
                 CASE WHEN EXISTS (
                   SELECT 1 FROM tenants t
                   WHERE t.default_settings::text LIKE '%' || m.id || '%'
                 ) THEN 0 ELSE 1 END,
                 m.created_at ASC,
                 m.id ASC
             ) AS rn
      FROM models m
      WHERE m.deleted_at IS NULL
    ) ranked
    WHERE ranked.rn > 1
  );

-- 唯一索引：表达式索引 + 部分索引（PG 支持；golang-migrate 单文件内执行，
-- 不用 CONCURRENTLY——它不能在事务里跑，而迁移是原子的）。
CREATE UNIQUE INDEX IF NOT EXISTS idx_models_tenant_type_name
  ON models (tenant_id, type, lower(name))
  WHERE deleted_at IS NULL;
