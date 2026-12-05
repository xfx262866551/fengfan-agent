-- S4: Agent Prompt 版本管理与 A/B 测试
-- 新表：agent_prompt_versions —— 不可变版本记录

CREATE TABLE IF NOT EXISTS agent_prompt_versions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    agent_id VARCHAR(36) NOT NULL,
    tenant_id BIGINT NOT NULL,
    version_number INT NOT NULL,
    content TEXT NOT NULL,
    description VARCHAR(500) DEFAULT '',
    created_by VARCHAR(36) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_agent_prompt_version UNIQUE (agent_id, version_number)
);

CREATE INDEX IF NOT EXISTS idx_agent_prompt_versions_agent
    ON agent_prompt_versions (agent_id, version_number DESC);

COMMENT ON TABLE agent_prompt_versions IS 'S4：Agent 系统提示词的不可变版本记录';

-- custom_agents 表加两个字段：活跃版本指针和 AB 测试配置
ALTER TABLE custom_agents
    ADD COLUMN IF NOT EXISTS active_prompt_version INT,
    ADD COLUMN IF NOT EXISTS ab_test_config JSONB;

COMMENT ON COLUMN custom_agents.active_prompt_version IS 'S4：当前使用的 prompt 版本号；NULL 表示使用 Config.SystemPrompt';
COMMENT ON COLUMN custom_agents.ab_test_config IS 'S4：A/B 测试配置 JSON {"control":int,"variant":int,"split":float}；NULL 表示关闭';
