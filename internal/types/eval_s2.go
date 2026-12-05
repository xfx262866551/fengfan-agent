package types

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// EvalSuiteType distinguishes S2 deep evaluation suites.
type EvalSuiteType string

const (
	EvalSuiteRAGJudge EvalSuiteType = "rag_judge"
	EvalSuiteNL2SQL   EvalSuiteType = "nl2sql"
	EvalSuiteRAGAS    EvalSuiteType = "ragas"
)

// IsValid checks whether the suite type is one of the supported S2 suites.
func (t EvalSuiteType) IsValid() bool {
	return t == EvalSuiteRAGJudge || t == EvalSuiteNL2SQL || t == EvalSuiteRAGAS
}

// EvalPromptCandidateStatus represents the review workflow state of a DSPy candidate prompt.
type EvalPromptCandidateStatus string

const (
	EvalCandidatePending  EvalPromptCandidateStatus = "pending"
	EvalCandidateApproved EvalPromptCandidateStatus = "approved"
	EvalCandidateRejected EvalPromptCandidateStatus = "rejected"
)

// EvalDeepRun persists one S2 deep evaluation run (metadata + numerical metrics ONLY;
// zero raw KB document chunks or private user answer text per R2.3 / A72⑧).
type EvalDeepRun struct {
	ID                 string          `gorm:"column:id;type:varchar(36);primaryKey" json:"id"`
	TenantID           uint64          `gorm:"column:tenant_id;not null;index" json:"tenant_id"`
	AgentID            string          `gorm:"column:agent_id;type:varchar(64);not null;default:''" json:"agent_id,omitempty"`
	PromptVersion      int             `gorm:"column:prompt_version;not null;default:0" json:"prompt_version,omitempty"`
	WorkflowID         string          `gorm:"column:workflow_id;type:varchar(64);not null;default:''" json:"workflow_id,omitempty"`
	WorkflowVersion    int             `gorm:"column:workflow_version;not null;default:0" json:"workflow_version,omitempty"`
	SuiteType          EvalSuiteType   `gorm:"column:suite_type;type:varchar(32);not null" json:"suite_type"`
	GoldenSet          string          `gorm:"column:golden_set;type:varchar(255);not null;default:''" json:"golden_set"`
	Status             EvalRunStatus   `gorm:"column:status;type:varchar(16);not null;default:'running'" json:"status"`
	TriggerKind        EvalTriggerKind `gorm:"column:trigger_kind;type:varchar(16);not null;default:'manual'" json:"trigger_kind"`
	TriggeredBy        string          `gorm:"column:triggered_by;type:varchar(64);not null;default:''" json:"triggered_by"`
	EngineSource       string          `gorm:"column:engine_source;type:varchar(32);not null;default:''" json:"engine_source"`
	TotalCases         int             `gorm:"column:total_cases;not null;default:0" json:"total_cases"`
	PassedCases        int             `gorm:"column:passed_cases;not null;default:0" json:"passed_cases"`
	FailedCases        int             `gorm:"column:failed_cases;not null;default:0" json:"failed_cases"`
	SummaryMetricsJSON string          `gorm:"column:summary_metrics_json;type:text;not null;default:'{}'" json:"-"`
	CaseMetricsJSON    string          `gorm:"column:case_metrics_json;type:text;not null;default:'[]'" json:"-"`
	LangfuseSynced     bool            `gorm:"column:langfuse_synced;not null;default:false" json:"langfuse_synced"`
	DurationMS         int64           `gorm:"column:duration_ms;not null;default:0" json:"duration_ms"`
	ErrorMessage       string          `gorm:"column:error_message;type:text;not null;default:''" json:"error_message,omitempty"`
	CreatedAt          time.Time       `gorm:"column:created_at;not null" json:"created_at"`
	FinishedAt         *time.Time      `gorm:"column:finished_at" json:"finished_at,omitempty"`

	// Hydrated JSON fields for HTTP responses (not stored as separate columns).
	SummaryMetrics map[string]float64   `gorm:"-" json:"summary_metrics,omitempty"`
	CaseMetrics    []EvalDeepCaseMetric `gorm:"-" json:"case_metrics,omitempty"`
}

