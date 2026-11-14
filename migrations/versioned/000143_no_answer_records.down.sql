-- Migration: 000139_no_answer_records (down)
DO $$ BEGIN RAISE NOTICE '[Migration 000139 down] Dropping no_answer_records...'; END $$;
DROP TABLE IF EXISTS no_answer_records;
DO $$ BEGIN RAISE NOTICE '[Migration 000139 down] Rollback completed.'; END $$;
