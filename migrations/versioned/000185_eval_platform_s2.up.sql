-- Migration: 000185_eval_platform_s2 (PostgreSQL)
-- S2 评测平台深化：深度评测运行记录（仅存数值评分与元数据，严禁落原始文档与私密问答正文）
-- 以及 DSPy 离线优化候选 Prompt 审核队列（审核通过后原生联动 S4 发布版本与 A/B 实验）。

CREATE TABLE IF NOT EXISTS eval_deep_runs (
    id                   VARCHAR(36) PRIMARY KEY,
    tenant_id            BIGINT      NOT NULL DEFAULT 0,
    suite_type           VARCHAR(32) NOT NULL, -- rag_judge | nl2sql | ragas
    golden_set           VARCHAR(255) NOT NULL DEFAULT '',
    status               VARCHAR(16) NOT NULL DEFAULT 'running', -- running | completed | failed
    trigger_kind         VARCHAR(16) NOT NULL DEFAULT 'manual',  -- manual | cli | api
    triggered_by         VARCHAR(64) NOT NULL DEFAULT '',
    engine_source        VARCHAR(32) NOT NULL DEFAULT '',        -- llm_judge | python_ragas | go_fallback | sqlite_sandbox
    total_cases          INT         NOT NULL DEFAULT 0,
    passed_cases         INT         NOT NULL DEFAULT 0,
    failed_cases         INT         NOT NULL DEFAULT 0,
    summary_metrics_json TEXT        NOT NULL DEFAULT '{}',
    case_metrics_json    TEXT        NOT NULL DEFAULT '[]',
    langfuse_synced      BOOLEAN     NOT NULL DEFAULT FALSE,
    duration_ms          BIGINT      NOT NULL DEFAULT 0,
    error_message        TEXT        NOT NULL DEFAULT '',
    created_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at          TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_eval_deep_runs_tenant_created
    ON eval_deep_runs (tenant_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_eval_deep_runs_status
    ON eval_deep_runs (tenant_id, status);

CREATE TABLE IF NOT EXISTS eval_prompt_candidates (
    id                VARCHAR(36)      PRIMARY KEY,
    tenant_id         BIGINT           NOT NULL DEFAULT 0,
    agent_id          VARCHAR(64)      NOT NULL,
    optimizer         VARCHAR(64)      NOT NULL DEFAULT 'dspy_miprov2',
    suite_type        VARCHAR(32)      NOT NULL DEFAULT 'rag_judge',
    baseline_version  INT              NOT NULL DEFAULT 0,
    baseline_score    DOUBLE PRECISION NOT NULL DEFAULT 0,
    candidate_score   DOUBLE PRECISION NOT NULL DEFAULT 0,
    proposed_prompt   TEXT             NOT NULL,
    rationale         TEXT             NOT NULL DEFAULT '',
    metrics_json      TEXT             NOT NULL DEFAULT '{}',
    status            VARCHAR(16)      NOT NULL DEFAULT 'pending', -- pending | approved | rejected
    review_comment    TEXT             NOT NULL DEFAULT '',
    reviewed_by       VARCHAR(64)      NOT NULL DEFAULT '',
    reviewed_at       TIMESTAMPTZ,
    published_version INT              NOT NULL DEFAULT 0,
    ab_test_enabled   BOOLEAN          NOT NULL DEFAULT FALSE,
    created_by        VARCHAR(64)      NOT NULL DEFAULT '',
    created_at        TIMESTAMPTZ      NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_eval_prompt_candidates_tenant_status
    ON eval_prompt_candidates (tenant_id, status, created_at DESC);
