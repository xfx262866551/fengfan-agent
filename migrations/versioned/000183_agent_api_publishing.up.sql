-- S3: Agent API 对外发布
-- 1. tenant_api_keys 表加 agent_ids 字段
ALTER TABLE tenant_api_keys
    ADD COLUMN IF NOT EXISTS agent_ids JSONB NOT NULL DEFAULT '[]';

COMMENT ON COLUMN tenant_api_keys.agent_ids IS 'S3：限定 API Key 只能访问的 Agent ID 列表；空数组表示不限';

-- 2. 新表：api_key_usage_records —— 按 key 记录每次 API 调用的 token 用量
CREATE TABLE IF NOT EXISTS api_key_usage_records (
    id BIGSERIAL PRIMARY KEY,
    api_key_id BIGINT NOT NULL,
    tenant_id BIGINT NOT NULL,
    agent_id VARCHAR(36) NOT NULL DEFAULT '',
    input_tokens INT NOT NULL DEFAULT 0,
    output_tokens INT NOT NULL DEFAULT 0,
    total_tokens INT NOT NULL DEFAULT 0,
    duration_ms INT NOT NULL DEFAULT 0,
    status VARCHAR(16) NOT NULL DEFAULT 'ok',
    error_message TEXT DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_api_key_usage_key_time
    ON api_key_usage_records (api_key_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_api_key_usage_tenant_time
    ON api_key_usage_records (tenant_id, created_at DESC);

COMMENT ON TABLE api_key_usage_records IS 'S3：API Key 调用用量记录，按 key 聚合统计';
