-- 任务130/A72②（PRD 7.2-44）：Agent 执行轨迹记录表。
--
-- 与 audit_logs 职责分离：
--   audit_logs 记「谁在何时对什么做了什么」（合规追溯，逐条不可变）；
--   agent_trajectories 记「一次任务调了哪些工具、先后顺序、各步耗时、
--     重试次数」（性能与稳定性分析，按回合聚合）。
--
-- 隐私红线（A72⑧）：tool_sequence 只落工具名、耗时、重试序号、成功状态与
-- 脱敏后的参数摘要（如 skill://office-gongwen、tables=["oa_attendance_records"]）。
-- **不落库**用户原始长文本、模型回答全文、检索到的文档正文。
CREATE TABLE IF NOT EXISTS agent_trajectories (
    id                 BIGSERIAL PRIMARY KEY,
    tenant_id          BIGINT NOT NULL DEFAULT 0,
    session_id         VARCHAR(64),
    message_id         VARCHAR(64),
    user_id            VARCHAR(64),
    agent_id           VARCHAR(64),
    -- 本回合实际发生的工具调用步数
    total_steps        INT NOT NULL DEFAULT 0,
    -- [{"step":1,"tool":"read_file","duration_ms":12,"retry_attempt":1,"success":true,"args_digest":"..."}]
    tool_sequence      TEXT,
    -- 发生重试的工具调用次数（同一步骤的重复尝试）
    retry_count        INT NOT NULL DEFAULT 0,
    total_duration_ms  BIGINT NOT NULL DEFAULT 0,
    -- completed | failed | aborted
    outcome            VARCHAR(16) NOT NULL DEFAULT 'completed',
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 评测中台按租户取最近 N 条（列表接口），时间倒序是唯一访问模式。
CREATE INDEX IF NOT EXISTS idx_agent_trajectories_recent
    ON agent_trajectories (tenant_id, created_at DESC);

COMMENT ON TABLE agent_trajectories IS 'Agent 执行轨迹（工具调用序列/耗时/重试），不含用户原文';
COMMENT ON COLUMN agent_trajectories.tool_sequence IS '工具调用序列 JSON（仅工具名/耗时/重试/成功/脱敏参数摘要）';
COMMENT ON COLUMN agent_trajectories.outcome IS 'completed / failed / aborted';
