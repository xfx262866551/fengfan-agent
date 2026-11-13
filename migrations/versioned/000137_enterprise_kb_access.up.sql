-- Migration: 000137_enterprise_kb_access
-- Description: 企业平台阶段1底座 —— 统一身份映射、KB 层级与数据分级、跨库读取审批、LLM 计量
-- 出处：docs/specs/阶段1-底座与知识问答（design D1/D2/D3/D4）；验收 A1/A5/A6/A9/A19
DO $$ BEGIN RAISE NOTICE '[Migration 000137] Starting enterprise kb access setup...'; END $$;

-- 1) 统一身份映射：钉钉为主身份源（7.2-16），飞书/企微映射到同一 user
DO $$ BEGIN RAISE NOTICE '[Migration 000137] Creating table: external_identities'; END $$;
CREATE TABLE IF NOT EXISTS external_identities (
    id VARCHAR(36) PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id VARCHAR(36) NOT NULL,
    source VARCHAR(32) NOT NULL,
    external_user_id VARCHAR(128) NOT NULL,
    external_union_id VARCHAR(128),
    org_node_external_id VARCHAR(128),
    synced_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_external_identities_source_external
    ON external_identities(source, external_user_id) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS uq_external_identities_user_source
    ON external_identities(user_id, source) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_external_identities_user_id ON external_identities(user_id);
CREATE INDEX IF NOT EXISTS idx_external_identities_org_node ON external_identities(org_node_external_id);

COMMENT ON TABLE external_identities IS 'Cross-IM identity mappings; dingtalk is the primary source of truth';
COMMENT ON COLUMN external_identities.source IS 'Identity source: dingtalk / feishu / wecom';
COMMENT ON COLUMN external_identities.org_node_external_id IS 'Primary external department id (dingtalk dept_id)';

-- 2) 钉钉部门 → 子租户映射（部门库的租户锚点；D1 修订三：部门=子租户）
DO $$ BEGIN RAISE NOTICE '[Migration 000137] Creating table: external_org_nodes'; END $$;
CREATE TABLE IF NOT EXISTS external_org_nodes (
    id VARCHAR(36) PRIMARY KEY DEFAULT uuid_generate_v4(),
    source VARCHAR(32) NOT NULL,
    external_dept_id VARCHAR(128) NOT NULL,
    parent_external_dept_id VARCHAR(128),
    name VARCHAR(255) NOT NULL DEFAULT '',
    tenant_id BIGINT,
    is_root BOOLEAN NOT NULL DEFAULT FALSE,
    synced_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_external_org_nodes_source_dept
    ON external_org_nodes(source, external_dept_id);
CREATE INDEX IF NOT EXISTS idx_external_org_nodes_tenant ON external_org_nodes(tenant_id);

COMMENT ON TABLE external_org_nodes IS 'DingTalk department tree mapped to department sub-tenants';
COMMENT ON COLUMN external_org_nodes.is_root IS 'TRUE for the company root department = the enterprise master tenant';

-- 3) KB 层级与数据分级（可见不可读的分级依据）
DO $$ BEGIN RAISE NOTICE '[Migration 000137] Altering knowledge_bases: hierarchy / data_level'; END $$;
ALTER TABLE knowledge_bases
    ADD COLUMN IF NOT EXISTS hierarchy VARCHAR(16) NOT NULL DEFAULT 'department';
ALTER TABLE knowledge_bases
    ADD COLUMN IF NOT EXISTS data_level VARCHAR(16) NOT NULL DEFAULT 'normal';
CREATE INDEX IF NOT EXISTS idx_knowledge_bases_hierarchy ON knowledge_bases(hierarchy);
CREATE INDEX IF NOT EXISTS idx_knowledge_bases_data_level ON knowledge_bases(data_level);

COMMENT ON COLUMN knowledge_bases.hierarchy IS 'KB tier: enterprise / department / personal';
COMMENT ON COLUMN knowledge_bases.data_level IS 'Data classification: normal / sensitive; sensitive blocked until enterprise agreement enabled (fail-safe)';

