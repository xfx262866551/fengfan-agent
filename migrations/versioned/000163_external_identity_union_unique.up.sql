-- Migration: 000163_external_identity_union_unique
-- Description: 外部身份绑定严格 1 对 1（任务132）：同一渠道的 external_union_id
--   最多只能绑定一个未软删平台账号（非空时参与唯一约束）。
--   先清理可能存在的历史重复（按 created_at 最早保留一行，其余软删），再建部分唯一索引。

UPDATE external_identities
SET deleted_at = NOW(), updated_at = NOW()
WHERE deleted_at IS NULL
  AND external_union_id IS NOT NULL
  AND external_union_id <> ''
  AND id IN (
    SELECT id FROM (
      SELECT id,
             ROW_NUMBER() OVER (
               PARTITION BY source, external_union_id
               ORDER BY created_at ASC, id ASC
             ) AS rn
      FROM external_identities
      WHERE deleted_at IS NULL
        AND external_union_id IS NOT NULL
        AND external_union_id <> ''
    ) ranked
    WHERE ranked.rn > 1
  );

CREATE UNIQUE INDEX IF NOT EXISTS uq_external_identities_source_union
    ON external_identities(source, external_union_id)
    WHERE deleted_at IS NULL AND external_union_id IS NOT NULL AND external_union_id <> '';
