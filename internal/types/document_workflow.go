package types

import (
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// 文档工作流（阶段2）：起草 → 人审 → 下发。
//
// 设计要点：审批落在**版本**上，workflow.status 只是最新版本的镜像。
// 发布/导出必须检查「最新版本 approved」，否则改一版草稿就能绕过审批。
// 审批人与作者必须是不同的人（职责分离），管理员也不例外。

// Document workflow statuses.
const (
	DocWorkflowDraft     = "draft"
	DocWorkflowInReview  = "in_review"
	DocWorkflowApproved  = "approved"
	DocWorkflowRejected  = "rejected"
	DocWorkflowPublished = "published"
)

// Document version statuses.
const (
	DocVersionDraft    = "draft"
	DocVersionInReview = "in_review"
	DocVersionApproved = "approved"
	DocVersionRejected = "rejected"
)

// Document types drive the drafting prompt.
var documentTypes = map[string]bool{
	"general":  true,
	"gongwen":  true, // 公文（GB/T 9704 风格）
	"weekly":   true, // 周报
	"report":   true, // 报告/汇报
	"contract": true, // 合同/协议
}

// ValidDocumentType reports whether t is a known document type.
func ValidDocumentType(t string) bool {
	return documentTypes[t]
}

// DocumentWorkflow is one document going through drafting and review.
//
// 任务192/A103：x-agent 投影「文档是哪份、什么类型、审到哪一步」。
// requirements 与 model_id 不投影——前者是写作要求的长文本，后者是工作区
// 基础设施；正文只在 export 端点按审批状态给出。
type DocumentWorkflow struct {
	ID          string `json:"id"           gorm:"type:varchar(36);primaryKey" extensions:"x-agent=document_id,x-agent-response"`
	TenantID    uint64 `json:"tenant_id"    gorm:"not null;index:idx_document_workflows_tenant"`
	OwnerUserID string `json:"owner_user_id" gorm:"type:varchar(36);not null;index:idx_document_workflows_owner"`
	Title       string `json:"title"        gorm:"type:varchar(255);not null" extensions:"x-agent"`
	DocType     string `json:"doc_type"     gorm:"type:varchar(32);not null;default:'general'" extensions:"x-agent"`
	// Requirements is the writing brief: audience, structure, source material.
	Requirements string `json:"requirements" gorm:"type:text;not null;default:''"`
	// ModelID overrides the workspace default chat model for drafting.
	ModelID string `json:"model_id" gorm:"type:varchar(64);not null;default:''"`
	// Status mirrors the latest version's review state, plus published.
	Status         string    `json:"status"          gorm:"type:varchar(20);not null;default:'draft'" extensions:"x-agent"`
	CurrentVersion int       `json:"current_version" gorm:"not null;default:0" extensions:"x-agent"`
	CreatedAt      time.Time `json:"created_at" extensions:"x-agent"`
	UpdatedAt      time.Time `json:"updated_at" extensions:"x-agent"`
}

// TableName implements gorm's tabler.
func (DocumentWorkflow) TableName() string { return "document_workflows" }

// BeforeCreate sets the ID.
func (w *DocumentWorkflow) BeforeCreate(*gorm.DB) error {
	if w.ID == "" {
		w.ID = uuid.NewString()
	}
	return nil
}

// DocumentWorkflowVersion is one immutable snapshot of the document text,
// with its own review state.
type DocumentWorkflowVersion struct {
	ID         string `json:"id"          gorm:"type:varchar(36);primaryKey" extensions:"x-agent=version_id,x-agent-response"`
	WorkflowID string `json:"workflow_id" gorm:"type:varchar(36);not null;uniqueIndex:idx_document_workflow_versions_slot,priority:1;index:idx_document_workflow_versions_workflow"` //nolint:lll
	TenantID   uint64 `json:"tenant_id"   gorm:"not null"`
	Version    int    `json:"version"     gorm:"not null;uniqueIndex:idx_document_workflow_versions_slot,priority:2" extensions:"x-agent"`
	// Content is the document body. It reaches the model only through
	// document_workflow.export, which answers 409 until the version is approved.
	Content string `json:"content"     gorm:"type:text;not null;default:''" extensions:"x-agent,x-agent-detail"`
	// Watermark is generated for an export only, never stored in an approved snapshot.
	Watermark string `json:"watermark,omitempty" gorm:"-"`
	// Note is why this version exists (AI draft vs manual edit).
	Note   string `json:"note"   gorm:"type:text;not null;default:''" extensions:"x-agent"`
	Status string `json:"status" gorm:"type:varchar(20);not null;default:'draft'" extensions:"x-agent"`
	// AuthorUserID wrote this version; the reviewer must be someone else.
	AuthorUserID   string     `json:"author_user_id"    gorm:"type:varchar(36);not null"`
	ReviewerUserID string     `json:"reviewer_user_id"  gorm:"type:varchar(36);not null;default:''"`
	ReviewComment  string     `json:"review_comment"    gorm:"type:text;not null;default:''" extensions:"x-agent"`
	ReviewedAt     *time.Time `json:"reviewed_at" extensions:"x-agent"`
	CreatedAt      time.Time  `json:"created_at" extensions:"x-agent"`
}

// TableName implements gorm's tabler.
func (DocumentWorkflowVersion) TableName() string { return "document_workflow_versions" }

// BeforeCreate sets the ID.
func (v *DocumentWorkflowVersion) BeforeCreate(*gorm.DB) error {
	if v.ID == "" {
		v.ID = uuid.NewString()
	}
	return nil
}

// DocumentWorkflowDetail is one workflow with its version history, newest
// first. Content is included: a reviewer needs to read it.
type DocumentWorkflowDetail struct {
	Workflow *DocumentWorkflow          `json:"workflow" extensions:"x-agent"`
	Versions []*DocumentWorkflowVersion `json:"versions" extensions:"x-agent"`
}

// DocumentWorkflowDraftInput creates a workflow or writes a new version.
//
// 任务192/A103：x-agent 只暴露「用户会说」的字段——标题、写作要求与公文类型。
// model_id 不暴露（工作区默认模型权威），content 不暴露（整篇正文超出参数
// 长度上限，由 draft 端点承载）。
type DocumentWorkflowDraftInput struct {
	Title        string `json:"title" extensions:"x-agent,x-agent-required"`                                  // 文档标题
	DocType      string `json:"doc_type" extensions:"x-agent" enums:"general,gongwen,weekly,report,contract"` // 公文类型
	Requirements string `json:"requirements" extensions:"x-agent"`                                            // 写作要求：受众、结构、素材
	ModelID      string `json:"model_id"`
	// Content is the manual draft body; ignored when generating.
	Content string `json:"content"`
	Note    string `json:"note" extensions:"x-agent"` // 这一版是怎么来的（人工修改或模型草稿）
}

// Validate checks the fields needed to create a workflow.
func (in *DocumentWorkflowDraftInput) Validate() error {
	if len([]rune(in.Title)) == 0 || len([]rune(in.Title)) > 200 {
		return fmt.Errorf("title is required, at most 200 characters")
	}
	if in.DocType == "" {
		in.DocType = "general"
	}
	if !ValidDocumentType(in.DocType) {
		return fmt.Errorf("doc_type must be one of general, gongwen, weekly, report, contract")
	}
	if len([]rune(in.Requirements)) > 20000 {
		return fmt.Errorf("requirements is too long (max 20000 characters)")
	}
	if len([]rune(in.Content)) > 200000 {
		return fmt.Errorf("content is too long (max 200000 characters)")
	}
	return nil
}
