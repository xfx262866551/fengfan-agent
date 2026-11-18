-- Migration: 000065_model_name_unique
-- Description: 模型同名唯一（任务84/A67，SQLite 版，对应 versioned/000157）
-- 规则：同租户 + 同类型 + 同名（lower，大小写不敏感）唯一；deleted_at IS NULL 参与约束。
--
-- 【顺序不能反】先清理存量重复，再加唯一索引（同一迁移，见任务50 §3.4/§6）。

UPDATE models SET deleted_at = CURRENT_TIMESTAMP, is_default = 0, updated_at = CURRENT_TIMESTAMP
WHERE deleted_at IS NULL
  AND id IN (
    SELECT id FROM (
      SELECT m.id,
             ROW_NUMBER() OVER (
               PARTITION BY m.tenant_id, m.type, lower(m.name)
               ORDER BY
                 CASE WHEN EXISTS (
                   SELECT 1 FROM tenants t
                   WHERE t.default_settings LIKE '%' || m.id || '%'
                 ) THEN 0 ELSE 1 END,
                 m.created_at ASC,
                 m.id ASC
             ) AS rn
      FROM models m
      WHERE m.deleted_at IS NULL
    ) ranked
    WHERE ranked.rn > 1
  );

CREATE UNIQUE INDEX IF NOT EXISTS idx_models_tenant_type_name
  ON models (tenant_id, type, lower(name))
  WHERE deleted_at IS NULL;
