-- Migration: 000141_user_memory_entries (down)
DO $$ BEGIN RAISE NOTICE '[Migration 000141 down] Dropping user_memory_entries...'; END $$;
DROP TABLE IF EXISTS user_memory_entries;
DO $$ BEGIN RAISE NOTICE '[Migration 000141 down] Rollback completed.'; END $$;
