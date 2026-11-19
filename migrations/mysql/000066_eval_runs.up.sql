-- Migration: 000066_eval_runs
-- Description: 评测中台跑批运行表 + 逐题结果表（任务92/A72②，MySQL 版，对应 versioned/000158）
-- 与 versioned/000158 保持同构。MySQL 不支持部分索引，用普通索引。
-- TIMESTAMPTZ → DATETIME；BIGSERIAL → BIGINT AUTO_INCREMENT。

CREATE TABLE IF NOT EXISTS eval_runs (
    id            BIGINT AUTO_INCREMENT PRIMARY KEY,
    started_at    DATETIME NOT NULL,
    finished_at   DATETIME NULL,
    status        VARCHAR(16) NOT NULL,
    trigger_kind  VARCHAR(16) NOT NULL,
    triggered_by  VARCHAR(64) NULL,
    total_cases   INT NOT NULL DEFAULT 0,
    passed_cases  INT NULL,
    failed_cases  INT NULL,
    duration_ms   BIGINT NULL,
    error_message TEXT NULL,
    golden_set    VARCHAR(255) NULL,
    tenant_id     BIGINT NOT NULL DEFAULT 0,
    created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at    DATETIME NULL,
    INDEX idx_eval_runs_recent (created_at),
    INDEX idx_eval_runs_running (status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS eval_case_results (
    id              BIGINT AUTO_INCREMENT PRIMARY KEY,
    run_id          BIGINT NOT NULL,
    case_index      INT NOT NULL,
    question        TEXT NOT NULL,
    passed          TINYINT(1) NOT NULL,
    failure_reason  VARCHAR(32) NULL,
    expected_kb_ids TEXT NULL,
    actual_kb_ids   TEXT NULL,
    duration_ms     BIGINT NULL,
    created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    INDEX idx_eval_case_results_run (run_id, case_index),
    CONSTRAINT fk_eval_case_results_run FOREIGN KEY (run_id) REFERENCES eval_runs (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
