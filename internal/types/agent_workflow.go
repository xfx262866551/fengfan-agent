package types

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Workflow node types (12 core types, including sub_agent merged from S6).
const (
	WorkflowNodeTrigger       = "trigger"
	WorkflowNodeLLM           = "llm"
	WorkflowNodeKBRetrieval   = "kb_retrieval"
	WorkflowNodeExternalDB    = "external_db"
	WorkflowNodeCode          = "code"
	WorkflowNodeHTTPRequest   = "http_request"
	WorkflowNodeCondition     = "condition"
	WorkflowNodeLoop          = "loop"
	WorkflowNodeHumanApproval = "human_approval"
	WorkflowNodeSubAgent      = "sub_agent"
	WorkflowNodeVariable      = "variable"
	WorkflowNodeOutput        = "output"
)

// ValidWorkflowNodeTypes is the exhaustive whitelist of supported node types.
var ValidWorkflowNodeTypes = map[string]bool{
	WorkflowNodeTrigger:       true,
	WorkflowNodeLLM:           true,
	WorkflowNodeKBRetrieval:   true,
	WorkflowNodeExternalDB:    true,
	WorkflowNodeCode:          true,
	WorkflowNodeHTTPRequest:   true,
	WorkflowNodeCondition:     true,
	WorkflowNodeLoop:          true,
	WorkflowNodeHumanApproval: true,
	WorkflowNodeSubAgent:      true,
	WorkflowNodeVariable:      true,
	WorkflowNodeOutput:        true,
}

// Workflow trigger types.
const (
	WorkflowTriggerManual    = "manual"
	WorkflowTriggerScheduled = "scheduled"
	WorkflowTriggerWebhook   = "webhook"
	WorkflowTriggerEvent     = "event"
	WorkflowTriggerAgentTool = "agent_tool"
)

// Workflow run statuses.
const (
	WorkflowRunPending         = "pending"
	WorkflowRunRunning         = "running"
	WorkflowRunWaitingApproval = "waiting_approval"
	WorkflowRunCompleted       = "completed"
	WorkflowRunFailed          = "failed"
	WorkflowRunCancelled       = "cancelled"
)

// Workflow node execution statuses.
const (
	WorkflowNodeStatusPending         = "pending"
	WorkflowNodeStatusRunning         = "running"
	WorkflowNodeStatusWaitingApproval = "waiting_approval"
	WorkflowNodeStatusCompleted       = "completed"
	WorkflowNodeStatusFailed          = "failed"
	WorkflowNodeStatusSkipped         = "skipped"
	WorkflowNodeStatusCancelled       = "cancelled"
)

// Approval decision statuses on human_approval nodes.
const (
	WorkflowApprovalPending  = "pending"
	WorkflowApprovalApproved = "approved"
	WorkflowApprovalRejected = "rejected"
)

// Safety & structural bounds for workflow DAGs.
const (
	MaxWorkflowNodes          = 100
	MaxWorkflowEdges          = 300
	MaxWorkflowLoopIterations = 50
	DefaultWorkflowWaveLimit  = 4
)

// WorkflowJSON is a non-null JSON object helper safe for both PostgreSQL JSONB
// and SQLite TEXT columns with NOT NULL constraints.
type WorkflowJSON map[string]any

