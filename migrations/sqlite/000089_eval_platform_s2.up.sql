-- Migration: 000089_eval_platform_s2 (SQLite)
-- S2 评测平台深化：与 PostgreSQL 000185 对齐。

CREATE TABLE IF NOT EXISTS eval_deep_runs (
    id                   TEXT    PRIMARY KEY,
    tenant_id            INTEGER NOT NULL DEFAULT 0,
    suite_type           TEXT    NOT NULL,
    golden_set           TEXT    NOT NULL DEFAULT '',
    status               TEXT    NOT NULL DEFAULT 'running',
    trigger_kind         TEXT    NOT NULL DEFAULT 'manual',
    triggered_by         TEXT    NOT NULL DEFAULT '',
    engine_source        TEXT    NOT NULL DEFAULT '',
    total_cases          INTEGER NOT NULL DEFAULT 0,
    passed_cases         INTEGER NOT NULL DEFAULT 0,
    failed_cases         INTEGER NOT NULL DEFAULT 0,
    summary_metrics_json TEXT    NOT NULL DEFAULT '{}',
    case_metrics_json    TEXT    NOT NULL DEFAULT '[]',
    langfuse_synced      INTEGER NOT NULL DEFAULT 0,
    duration_ms          INTEGER NOT NULL DEFAULT 0,
    error_message        TEXT    NOT NULL DEFAULT '',
    created_at           DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    finished_at          DATETIME
);

CREATE INDEX IF NOT EXISTS idx_eval_deep_runs_tenant_created
    ON eval_deep_runs (tenant_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_eval_deep_runs_status
    ON eval_deep_runs (tenant_id, status);

CREATE TABLE IF NOT EXISTS eval_prompt_candidates (
    id                TEXT     PRIMARY KEY,
    tenant_id         INTEGER  NOT NULL DEFAULT 0,
    agent_id          TEXT     NOT NULL,
    optimizer         TEXT     NOT NULL DEFAULT 'dspy_miprov2',
    suite_type        TEXT     NOT NULL DEFAULT 'rag_judge',
    baseline_version  INTEGER  NOT NULL DEFAULT 0,
    baseline_score    REAL     NOT NULL DEFAULT 0,
    candidate_score   REAL     NOT NULL DEFAULT 0,
    proposed_prompt   TEXT     NOT NULL,
    rationale         TEXT     NOT NULL DEFAULT '',
    metrics_json      TEXT     NOT NULL DEFAULT '{}',
    status            TEXT     NOT NULL DEFAULT 'pending',
    review_comment    TEXT     NOT NULL DEFAULT '',
    reviewed_by       TEXT     NOT NULL DEFAULT '',
    reviewed_at       DATETIME,
    published_version INTEGER  NOT NULL DEFAULT 0,
    ab_test_enabled   INTEGER  NOT NULL DEFAULT 0,
    created_by        TEXT     NOT NULL DEFAULT '',
    created_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_eval_prompt_candidates_tenant_status
    ON eval_prompt_candidates (tenant_id, status, created_at DESC);
