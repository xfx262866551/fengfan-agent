-- Migration: 000068_external_identity_union_unique
-- Description: 外部身份绑定严格 1 对 1（任务132，MySQL 版，对应 versioned/000163）。
--
-- 注意：截至本迁移，DB_DRIVER=mysql 尚未接线（见 migrations/mysql/README.md），
-- 本迁移假设前置迁移已创建 external_identities 表。
-- MySQL 不支持部分唯一索引，改用生成列 union_key：
--   deleted_at IS NULL 且 external_union_id 非空 → external_union_id；否则 → NULL（唯一索引允许多个 NULL）。

UPDATE external_identities e
JOIN (
  SELECT id FROM (
    SELECT e2.id,
           ROW_NUMBER() OVER (
             PARTITION BY e2.source, e2.external_union_id
             ORDER BY e2.created_at ASC, e2.id ASC
           ) AS rn
    FROM external_identities e2
    WHERE e2.deleted_at IS NULL
      AND e2.external_union_id IS NOT NULL
      AND e2.external_union_id <> ''
  ) ranked
  WHERE ranked.rn > 1
) dup ON dup.id = e.id
SET e.deleted_at = NOW(), e.updated_at = NOW();

ALTER TABLE external_identities
  ADD COLUMN union_key VARCHAR(128)
    GENERATED ALWAYS AS (
      IF(deleted_at IS NULL AND external_union_id IS NOT NULL AND external_union_id <> '', external_union_id, NULL)
    ) STORED;

CREATE UNIQUE INDEX uq_external_identities_source_union
  ON external_identities (source, union_key);
