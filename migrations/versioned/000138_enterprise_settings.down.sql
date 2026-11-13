-- Migration: 000138_enterprise_settings (down)
DO $$ BEGIN RAISE NOTICE '[Migration 000138 down] Dropping enterprise_platform_settings...'; END $$;
DROP TABLE IF EXISTS enterprise_platform_settings;
DO $$ BEGIN RAISE NOTICE '[Migration 000138 down] Rollback completed.'; END $$;
