-- Rollback for 000153_kb_storage_quota.
DO $$ BEGIN RAISE NOTICE '[Migration 000153] Dropping knowledge_bases.storage_quota...'; END $$;

ALTER TABLE knowledge_bases
    DROP COLUMN IF EXISTS storage_quota;

DO $$ BEGIN RAISE NOTICE '[Migration 000153] knowledge_bases.storage_quota dropped.'; END $$;