-- 4) 跨库读取审批（跨部门/跨级别可见不可读，读取需审批 —— 7.2-14）
-- D1 修订三：请求键 = 申请人 + 申请人所在租户 + 目标库；审批队列归属【库主租户】
DO $$ BEGIN RAISE NOTICE '[Migration 000137] Creating table: kb_access_requests'; END $$;
CREATE TABLE IF NOT EXISTS kb_access_requests (
    id VARCHAR(36) PRIMARY KEY DEFAULT uuid_generate_v4(),
    knowledge_base_id VARCHAR(36) NOT NULL REFERENCES knowledge_bases(id) ON DELETE CASCADE,
    requester_user_id VARCHAR(36) NOT NULL,
    requester_tenant_id BIGINT NOT NULL,
    owner_tenant_id BIGINT NOT NULL,
    permission VARCHAR(32) NOT NULL DEFAULT 'viewer',
    status VARCHAR(32) NOT NULL DEFAULT 'pending',
    reason TEXT,
    reviewed_by VARCHAR(36),
    reviewed_at TIMESTAMPTZ,
    review_message TEXT,
    expires_at TIMESTAMPTZ,
    remind_24h_sent_at TIMESTAMPTZ,
    escalate_72h_sent_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_kb_access_requests_pending
    ON kb_access_requests(knowledge_base_id, requester_user_id, requester_tenant_id) WHERE status = 'pending';
CREATE INDEX IF NOT EXISTS idx_kb_access_requests_kb ON kb_access_requests(knowledge_base_id);
CREATE INDEX IF NOT EXISTS idx_kb_access_requests_status ON kb_access_requests(status);
CREATE INDEX IF NOT EXISTS idx_kb_access_requests_requester ON kb_access_requests(requester_user_id);
CREATE INDEX IF NOT EXISTS idx_kb_access_requests_owner_tenant ON kb_access_requests(owner_tenant_id, status);
CREATE INDEX IF NOT EXISTS idx_kar_pending_created
    ON kb_access_requests(status, created_at) WHERE status = 'pending';

COMMENT ON TABLE kb_access_requests IS 'Cross-department/level KB read requests; visible-not-readable until approved';
COMMENT ON COLUMN kb_access_requests.status IS 'pending / approved / rejected / expired';
COMMENT ON COLUMN kb_access_requests.expires_at IS 'Grant expiry after approval; NULL = follow admin policy';

-- 5) LLM 调用计量（token + server_tool_use 按次，PRD 8-10）
DO $$ BEGIN RAISE NOTICE '[Migration 000137] Creating table: llm_usage'; END $$;
CREATE TABLE IF NOT EXISTS llm_usage (
    id VARCHAR(36) PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id BIGINT NOT NULL,
    user_id VARCHAR(36),
    provider VARCHAR(64) NOT NULL,
    model VARCHAR(128),
    input_tokens BIGINT NOT NULL DEFAULT 0,
    output_tokens BIGINT NOT NULL DEFAULT 0,
    cache_read_tokens BIGINT NOT NULL DEFAULT 0,
    cache_creation_tokens BIGINT NOT NULL DEFAULT 0,
    web_search_requests INTEGER NOT NULL DEFAULT 0,
    web_fetch_requests INTEGER NOT NULL DEFAULT 0,
    scene VARCHAR(64),
    session_id VARCHAR(64),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_llm_usage_tenant_time ON llm_usage(tenant_id, created_at);
CREATE INDEX IF NOT EXISTS idx_llm_usage_user ON llm_usage(user_id);
CREATE INDEX IF NOT EXISTS idx_llm_usage_scene ON llm_usage(scene);

COMMENT ON TABLE llm_usage IS 'Per-call LLM usage metering; web_search_requests bills at DeepSeek per-call pricing';

DO $$ BEGIN RAISE NOTICE '[Migration 000137] Enterprise kb access setup completed successfully!'; END $$;
