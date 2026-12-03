package types

// 任务187/A98：AI 数字员工工位的**只读脱敏运行摘要**（白名单 DTO）。
//
// 隐私铁律（任务171/180/184 一致）：AI 工位抽屉只允许展示
// 「跑了什么类型的任务、成没成功、什么时候跑、耗时多久」这四类元数据。
//
// 以下字段在本文件中**物理上不可填**，因此不可能被序列化出去：
//   - 智能体系统提示词（system_prompt / agent prompt）
//   - 员工原始提问与 AI 回复正文（query / answer / content / messages）
//   - 个人知识库名称与内容（personal_kb_name / kb content）
//   - 自动化指令正文（automation.description / action payload）
//   - 运行错误原文（可能含内部路径、SQL、凭据片段）与外部库 SQL 摘要
//
// 错误只以**白名单枚举**呈现（timeout / failed / cancelled / unknown），
// 由服务层映射，绝不回传原始 error 字符串。

// OfficeAIActivityKind 是 AI 工位活动类型（白名单枚举）。
type OfficeAIActivityKind string

const (
	// OfficeAIActivityAgentChat 表示共享智能体完成的一次会话轮次。
	OfficeAIActivityAgentChat OfficeAIActivityKind = "agent_chat"
	// OfficeAIActivityAgentRunning 表示共享智能体仍在执行中。
	OfficeAIActivityAgentRunning OfficeAIActivityKind = "agent_running"
	// OfficeAIActivityAutomationRun 表示定时自动化的一次运行。
	OfficeAIActivityAutomationRun OfficeAIActivityKind = "automation_run"
)

// OfficeAIOutcome 是活动结果（白名单枚举，绝不回传原始错误串）。
type OfficeAIOutcome string

const (
	OfficeAIOutcomeSuccess   OfficeAIOutcome = "success"
	OfficeAIOutcomeFailed    OfficeAIOutcome = "failed"
	OfficeAIOutcomeRunning   OfficeAIOutcome = "running"
	OfficeAIOutcomePending   OfficeAIOutcome = "pending"
	OfficeAIOutcomeCancelled OfficeAIOutcome = "cancelled"
	OfficeAIOutcomeTimeout   OfficeAIOutcome = "timeout"
	OfficeAIOutcomeUnknown   OfficeAIOutcome = "unknown"
)

// OfficeAIActivity 是一条脱敏活动记录。
//
// Label 是**由服务端按类型生成**的固定文案键（前端本地化），
// 不是从运行数据里截取的文本——因此不可能夹带原文。
type OfficeAIActivity struct {
	ID string `json:"id"`
	// Kind 是活动类型：agent_chat / agent_running / automation_run。
	Kind OfficeAIActivityKind `json:"kind" extensions:"x-agent"`
	// Outcome 是白名单结果枚举。
	Outcome OfficeAIOutcome `json:"outcome" extensions:"x-agent"`
	// Label 是文案键（如 aiOffice.activity.agentChat），前端按语言渲染。
	Label string `json:"label" extensions:"x-agent"`
	// At 是发生时间（RFC3339）。
	At string `json:"at" extensions:"x-agent"`
	// DurationMS 是执行耗时（毫秒，0 表示未知/未结束）。
	DurationMS int64 `json:"duration_ms" extensions:"x-agent"`
}

// OfficeAIRunSummary 是点击 AI 工位时返回的只读摘要。
//
// 任务192/A103：整份结构都是既有的隐私白名单 DTO（只有状态枚举、脱敏文案、
// 计数与耗时，物理不含 prompt/正文/文件名），因此整体投影给操作目录是安全的。
type OfficeAIRunSummary struct {
	// UserID 形如 ai:ai_agent:<id> / ai:ai_automation:<id>，与 PresenceItem 一致。
	UserID string `json:"user_id" extensions:"x-agent=seat_user_id"`
	// EntityID 是底层智能体或自动化的 ID（可公开，用于管理面跳转）。
	EntityID string `json:"entity_id" extensions:"x-agent"`
	// SeatKind 是 ai_agent / ai_automation。
	SeatKind OfficeSeatKind `json:"seat_kind" extensions:"x-agent"`
	// Name 是显示名（智能体/自动化名称，非提示词）。
	Name string `json:"name" extensions:"x-agent"`
	// DeptTenantID / DeptName 是被派驻的部门。
	DeptTenantID uint64 `json:"dept_tenant_id" extensions:"x-agent"`
	DeptName     string `json:"dept_name" extensions:"x-agent"`
	// Status / ScreenBadge / TopicLabel 与 PresenceItem 同源（脱敏文案）。
	Status      OfficePresenceStatus `json:"status" extensions:"x-agent"`
	ScreenBadge string               `json:"screen_badge" extensions:"x-agent"`
	TopicLabel  string               `json:"topic_label" extensions:"x-agent"`
	// WindowDays 固定为 7（近 7 日），显式回传便于前端文案。
	WindowDays int `json:"window_days" extensions:"x-agent"`
	// SuccessCount / FailedCount 是近 7 日成功与失败次数。
	SuccessCount int `json:"success_count" extensions:"x-agent"`
	FailedCount  int `json:"failed_count" extensions:"x-agent"`
	// RunningCount 是当前仍在执行的数量（0/1）。
	RunningCount int `json:"running_count" extensions:"x-agent"`
	// Activities 是近 7 日脱敏活动（最多 20 条，按时间倒序）。
	Activities []*OfficeAIActivity `json:"activities" extensions:"x-agent"`
	// GeneratedAt 是响应生成时间。
	GeneratedAt string `json:"generated_at" extensions:"x-agent"`
}
