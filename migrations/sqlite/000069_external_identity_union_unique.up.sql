-- Migration: 000069_external_identity_union_unique
-- Description: 外部身份绑定严格 1 对 1（任务132，SQLite 版，对应 versioned/000163）。

UPDATE external_identities
SET deleted_at = CURRENT_TIMESTAMP, updated_at = CURRENT_TIMESTAMP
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
