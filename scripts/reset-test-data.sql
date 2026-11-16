-- 风帆 · 测试数据清空（2026-11-17）
--
-- 目的：把测试期的用户/租户/知识库全部清掉，按新的公司-部门模型重建。
--
-- 保留：
--   models               模型配置（GLM-5.3-Flash + 硅基流动 embedding/rerank）
--   system_settings      系统设置
--   model_catalog_configs, enterprise_platform_settings
--   migrations           迁移记录（绝不能删，删了会重跑迁移）
--
-- 清空：所有用户数据、租户数据、知识库、文档、会话、审计、记忆、集成等
--
-- 用 TRUNCATE ... CASCADE 从根表下手，依赖表跟着清。顺序按依赖从深到浅。

BEGIN;

-- 1) 最深层：与 chunk / 文档内容相关的
TRUNCATE TABLE
    chunk_images,
    chunk_revisions,
    chunks,
    knowledge_tags,
    knowledges,
    wiki_page_issues,
    wiki_page_revisions,
    wiki_pages,
    wiki_folders
RESTART IDENTITY CASCADE;

-- 2) 知识库与其周边
TRUNCATE TABLE
    knowledge_bases,
    user_kb_pins,
    vector_stores
RESTART IDENTITY CASCADE;

-- 3) 会话与消息
TRUNCATE TABLE
    message_feedback,
    message_suggestion_events,
    message_suggestion_sets,
    ephemeral_session_files
RESTART IDENTITY CASCADE;

-- 4) 记忆体系
TRUNCATE TABLE
    memory_doc_affinity,
    memory_extraction_sessions,
    memory_item_embeddings,
    memory_items,
    memory_subjects,
    memory_tombstones,
    memory_topic_stats,
    user_memory_entries
RESTART IDENTITY CASCADE;

-- 5) Agent 与智能体
TRUNCATE TABLE
    agent_collaborations,
    agent_grants,
    agent_prompts,
    agent_run_suspensions,
    custom_agents,
    tenant_disabled_shared_agents
RESTART IDENTITY CASCADE;

-- 6) 自动化
TRUNCATE TABLE
    automation_runs,
    automations
RESTART IDENTITY CASCADE;

-- 7) 数据源与外部集成
TRUNCATE TABLE
    data_sources,
    external_data_sources,
    external_db_columns,
    external_db_tables,
    external_identities,
    external_org_nodes,
    im_channel_sessions,
    im_channels,
    embed_channels,
    mcp_endpoints,
    mcp_metadata,
    mcp_oauth_clients,
    mcp_oauth_tokens,
    mcp_services,
    mcp_tool_approvals,
    tenant_api_keys,
    tenant_invitations,
    tenant_sandbox_configs,
    tenant_skill_catalog,
    tenant_skill_snapshots,
    tenant_skills,
    tenant_user_env_vars,
    credential_vault_items,
    web_search_providers
RESTART IDENTITY CASCADE;

-- 8) 文档工作流
TRUNCATE TABLE
    document_workflow_versions,
    document_workflows
RESTART IDENTITY CASCADE;

-- 9) 组织（共享空间）与成员
TRUNCATE TABLE
    organization_join_requests
RESTART IDENTITY CASCADE;

-- 10) 审计、用量、通知、问答记录
TRUNCATE TABLE
    audit_logs,
    llm_usage,
    no_answer_records,
    notifications,
    user_resource_favorites,
    user_storage_quotas
RESTART IDENTITY CASCADE;

-- 11) 认证令牌
TRUNCATE TABLE auth_tokens RESTART IDENTITY CASCADE;

-- 12) 最后：用户与租户（根表）
TRUNCATE TABLE
    tenant_members,
    users,
    tenants
RESTART IDENTITY CASCADE;

COMMIT;

-- 校验：以下应当全部为 0
SELECT 'users' AS t, count(*) FROM users
UNION ALL SELECT 'tenants', count(*) FROM tenants
UNION ALL SELECT 'knowledge_bases', count(*) FROM knowledge_bases
UNION ALL SELECT 'knowledges', count(*) FROM knowledges
UNION ALL SELECT 'sessions', count(*) FROM sessions
UNION ALL SELECT 'messages', count(*) FROM messages
UNION ALL SELECT 'custom_agents', count(*) FROM custom_agents
UNION ALL SELECT 'audit_logs', count(*) FROM audit_logs
UNION ALL SELECT 'models (保留)', count(*) FROM models;
