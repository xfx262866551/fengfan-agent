-- Migration: 000138_enterprise_settings
-- Description: 企业平台单行设置（DeepSeek 企业协议开关 —— 敏感库 fail-safe 拦截的状态源，A5）
DO $$ BEGIN RAISE NOTICE '[Migration 000138] Creating enterprise_platform_settings...'; END $$;
CREATE TABLE IF NOT EXISTS enterprise_platform_settings (
    id INTEGER PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    enterprise_agreement_signed BOOLEAN NOT NULL DEFAULT FALSE,
    updated_by VARCHAR(36) DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
INSERT INTO enterprise_platform_settings (id) VALUES (1) ON CONFLICT DO NOTHING;
COMMENT ON TABLE enterprise_platform_settings IS 'Single-row enterprise platform settings; agreement switch gates sensitive KB access';
DO $$ BEGIN RAISE NOTICE '[Migration 000138] Enterprise settings ready.'; END $$;
