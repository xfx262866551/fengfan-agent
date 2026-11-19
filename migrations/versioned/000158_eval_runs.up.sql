-- 评测中台：跑批运行表 + 逐题结果表（任务92/A72②）
-- 一次跑批 = eval_runs 一行；一题 = eval_case_results 一行。
--
-- 保留策略：每次成功完成后软删超出最近 50 次的旧记录（design.md D6）。
-- 并发：事务内 SELECT ... FOR UPDATE 查 status='running' 行，至多一条（D5）。
CREATE TABLE IF NOT EXISTS eval_runs (
    id            BIGSERIAL PRIMARY KEY,
    started_at    TIMESTAMPTZ NOT NULL,
    finished_at   TIMESTAMPTZ,
    -- running | completed | failed
    status        VARCHAR(16) NOT NULL,
    -- manual（网页）| cli（命令行）
    trigger_kind  VARCHAR(16) NOT NULL,
    -- 触发人用户 ID；CLI 写 'cli'
    triggered_by  VARCHAR(64),
    total_cases   INT NOT NULL DEFAULT 0,
    passed_cases  INT,
    failed_cases  INT,
    duration_ms   BIGINT,
    error_message TEXT,
    -- 黄金集标识（文件名或题库名），便于区分不同题集的跑批
    golden_set    VARCHAR(255),
    tenant_id     BIGINT NOT NULL DEFAULT 0,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at    TIMESTAMPTZ
);

-- 历史列表按时间倒序 + 只看未删除。
CREATE INDEX IF NOT EXISTS idx_eval_runs_recent
    ON eval_runs (created_at DESC) WHERE deleted_at IS NULL;

-- 并发控制：查 running 行时走这条索引（部分索引只覆盖 running）。
CREATE INDEX IF NOT EXISTS idx_eval_runs_running
    ON eval_runs (status) WHERE status = 'running';

-- 逐题结果。刻意**不存**答案文本、模型输出、引用片段（R2.3）：
-- 沿用项目「审计只记元数据」的纪律，避免把公司文档内容复制进评测表。
CREATE TABLE IF NOT EXISTS eval_case_results (
    id              BIGSERIAL PRIMARY KEY,
    run_id          BIGINT NOT NULL REFERENCES eval_runs (id) ON DELETE CASCADE,
    -- YAML 里的顺序（仅供展示；对比按 question 文本对齐，见 design.md D4）
    case_index      INT NOT NULL,
    question        TEXT NOT NULL,
    passed          BOOLEAN NOT NULL,
    -- untraceable | kb_mismatch | phrase_miss | should_be_empty | error
    failure_reason  VARCHAR(32),
    -- JSON 数组文本（期望库 / 实际命中的库）
    expected_kb_ids TEXT,
    actual_kb_ids   TEXT,
    duration_ms     BIGINT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 详情页按 run 取全部逐题结果。
CREATE INDEX IF NOT EXISTS idx_eval_case_results_run
    ON eval_case_results (run_id, case_index);
