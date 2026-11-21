-- Migration: 000067_agent_trajectories
-- Description: Agent 执行轨迹表（任务130/A72②，MySQL 版，对应 versioned/000162）
-- 与 versioned/000162 同构。TIMESTAMPTZ → DATETIME；BIGSERIAL → BIGINT AUTO_INCREMENT。
-- 隐私红线：tool_sequence 只落工具名/耗时/重试/成功与脱敏参数摘要，不落原文。

CREATE TABLE IF NOT EXISTS agent_trajectories (
    id                 BIGINT AUTO_INCREMENT PRIMARY KEY,
    tenant_id          BIGINT NOT NULL DEFAULT 0,
    session_id         VARCHAR(64) NULL,
    message_id         VARCHAR(64) NULL,
    user_id            VARCHAR(64) NULL,
    agent_id           VARCHAR(64) NULL,
    total_steps        INT NOT NULL DEFAULT 0,
    tool_sequence      TEXT NULL,
    retry_count        INT NOT NULL DEFAULT 0,
    total_duration_ms  BIGINT NOT NULL DEFAULT 0,
    outcome            VARCHAR(16) NOT NULL DEFAULT 'completed',
    created_at         DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    INDEX idx_agent_trajectories_recent (tenant_id, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