// Value implements driver.Valuer.
func (m WorkflowJSON) Value() (driver.Value, error) {
	if len(m) == 0 {
		return "{}", nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

// Scan implements sql.Scanner.
func (m *WorkflowJSON) Scan(src any) error {
	if src == nil {
		*m = WorkflowJSON{}
		return nil
	}
	var raw []byte
	switch v := src.(type) {
	case []byte:
		raw = v
	case string:
		raw = []byte(v)
	default:
		return errors.New("WorkflowJSON.Scan: unsupported source type")
	}
	if len(raw) == 0 {
		*m = WorkflowJSON{}
		return nil
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return err
	}
	if parsed == nil {
		parsed = map[string]any{}
	}
	*m = WorkflowJSON(parsed)
	return nil
}

// WorkflowPosition represents 2D coordinates of a node on the Vue Flow canvas.
type WorkflowPosition struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// WorkflowNode defines one vertex in a workflow DAG.
type WorkflowNode struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Label    string           `json:"label"`
	Position WorkflowPosition `json:"position"`
	Config   map[string]any   `json:"config,omitempty"`
}

// WorkflowEdge defines one directed edge in a workflow DAG.
type WorkflowEdge struct {
	ID           string `json:"id"`
	Source       string `json:"source"`
	Target       string `json:"target"`
	SourceHandle string `json:"sourceHandle,omitempty"`
	TargetHandle string `json:"targetHandle,omitempty"`
	Label        string `json:"label,omitempty"`
}

// WorkflowViewport preserves pan & zoom coordinates for the visual editor.
type WorkflowViewport struct {
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Zoom float64 `json:"zoom"`
}

// WorkflowGraph is the persisted Vue Flow / DAG schema stored in graph_json.
type WorkflowGraph struct {
	Nodes    []WorkflowNode    `json:"nodes"`
	Edges    []WorkflowEdge    `json:"edges"`
	Viewport *WorkflowViewport `json:"viewport,omitempty"`
}

// Value implements driver.Valuer.
func (g WorkflowGraph) Value() (driver.Value, error) {
	if g.Nodes == nil {
		g.Nodes = []WorkflowNode{}
	}
	if g.Edges == nil {
		g.Edges = []WorkflowEdge{}
	}
	b, err := json.Marshal(g)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

// Scan implements sql.Scanner.
func (g *WorkflowGraph) Scan(src any) error {
	if src == nil {
		*g = WorkflowGraph{Nodes: []WorkflowNode{}, Edges: []WorkflowEdge{}}
		return nil
	}
	var raw []byte
	switch v := src.(type) {
	case []byte:
		raw = v
	case string:
		raw = []byte(v)
	default:
		return errors.New("WorkflowGraph.Scan: unsupported source type")
	}
	if len(raw) == 0 {
		*g = WorkflowGraph{Nodes: []WorkflowNode{}, Edges: []WorkflowEdge{}}
		return nil
	}
	var parsed WorkflowGraph
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return err
	}
	if parsed.Nodes == nil {
		parsed.Nodes = []WorkflowNode{}
	}
	if parsed.Edges == nil {
		parsed.Edges = []WorkflowEdge{}
	}
	*g = parsed
	return nil
}

// WorkflowDefinition represents a persisted visual agent workflow DAG.
type WorkflowDefinition struct {
	ID            string         `json:"id" gorm:"type:varchar(36);primaryKey" extensions:"x-agent=workflow_id"`
	TenantID      uint64         `json:"tenant_id" gorm:"not null;index"`
	Name          string         `json:"name" gorm:"type:varchar(200);not null" extensions:"x-agent"`
	Description   string         `json:"description" gorm:"type:text;not null;default:''" extensions:"x-agent"`
	Graph         WorkflowGraph  `json:"graph" gorm:"column:graph_json;not null"`
	TriggerType   string         `json:"trigger_type" gorm:"type:varchar(32);not null;default:'manual'" extensions:"x-agent"`
	TriggerConfig WorkflowJSON   `json:"trigger_config" gorm:"column:trigger_config;not null"`
	WebhookSecret string         `json:"-" gorm:"type:varchar(128);not null;default:''"`
	HasWebhookKey bool           `json:"has_webhook_secret" gorm:"-"`
	Version       int            `json:"version" gorm:"not null;default:1" extensions:"x-agent"`
	IsPublished   bool           `json:"is_published" gorm:"not null;default:false" extensions:"x-agent"`
	PublishedBy   string         `json:"published_by" gorm:"type:varchar(36);not null;default:''"`
	CreatedBy     string         `json:"created_by" gorm:"type:varchar(36);not null;default:''"`
	CreatedAt     time.Time      `json:"created_at"`
	UpdatedAt     time.Time      `json:"updated_at"`
	DeletedAt     gorm.DeletedAt `json:"-" gorm:"index"`
}

// TableName returns the database table name.
func (WorkflowDefinition) TableName() string { return "workflow_definitions" }

// EffectivePublisher returns the publisher identity for unattended triggers (Cron/Webhook),
// falling back to CreatedBy on legacy published rows prior to migration 000186/000090.
func (w WorkflowDefinition) EffectivePublisher() string {
	if w.PublishedBy != "" {
		return w.PublishedBy
	}
	return w.CreatedBy
}

// BeforeCreate ensures a UUID is populated before insert.
func (w *WorkflowDefinition) BeforeCreate(*gorm.DB) error {
	if w.ID == "" {
		w.ID = uuid.NewString()
	}
	if w.Version <= 0 {
		w.Version = 1
	}
	return nil
}

// WorkflowRun represents a single execution instance of a WorkflowDefinition.
type WorkflowRun struct {
	ID              string                  `json:"id" gorm:"type:varchar(36);primaryKey" extensions:"x-agent=run_id"`
	WorkflowID      string                  `json:"workflow_id" gorm:"type:varchar(36);not null;index" extensions:"x-agent"`
	WorkflowVersion int                     `json:"workflow_version" gorm:"not null;default:1"`
	GraphSnapshot   WorkflowGraph           `json:"-" gorm:"column:graph_snapshot;not null"`
	TenantID        uint64                  `json:"tenant_id" gorm:"not null;index"`
	SessionID       string                  `json:"session_id,omitempty" gorm:"column:session_id;type:varchar(64);not null;default:''"`
	RequestID       string                  `json:"request_id,omitempty" gorm:"column:request_id;type:varchar(128);not null;default:''"`
	TriggerType     string                  `json:"trigger_type" gorm:"type:varchar(32);not null;default:'manual'" extensions:"x-agent"`
	Status          string                  `json:"status" gorm:"type:varchar(32);not null;default:'pending'" extensions:"x-agent"`
	Input           WorkflowJSON            `json:"input" gorm:"column:input_json;not null"`
	Output          WorkflowJSON            `json:"output" gorm:"column:output_json;not null"`
	Variables       WorkflowJSON            `json:"variables" gorm:"column:variables_json;not null"`
	ErrorMessage    string                  `json:"error_message" gorm:"type:text;not null;default:''" extensions:"x-agent"`
	StartedAt       *time.Time              `json:"started_at,omitempty"`
	CompletedAt     *time.Time              `json:"completed_at,omitempty"`
	CreatedBy       string                  `json:"created_by" gorm:"type:varchar(36);not null;default:''"`
	CreatedAt       time.Time               `json:"created_at"`
	UpdatedAt       time.Time               `json:"updated_at"`
	Nodes           []WorkflowNodeExecution `json:"nodes,omitempty" gorm:"-"`
}

// TableName returns the database table name.
func (WorkflowRun) TableName() string { return "workflow_runs" }

// BeforeCreate ensures a UUID is populated before insert.
func (r *WorkflowRun) BeforeCreate(*gorm.DB) error {
	if r.ID == "" {
		r.ID = uuid.NewString()
	}
	return nil
}

// WorkflowRunTerminal reports whether a run status is terminal.
func WorkflowRunTerminal(status string) bool {
	switch status {
	case WorkflowRunCompleted, WorkflowRunFailed, WorkflowRunCancelled:
		return true
	}
	return false
}

// WorkflowNodeExecution records the execution trace of a single DAG node.
type WorkflowNodeExecution struct {
	ID              string       `json:"id" gorm:"type:varchar(36);primaryKey"`
	RunID           string       `json:"run_id" gorm:"type:varchar(36);not null;index"`
	TenantID        uint64       `json:"tenant_id" gorm:"not null;index"`
	NodeID          string       `json:"node_id" gorm:"type:varchar(100);not null"`
	NodeType        string       `json:"node_type" gorm:"type:varchar(32);not null"`
	NodeLabel       string       `json:"node_label" gorm:"type:varchar(200);not null;default:''"`
	Status          string       `json:"status" gorm:"type:varchar(32);not null;default:'pending'"`
	Attempt         int          `json:"attempt" gorm:"not null;default:1"`
	Input           WorkflowJSON `json:"input" gorm:"column:input_json;not null"`
	Output          WorkflowJSON `json:"output" gorm:"column:output_json;not null"`
	ErrorMessage    string       `json:"error_message" gorm:"type:text;not null;default:''"`
	ApprovalStatus  string       `json:"approval_status" gorm:"type:varchar(32);not null;default:''"`
	ApprovedBy      string       `json:"approved_by" gorm:"type:varchar(36);not null;default:''"`
	ApprovalComment string       `json:"approval_comment" gorm:"type:text;not null;default:''"`
	StartedAt       *time.Time   `json:"started_at,omitempty"`
	CompletedAt     *time.Time   `json:"completed_at,omitempty"`
	DurationMs      int64        `json:"duration_ms" gorm:"not null;default:0"`
	CreatedAt       time.Time    `json:"created_at"`
	UpdatedAt       time.Time    `json:"updated_at"`
}

// TableName returns the database table name.
func (WorkflowNodeExecution) TableName() string { return "workflow_node_executions" }

// BeforeCreate ensures a UUID is populated before insert.
func (n *WorkflowNodeExecution) BeforeCreate(*gorm.DB) error {
	if n.ID == "" {
		n.ID = uuid.NewString()
	}
	if n.Attempt <= 0 {
		n.Attempt = 1
	}
	return nil
}

// WorkflowValidationIssue describes one static DAG validation error or warning.
type WorkflowValidationIssue struct {
	NodeID  string `json:"node_id,omitempty"`
	EdgeID  string `json:"edge_id,omitempty"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// WorkflowValidationResult is returned by ValidateWorkflowGraph.
type WorkflowValidationResult struct {
	Valid            bool                      `json:"valid"`
	TopologicalOrder []string                  `json:"topological_order,omitempty"`
	Errors           []WorkflowValidationIssue `json:"errors,omitempty"`
}

// WorkflowTemplate describes a built-in starter workflow template.
type WorkflowTemplate struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Category    string        `json:"category"`
	Description string        `json:"description"`
	TriggerType string        `json:"trigger_type"`
	Graph       WorkflowGraph `json:"graph"`
}

// WorkflowRunEvent is broadcast over the in-process SSE hub during execution.
type WorkflowRunEvent struct {
	Type      string         `json:"type"`
	RunID     string         `json:"run_id"`
	Status    string         `json:"status,omitempty"`
	NodeID    string         `json:"node_id,omitempty"`
	NodeType  string         `json:"node_type,omitempty"`
	NodeLabel string         `json:"node_label,omitempty"`
	NodeState string         `json:"node_status,omitempty"`
	Duration  int64          `json:"duration_ms,omitempty"`
	Output    map[string]any `json:"output,omitempty"`
	Error     string         `json:"error,omitempty"`
	Timestamp time.Time      `json:"timestamp"`
}