func (EvalDeepRun) TableName() string { return "eval_deep_runs" }

func (r *EvalDeepRun) BeforeCreate(_ *gorm.DB) error {
	if r.ID == "" {
		r.ID = uuid.NewString()
	}
	if r.CreatedAt.IsZero() {
		r.CreatedAt = time.Now().UTC()
	}
	if r.SummaryMetricsJSON == "" {
		r.SummaryMetricsJSON = "{}"
	}
	if r.CaseMetricsJSON == "" {
		r.CaseMetricsJSON = "[]"
	}
	return nil
}

// EvalDeepCaseMetric stores per-case numerical scores and classification metadata ONLY
// (no raw document snippets or user answer contents).
type EvalDeepCaseMetric struct {
	CaseIndex     int                `json:"case_index"`
	CaseID        string             `json:"case_id,omitempty"`
	Category      string             `json:"category,omitempty"`
	Question      string             `json:"question"`
	Passed        bool               `json:"passed"`
	FailureReason string             `json:"failure_reason,omitempty"`
	Scores        map[string]float64 `json:"scores"`
	DurationMS    int64              `json:"duration_ms"`
	TraceID       string             `json:"trace_id,omitempty"`
}

// EvalPromptCandidate represents an offline-optimized (e.g. DSPy MIPROv2) prompt
// queued for Company Admin review and one-click publication into S4 Prompt Versions.
type EvalPromptCandidate struct {
	ID               string                    `gorm:"column:id;type:varchar(36);primaryKey" json:"id"`
	TenantID         uint64                    `gorm:"column:tenant_id;not null;index" json:"tenant_id"`
	AgentID          string                    `gorm:"column:agent_id;type:varchar(64);not null" json:"agent_id"`
	Optimizer        string                    `gorm:"column:optimizer;type:varchar(64);not null;default:'dspy_miprov2'" json:"optimizer"`
	SuiteType        EvalSuiteType             `gorm:"column:suite_type;type:varchar(32);not null;default:'rag_judge'" json:"suite_type"`
	BaselineVersion  int                       `gorm:"column:baseline_version;not null;default:0" json:"baseline_version"`
	BaselineScore    float64                   `gorm:"column:baseline_score;not null;default:0" json:"baseline_score"`
	CandidateScore   float64                   `gorm:"column:candidate_score;not null;default:0" json:"candidate_score"`
	ProposedPrompt   string                    `gorm:"column:proposed_prompt;type:text;not null" json:"proposed_prompt"`
	Rationale        string                    `gorm:"column:rationale;type:text;not null;default:''" json:"rationale"`
	MetricsJSON      string                    `gorm:"column:metrics_json;type:text;not null;default:'{}'" json:"-"`
	Status           EvalPromptCandidateStatus `gorm:"column:status;type:varchar(16);not null;default:'pending'" json:"status"`
	ReviewComment    string                    `gorm:"column:review_comment;type:text;not null;default:''" json:"review_comment,omitempty"`
	ReviewedBy       string                    `gorm:"column:reviewed_by;type:varchar(64);not null;default:''" json:"reviewed_by,omitempty"`
	ReviewedAt       *time.Time                `gorm:"column:reviewed_at" json:"reviewed_at,omitempty"`
	PublishedVersion int                       `gorm:"column:published_version;not null;default:0" json:"published_version,omitempty"`
	ABTestEnabled    bool                      `gorm:"column:ab_test_enabled;not null;default:false" json:"ab_test_enabled"`
	CreatedBy        string                    `gorm:"column:created_by;type:varchar(64);not null;default:''" json:"created_by,omitempty"`
	CreatedAt        time.Time                 `gorm:"column:created_at;not null" json:"created_at"`

	Metrics map[string]float64 `gorm:"-" json:"metrics,omitempty"`
}

func (EvalPromptCandidate) TableName() string { return "eval_prompt_candidates" }

func (c *EvalPromptCandidate) BeforeCreate(_ *gorm.DB) error {
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now().UTC()
	}
	if c.Status == "" {
		c.Status = EvalCandidatePending
	}
	if c.MetricsJSON == "" {
		c.MetricsJSON = "{}"
	}
	return nil
}
