-- Migration: 000068_agent_trajectories
-- Description: Agent 执行轨迹表（任务130/A72②，SQLite 版，对应 versioned/000162）
-- 与 versioned/000162 同构；SQLite 不支持部分索引，用普通索引。
-- 隐私红线：tool_sequence 只落工具名/耗时/重试/成功与脱敏参数摘要，不落原文。

CREATE TABLE IF NOT EXISTS agent_trajectories (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id          INTEGER NOT NULL DEFAULT 0,
    session_id         VARCHAR(64),
    message_id         VARCHAR(64),
    user_id            VARCHAR(64),
    agent_id           VARCHAR(64),
    total_steps        INTEGER NOT NULL DEFAULT 0,
    tool_sequence      TEXT,
    retry_count        INTEGER NOT NULL DEFAULT 0,
    total_duration_ms  INTEGER NOT NULL DEFAULT 0,
    outcome            VARCHAR(16) NOT NULL DEFAULT 'completed',
    created_at         DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_agent_trajectories_recent
    ON agent_trajectories (tenant_id, created_at DESC);
