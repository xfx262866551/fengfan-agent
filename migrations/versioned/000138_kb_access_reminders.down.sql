-- Migration: 000138_kb_access_reminders (down)
DO $$ BEGIN RAISE NOTICE '[Migration 000138 down] Dropping reminder columns...'; END $$;
DROP INDEX IF EXISTS idx_kar_pending_created;
ALTER TABLE kb_access_requests DROP COLUMN IF EXISTS escalate_72h_sent_at;
ALTER TABLE kb_access_requests DROP COLUMN IF EXISTS remind_24h_sent_at;
DO $$ BEGIN RAISE NOTICE '[Migration 000138 down] Rollback completed.'; END $$;
