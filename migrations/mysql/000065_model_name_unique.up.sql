-- Migration: 000065_model_name_unique
-- Description: 模型同名唯一（任务84/A67，MySQL 版，对应 versioned/000157）
-- 规则：同租户 + 同类型 + 同名（LOWER，大小写不敏感）唯一；deleted_at IS NULL 参与约束。
--
-- 注意：MySQL 不支持部分索引/表达式索引，改用生成列 name_key：
--   deleted_at IS NULL → LOWER(name)；已软删 → NULL（唯一索引允许多个 NULL）。
-- 另外 MySQL 线的基线（00-init-db.sql）还没有 tenants.default_settings 列
-- （PG 是 000134 加的），所以这里的清理只按「created_at 更早的保留」；
-- 等 MySQL 线同步到 default_settings 后再补引用优先级。

UPDATE models m
JOIN (
  SELECT id FROM (
    SELECT m2.id,
           ROW_NUMBER() OVER (
             PARTITION BY m2.tenant_id, m2.type, LOWER(m2.name)
             ORDER BY m2.created_at ASC, m2.id ASC
           ) AS rn
    FROM models m2
    WHERE m2.deleted_at IS NULL
  ) ranked
  WHERE ranked.rn > 1
) dup ON dup.id = m.id
SET m.deleted_at = NOW(), m.is_default = FALSE;

ALTER TABLE models ADD COLUMN name_key VARCHAR(255)
  GENERATED ALWAYS AS (IF(deleted_at IS NULL, LOWER(name), NULL)) STORED;

CREATE UNIQUE INDEX idx_models_tenant_type_name ON models (tenant_id, type, name_key);
