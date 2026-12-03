-- 工单 #37：为关键枚举字段增加 PostgreSQL CHECK 约束（幂等执行）。
-- 先归一化可能存在的历史异常值，再以完整代码枚举集合加约束，确保存量库平滑升级。

UPDATE knowledges
SET parse_status = 'failed'
WHERE parse_status IS NOT NULL
  AND parse_status NOT IN (
      '', 'unprocessed', 'draft', 'waiting', 'pending', 'processing',
      'indexing', 'finalizing', 'completed', 'failed', 'error',
      'paused', 'deleting', 'cancelled'
  );

UPDATE knowledges
SET summary_status = 'none'
WHERE summary_status IS NOT NULL
  AND summary_status NOT IN (
      '', 'none', 'pending', 'processing', 'generating',
      'completed', 'failed', 'error'
  );

UPDATE budget_quotas
SET over_limit_action = 'warn_only'
WHERE over_limit_action IS NOT NULL
  AND over_limit_action NOT IN ('warn_only', 'downgrade_pool', 'block');

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'chk_knowledges_parse_status'
    ) THEN
        ALTER TABLE knowledges ADD CONSTRAINT chk_knowledges_parse_status
            CHECK (parse_status IN (
                '', 'unprocessed', 'draft', 'waiting', 'pending', 'processing',
                'indexing', 'finalizing', 'completed', 'failed', 'error',
                'paused', 'deleting', 'cancelled'
            ));
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'chk_knowledges_summary_status'
    ) THEN
        ALTER TABLE knowledges ADD CONSTRAINT chk_knowledges_summary_status
            CHECK (summary_status IN (
                '', 'none', 'pending', 'processing', 'generating',
                'completed', 'failed', 'error'
            ));
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'chk_budget_quotas_over_limit_action'
    ) THEN
        ALTER TABLE budget_quotas ADD CONSTRAINT chk_budget_quotas_over_limit_action
            CHECK (over_limit_action IN ('warn_only', 'downgrade_pool', 'block'));
    END IF;
END $$;
