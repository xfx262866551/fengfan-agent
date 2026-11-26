-- 000172_im_approval_cards.up.sql (任务159/A85: 钉钉/飞书/企微交互式审批卡片防重放台账)

CREATE TABLE IF NOT EXISTS im_approval_cards (
    id VARCHAR(64) PRIMARY KEY,
    action_nonce VARCHAR(128) NOT NULL,
    channel VARCHAR(32) NOT NULL,
    approval_type VARCHAR(32) NOT NULL,
    business_id VARCHAR(64) NOT NULL,
    tenant_id BIGINT NOT NULL DEFAULT 0,
    status VARCHAR(24) NOT NULL DEFAULT 'pending',
    decision VARCHAR(16) NOT NULL DEFAULT '',
    consumed_by VARCHAR(64) NOT NULL DEFAULT '',
    consumed_at TIMESTAMPTZ,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_im_approval_cards_action_nonce
    ON im_approval_cards (action_nonce);

CREATE INDEX IF NOT EXISTS idx_im_approval_cards_biz
    ON im_approval_cards (approval_type, business_id);

CREATE INDEX IF NOT EXISTS idx_im_approval_cards_status_exp
    ON im_approval_cards (status, expires_at);
