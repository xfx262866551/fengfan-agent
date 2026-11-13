-- Migration: 000140_ephemeral_files (down)
DO $$ BEGIN RAISE NOTICE '[Migration 000140 down] Dropping ephemeral_session_files...'; END $$;
DROP TABLE IF EXISTS ephemeral_session_files;
DO $$ BEGIN RAISE NOTICE '[Migration 000140 down] Rollback completed.'; END $$;
