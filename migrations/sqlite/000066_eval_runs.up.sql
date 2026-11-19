-- Migration: 000066_eval_runs
-- Description: 评测中台跑批运行表 + 逐题结果表（任务92/A72②，SQLite 版，对应 versioned/000158）
-- 与 versioned/000158 保持同构；SQLite 不支持部分索引，改用普通索引。
--
-- 保留策略：每次成功完成后软删超出最近 50 次的旧记录。
-- 并发：事务内查 status='running' 行，至多一条（应用层保证）。

CREATE TABLE IF NOT EXISTS eval_runs (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    started_at    DATETIME NOT NULL,
    finished_at   DATETIME,
    status        VARCHAR(16) NOT NULL,
    trigger_kind  VARCHAR(16) NOT NULL,
    triggered_by  VARCHAR(64),
    total_cases   INTEGER NOT NULL DEFAULT 0,
    passed_cases  INTEGER,
    failed_cases  INTEGER,
    duration_ms   INTEGER,
    error_message TEXT,
    golden_set    VARCHAR(255),
    tenant_id     INTEGER NOT NULL DEFAULT 0,
    created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at    DATETIME
);

CREATE INDEX IF NOT EXISTS idx_eval_runs_recent ON eval_runs (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_eval_runs_running ON eval_runs (status);

CREATE TABLE IF NOT EXISTS eval_case_results (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    run_id          INTEGER NOT NULL REFERENCES eval_runs (id) ON DELETE CASCADE,
    case_index      INTEGER NOT NULL,
    question        TEXT NOT NULL,
    passed          INTEGER NOT NULL,
    failure_reason  VARCHAR(32),
    expected_kb_ids TEXT,
    actual_kb_ids   TEXT,
    duration_ms     INTEGER,
    created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_eval_case_results_run ON eval_case_results (run_id, case_index);
