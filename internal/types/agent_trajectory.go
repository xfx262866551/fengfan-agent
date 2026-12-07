package types

import (
	"time"
)

// AgentTrajectory 是一次 Agent 回合的执行轨迹（任务130/A72②，PRD 7.2-44）。
//
// 与 audit_logs 的分工：
//   - audit_logs 记「谁对什么做了什么」（合规，逐条不可变）；
//   - agent_trajectories 记「这一回合调了哪些工具、先后顺序、各步耗时、
//     重试次数」（性能与稳定性分析，按回合聚合）。
//
// 隐私红线（A72⑧）：ToolSequence 里只允许工具名、耗时、重试序号、成功状态
// 与脱敏后的参数摘要。**不得**落库用户原始长文本、模型回答全文、
// 检索到的文档正文——这条与 eval_case_results「不存答案文本」同一纪律。
type AgentTrajectory struct {
	ID         int64  `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	TenantID   uint64 `gorm:"column:tenant_id;not null;default:0" json:"tenant_id"`
	SessionID  string `gorm:"column:session_id;type:varchar(64)" json:"session_id,omitempty"`
	RequestID  string `gorm:"column:request_id;type:varchar(128);not null;default:''" json:"request_id,omitempty"`
	MessageID  string `gorm:"column:message_id;type:varchar(64)" json:"message_id,omitempty"`
	UserID     string `gorm:"column:user_id;type:varchar(64)" json:"user_id,omitempty"`
	AgentID    string `gorm:"column:agent_id;type:varchar(64)" json:"agent_id,omitempty"`
	TotalSteps int    `gorm:"column:total_steps;not null;default:0" json:"total_steps"`
	// ToolSequence 是 ToolStep 数组的 JSON 文本（见下）。
	ToolSequence    string    `gorm:"column:tool_sequence;type:text" json:"tool_sequence,omitempty"`
	RetryCount      int       `gorm:"column:retry_count;not null;default:0" json:"retry_count"`
	TotalDurationMS int64     `gorm:"column:total_duration_ms;not null;default:0" json:"total_duration_ms"`
	Outcome         string    `gorm:"column:outcome;type:varchar(16);not null;default:'completed'" json:"outcome"`
	CreatedAt       time.Time `gorm:"column:created_at;not null" json:"created_at"`
}

// TableName 固定表名。
func (AgentTrajectory) TableName() string { return "agent_trajectories" }

// Agent 轨迹的三种终点（对应三个常量的语义：正常完成 / 出错 / 被用户中止）。
const (
	AgentTrajectoryCompleted = "completed"
	AgentTrajectoryFailed    = "failed"
	AgentTrajectoryAborted   = "aborted"
)

// ToolStep 是轨迹里的一步工具调用。
//
// ArgsDigest 是**脱敏摘要**，不是原始参数：调用方只放工具名、资源标识
// （如 skill://office-gongwen）或对象名列表（如 tables=["oa_attendance_records"]），
// 绝不落库用户提问原文或文件正文。
type ToolStep struct {
	Step         int    `json:"step"`
	Tool         string `json:"tool"`
	DurationMS   int64  `json:"duration_ms"`
	RetryAttempt int    `json:"retry_attempt"`
	Success      bool   `json:"success"`
	ArgsDigest   string `json:"args_digest,omitempty"`
}
