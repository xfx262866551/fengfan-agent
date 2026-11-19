// Package types — 评测中台的类型定义（任务92/A72②）。
//
// 纪律（R2.3）：这两张表只存元数据与判定结果，**不存**答案文本、
// 模型输出、引用正文。沿用项目「审计只记元数据」的约束，
// 避免把公司文档内容复制进评测历史。
package types

import "time"

// EvalRunStatus 是一次跑批的生命周期状态。
type EvalRunStatus string

const (
	// EvalRunRunning 进行中：同一时刻应当至多一条（design.md D5）。
	EvalRunRunning EvalRunStatus = "running"
	// EvalRunCompleted 正常结束（不管通过多少题）。
	EvalRunCompleted EvalRunStatus = "completed"
	// EvalRunFailed 基础设施失败（连不上库、黄金集读不到等）。
	EvalRunFailed EvalRunStatus = "failed"
)

// EvalTriggerKind 说明这次跑批是谁触发的。
type EvalTriggerKind string

const (
	EvalTriggerManual EvalTriggerKind = "manual" // 网页点「跑一次」
	EvalTriggerCLI    EvalTriggerKind = "cli"    // 命令行
)

// EvalRun 对应 eval_runs 一行：一次跑批。
type EvalRun struct {
	ID          int64           `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	StartedAt   time.Time       `gorm:"column:started_at;not null" json:"started_at"`
	FinishedAt  *time.Time      `gorm:"column:finished_at" json:"finished_at,omitempty"`
	Status      EvalRunStatus   `gorm:"column:status;type:varchar(16);not null" json:"status"`
	TriggerKind EvalTriggerKind `gorm:"column:trigger_kind;type:varchar(16);not null" json:"trigger_kind"`
	TriggeredBy string          `gorm:"column:triggered_by;type:varchar(64)" json:"triggered_by,omitempty"`
	TotalCases  int             `gorm:"column:total_cases;not null" json:"total_cases"`
	PassedCases int             `gorm:"column:passed_cases" json:"passed_cases"`
	FailedCases int             `gorm:"column:failed_cases" json:"failed_cases"`
	DurationMS  int64           `gorm:"column:duration_ms" json:"duration_ms"`
	ErrorMsg    string          `gorm:"column:error_message" json:"error_message,omitempty"`
	GoldenSet   string          `gorm:"column:golden_set;type:varchar(255)" json:"golden_set,omitempty"`
	TenantID    uint64          `gorm:"column:tenant_id;not null;default:0" json:"tenant_id"`
	CreatedAt   time.Time       `gorm:"column:created_at;not null" json:"created_at"`
	DeletedAt   *time.Time      `gorm:"column:deleted_at;index" json:"-"`
}

// TableName 固定表名（GORM 默认会复数化成 eval_runs，这里显式声明避免歧义）。
func (EvalRun) TableName() string { return "eval_runs" }

// EvalCaseRecord 对应 eval_case_results 一行：一题的判定结果。
//
// 注意字段：没有 Answer/Content/Output。只有「过没过、为什么没过、
// 命中哪些库」这些元数据。
type EvalCaseRecord struct {
	ID            int64     `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	RunID         int64     `gorm:"column:run_id;not null;index" json:"run_id"`
	CaseIndex     int       `gorm:"column:case_index;not null" json:"case_index"`
	Question      string    `gorm:"column:question;type:text;not null" json:"question"`
	Passed        bool      `gorm:"column:passed;not null" json:"passed"`
	FailureReason string    `gorm:"column:failure_reason;type:varchar(32)" json:"failure_reason,omitempty"`
	ExpectedKBIDs string    `gorm:"column:expected_kb_ids;type:text" json:"expected_kb_ids,omitempty"`
	ActualKBIDs   string    `gorm:"column:actual_kb_ids;type:text" json:"actual_kb_ids,omitempty"`
	DurationMS    int64     `gorm:"column:duration_ms" json:"duration_ms"`
	CreatedAt     time.Time `gorm:"column:created_at;not null" json:"created_at"`
}

// TableName 固定表名。
func (EvalCaseRecord) TableName() string { return "eval_case_results" }

// EvalRunCompare 是「这次 vs 上一次」的对比结果（design.md D4）。
//
// 按**问题文本**对齐，不按 case_index：加题/调顺序不会错位。
type EvalRunCompare struct {
	// PreviousRunID 为 0 表示没有可对比的历史。
	PreviousRunID int64 `json:"previous_run_id"`
	CurrentRunID  int64 `json:"current_run_id"`

	// PassedDelta 通过数变化（正数 = 变好）。
	PassedDelta int `json:"passed_delta"`

	// Regressions 由绿转红：上次过、这次没过。**前端置顶高亮**（R3.2）。
	Regressions []EvalCaseDiff `json:"regressions"`
	// Fixes 由红转绿：上次没过、这次过了。
	Fixes []EvalCaseDiff `json:"fixes"`
	// AddedCases 这次新增的题（上次没有同题文本）。
	AddedCases []EvalCaseDiff `json:"added_cases"`
	// RemovedCases 上次有、这次没有的题。
	RemovedCases []EvalCaseDiff `json:"removed_cases"`
}

// EvalCaseDiff 是单题在两轮之间的变化。
type EvalCaseDiff struct {
	Question string `json:"question"`
	// PreviousPassed / CurrentPassed 在「新增」「删除」两类里只有一侧有效。
	PreviousPassed bool   `json:"previous_passed"`
	CurrentPassed  bool   `json:"current_passed"`
	PreviousReason string `json:"previous_reason,omitempty"`
	CurrentReason  string `json:"current_reason,omitempty"`
}
