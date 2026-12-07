package types

import (
	"time"

	"gorm.io/gorm"
)

// EnterprisePlatformSettings is the single-row settings table (id=1)
// holding the DeepSeek enterprise-agreement switch (A5: 敏感库 fail-safe
// 拦截的状态源). Updated only through the admin API; audited there.
type EnterprisePlatformSettings struct {
	// Fixed row id (1).
	ID int `json:"id" gorm:"primaryKey"`
	// EnterpriseAgreementSigned gates sensitive-tier KB access.
	EnterpriseAgreementSigned bool `json:"enterprise_agreement_signed" gorm:"not null;default:false"`
	// UpdatedBy records the admin user who last flipped the switch.
	UpdatedBy string    `json:"updated_by" gorm:"type:varchar(36);default:''"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TableName pins the single-row settings table.
func (EnterprisePlatformSettings) TableName() string { return "enterprise_platform_settings" }

// EnterpriseKBColumns is a narrow GORM projection over the knowledge_bases
// table for tier management (新增优先：不给上游 KnowledgeBase 结构体加字段，
// 用独立投影映射同一张表的 000137 新列).
type EnterpriseKBColumns struct {
	ID        string `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID  uint64 `json:"tenant_id"`
	CreatorID string `json:"creator_id" gorm:"type:varchar(36)"`
	Name      string `json:"name" gorm:"type:varchar(255)"`
	Hierarchy string `json:"hierarchy" gorm:"type:varchar(16);not null;default:'department'"`
	DataLevel string `json:"data_level" gorm:"type:varchar(16);not null;default:'normal'"`
	// StorageQuota mirrors knowledge_bases.storage_quota (A36⑤). nil = unlimited;
	// stored only, not enforced in stage 1b.
	StorageQuota *int64 `json:"storage_quota,omitempty" gorm:"column:storage_quota"`
}

// TableName maps the projection onto the existing knowledge_bases table.
func (EnterpriseKBColumns) TableName() string { return "knowledge_bases" }

// NoAnswerRecord 登记「查不到就说查不到」的问答（A8 反馈闭环数据源）。
type NoAnswerRecord struct {
	ID        string `json:"id"         gorm:"type:varchar(36);primaryKey"`
	TenantID  uint64 `json:"tenant_id"  gorm:"index:idx_no_answer_tenant_time,priority:1;not null"`
	UserID    string `json:"user_id"    gorm:"type:varchar(64);index;not null"`
	Question  string `json:"question"   gorm:"type:text;not null"`
	SessionID string `json:"session_id" gorm:"type:varchar(64);default:''"`
	Channel   string `json:"channel"    gorm:"type:varchar(32);default:'web'"`
	// Reason：no_results（检索空）/ low_confidence（依据不足）/ gated（全部命中库被分层门拦截）
	Reason    string    `json:"reason"     gorm:"type:varchar(32);not null;default:'no_results'"`
	CreatedAt time.Time `json:"created_at" gorm:"index:idx_no_answer_tenant_time,priority:2"`
}

// TableName pins the no-answer record table.
func (NoAnswerRecord) TableName() string { return "no_answer_records" }

// 无答案原因常量。
const (
	NoAnswerReasonNoResults     = "no_results"
	NoAnswerReasonLowConfidence = "low_confidence"
	NoAnswerReasonGated         = "gated"
)

// EphemeralSessionFile 是会话级临时文件：上传→解析→文本进会话上下文，
// 不入知识库索引、不进向量库（A20：临时文件问答）。TTL 到期由 sweep 清理。
type EphemeralSessionFile struct {
	ID            string `json:"id"         gorm:"type:varchar(36);primaryKey"`
	TenantID      uint64 `json:"tenant_id"  gorm:"not null"`
	UserID        string `json:"user_id"    gorm:"type:varchar(36);not null"`
	SessionID     string `json:"session_id" gorm:"type:varchar(64);index;not null"`
	FileName      string `json:"file_name"  gorm:"type:varchar(512);not null;default:''"`
	ContentText   string `json:"content_text" gorm:"type:text;not null;default:''"`
	FileSizeBytes int64  `json:"file_size_bytes" gorm:"not null;default:0"`
	// ParseStatus：pending / parsed / failed
	ParseStatus string    `json:"parse_status" gorm:"type:varchar(32);not null;default:'pending'"`
	ExpiresAt   time.Time `json:"expires_at" gorm:"index;not null"`
	CreatedAt   time.Time `json:"created_at"`
}

// TableName pins the ephemeral file table.
func (EphemeralSessionFile) TableName() string { return "ephemeral_session_files" }

// ParseStatus 枚举。
const (
	EphemeralParsePending = "pending"
	EphemeralParseParsed  = "parsed"
	EphemeralParseFailed  = "failed"
)

// EphemeralFileSourceLabel 是引用卡片的来源标注（A20 判定面）。
const EphemeralFileSourceLabel = "临时会话文件"

// KBHierarchy marks which tier of the three-layer knowledge base a KB
// belongs to (PRD 7.2-13). The tiers reuse the tenant/organization model:
// enterprise = shared to the all-hands organization, department = shared to
// one department organization, personal = kept in the owner's home tenant.
type KBHierarchy string

const (
	KBHierarchyEnterprise KBHierarchy = "enterprise"
	KBHierarchyDepartment KBHierarchy = "department"
	KBHierarchyPersonal   KBHierarchy = "personal"
)

// IsValid reports whether the hierarchy value is one of the known tiers.
func (h KBHierarchy) IsValid() bool {
	switch h {
	case KBHierarchyEnterprise, KBHierarchyDepartment, KBHierarchyPersonal:
		return true
	}
	return false
}

// DataLevel is the data-classification tag that drives tier routing and the
// sensitive-KB kill switch (PRD 7.2-17: sensitive KBs stay unreachable until
// the DeepSeek enterprise agreement is signed — fail-safe default).
type DataLevel string

const (
	DataLevelNormal    DataLevel = "normal"
	DataLevelSensitive DataLevel = "sensitive"
)

// IsValid reports whether the data level is known.
func (d DataLevel) IsValid() bool {
	return d == DataLevelNormal || d == DataLevelSensitive
}

// KBAccessRequestStatus is the approval state machine for cross-department /
// cross-level KB read requests (design D1; mirrors the organization join
// request flow). Expired is set by a sweep job when an approved grant's
// expires_at passes.
type KBAccessRequestStatus string

const (
	KBAccessRequestPending  KBAccessRequestStatus = "pending"
	KBAccessRequestApproved KBAccessRequestStatus = "approved"
	KBAccessRequestRejected KBAccessRequestStatus = "rejected"
	KBAccessRequestExpired  KBAccessRequestStatus = "expired"
)

// IsValid reports whether the status is part of the state machine.
func (s KBAccessRequestStatus) IsValid() bool {
	switch s {
	case KBAccessRequestPending, KBAccessRequestApproved, KBAccessRequestRejected, KBAccessRequestExpired:
		return true
	}
	return false
}

// KBAccessRequest is one cross-department/level read request for a KB.
// Visible-not-readable: the requester can see the KB in the directory but
// cannot retrieve content until an admin approves; grants can expire.
// D1 修订三：请求键 = 申请人 + 申请人租户 + 目标库；审批队列归属库主租户。
type KBAccessRequest struct {
	ID                string     `json:"id"         gorm:"type:varchar(36);primaryKey"`
	KnowledgeBaseID   string     `json:"knowledge_base_id"  gorm:"type:varchar(36);index;not null"`
	RequesterUserID   string     `json:"requester_user_id"  gorm:"type:varchar(36);index;not null"`
	RequesterTenantID uint64     `json:"requester_tenant_id" gorm:"not null"`
	OwnerTenantID     uint64     `json:"owner_tenant_id"    gorm:"not null;index:idx_kb_access_requests_owner_tenant,priority:1"`
	Permission        string     `json:"permission"         gorm:"type:varchar(32);not null;default:'viewer'"`
	Status            string     `json:"status"             gorm:"type:varchar(32);not null;default:'pending'"`
	Reason            string     `json:"reason"             gorm:"type:text"`
	ReviewedBy        string     `json:"reviewed_by"        gorm:"type:varchar(36)"`
	ReviewedAt        *time.Time `json:"reviewed_at"`
	ReviewMessage     string     `json:"review_message"     gorm:"type:text"`
	ExpiresAt         *time.Time `json:"expires_at"`
	// 提醒状态（000138 kb_access_reminders / 000137 企业迁移）：24h 未处理提醒
	// 与 72h 升级提醒各发一次，由 sweep job 写时间戳防重复；NULL = 未发。
	// 显式列名：GORM 默认蛇形会把 24h 折成 "24h"（remind24h_sent_at），与迁移
	// 的 remind_24h_sent_at 不一致——部署演练中发现，以显式 tag 钉死。
	Remind24hSentAt   *time.Time `json:"remind_24h_sent_at"   gorm:"column:remind_24h_sent_at"`
	Escalate72hSentAt *time.Time `json:"escalate_72h_sent_at" gorm:"column:escalate_72h_sent_at"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

// TableName pins the GORM table name to the migration-defined table.
func (KBAccessRequest) TableName() string { return "kb_access_requests" }

// ExternalIdentity maps one user account to an external IM identity. DingTalk
// is the primary source of truth (PRD 7.2-16); feishu/wecom rows are mappings
// onto the same user.
type ExternalIdentity struct {
	ID                string         `json:"id"         gorm:"type:varchar(36);primaryKey"`
	UserID            string         `json:"user_id"    gorm:"type:varchar(36);index;not null"`
	Source            string         `json:"source"     gorm:"type:varchar(32);not null"` // dingtalk / feishu / wecom
	ExternalUserID    string         `json:"external_user_id"   gorm:"type:varchar(128);not null"`
	ExternalUnionID   string         `json:"external_union_id"  gorm:"type:varchar(128)"`
	OrgNodeExternalID string         `json:"org_node_external_id" gorm:"type:varchar(128);index"`
	SyncedAt          *time.Time     `json:"synced_at"`
	CreatedAt         time.Time      `json:"created_at"`
	UpdatedAt         time.Time      `json:"updated_at"`
	DeletedAt         gorm.DeletedAt `json:"deleted_at" gorm:"index"`
}

// TableName pins the identity mapping table name.
func (ExternalIdentity) TableName() string { return "external_identities" }

// ExternalOrgNode maps an external department (dingtalk dept_id) to the
// department sub-tenant it syncs into (D1 修订三：部门=子租户). IsRoot marks
// the company root department, whose tenant is the enterprise master tenant.
type ExternalOrgNode struct {
	ID                   string     `json:"id"         gorm:"type:varchar(36);primaryKey"`
	Source               string     `json:"source"     gorm:"type:varchar(32);not null"`
	ExternalDeptID       string     `json:"external_dept_id"   gorm:"type:varchar(128);not null"`
	ParentExternalDeptID string     `json:"parent_external_dept_id" gorm:"type:varchar(128)"`
	Name                 string     `json:"name"       gorm:"type:varchar(255);not null;default:''"`
	TenantID             uint64     `json:"tenant_id"  gorm:"index"`
	IsRoot               bool       `json:"is_root"    gorm:"not null;default:false"`
	SyncedAt             *time.Time `json:"synced_at"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
}

// TableName pins the external org mapping table name.
func (ExternalOrgNode) TableName() string { return "external_org_nodes" }

// LLMUsage records one metered LLM call (PRD 8-10). server_tool_use counts
// are kept per call because DeepSeek bills web search per request.
type LLMUsage struct {
	ID                  string    `json:"id"         gorm:"type:varchar(36);primaryKey"`
	TenantID            uint64    `json:"tenant_id"  gorm:"index:idx_llm_usage_tenant_time,priority:1;not null"`
	UserID              string    `json:"user_id"    gorm:"type:varchar(64);index"`
	Provider            string    `json:"provider"   gorm:"type:varchar(64);not null"`
	Model               string    `json:"model"      gorm:"type:varchar(128)"`
	InputTokens         int64     `json:"input_tokens"        gorm:"not null;default:0"`
	OutputTokens        int64     `json:"output_tokens"       gorm:"not null;default:0"`
	CacheReadTokens     int64     `json:"cache_read_tokens"   gorm:"not null;default:0"`
	CacheCreationTokens int64     `json:"cache_creation_tokens" gorm:"not null;default:0"`
	WebSearchRequests   int       `json:"web_search_requests" gorm:"not null;default:0"`
	WebFetchRequests    int       `json:"web_fetch_requests"  gorm:"not null;default:0"`
	Scene               string    `json:"scene"      gorm:"type:varchar(64);index"`
	SessionID           string    `json:"session_id" gorm:"type:varchar(64)"`
	RequestID           string    `json:"request_id,omitempty" gorm:"column:request_id;type:varchar(128);not null;default:''"`
	CreatedAt           time.Time `json:"created_at" gorm:"index:idx_llm_usage_tenant_time,priority:2"`

	// 任务148/149 增量列（全部可空/默认 0，历史数据不破）。
	//
	// ModelID 是**真实命中的 models.id**：走容灾池时由池内 UsageRecorder 直接
	// 写入成员 ID，绝不写 "pool:<id>"——那只是路由标记。
	ModelID   string `json:"model_id,omitempty"   gorm:"type:varchar(64);index:idx_llm_usage_model_time,priority:1"`
	ModelType string `json:"model_type,omitempty" gorm:"type:varchar(24)"`
	// PoolID 记录经过哪个池调度（直连单模型时为空），FailoverFromModelID
	// 记录首包前失守的原成员，用于统计容灾切备率。
	PoolID              string `json:"pool_id,omitempty"              gorm:"type:varchar(64)"`
	FailoverFromModelID string `json:"failover_from_model_id,omitempty" gorm:"type:varchar(64)"`
	AgentID             string `json:"agent_id,omitempty"   gorm:"type:varchar(64)"`
	AgentName           string `json:"agent_name,omitempty" gorm:"type:varchar(128)"`
	// ToolsUsed 是本回合工具名列表的 JSON（如 ["knowledge_search"]），
	// 只存名字，不存参数值。
	ToolsUsed       string `json:"tools_used,omitempty"       gorm:"type:text"`
	ReasoningEffort string `json:"reasoning_effort,omitempty" gorm:"type:varchar(16)"`
	// UnitCount 是非 Token 计量：画图张数 / ASR 秒数 / 重排片数。
	UnitCount int64 `json:"unit_count,omitempty" gorm:"not null;default:0"`
	// DurationMS 是真实模型调用耗时。
	DurationMS int64 `json:"duration_ms,omitempty" gorm:"not null;default:0"`
	// EstimatedCostMicros 是**落库瞬间**按当时单价算好并冻结的估算成本
	// （微元，1 元 = 1,000,000）。管理员后续改价不会改写历史报表。
	EstimatedCostMicros int64 `json:"estimated_cost_micros,omitempty" gorm:"not null;default:0"`
}

// TableName pins the usage metering table name.
func (LLMUsage) TableName() string { return "llm_usage" }

// MessageFeedback 是一次答案反馈（点踩/点赞）。点踩的问题进入黄金集候选
// （tasks.md 任务27：点踩自动入评测集）。
type MessageFeedback struct {
	ID        string `json:"id"          gorm:"type:varchar(36);primaryKey"`
	TenantID  uint64 `json:"tenant_id"   gorm:"index:idx_message_feedback_tenant_time,priority:1;not null"`
	UserID    string `json:"user_id"     gorm:"type:varchar(36);not null"`
	SessionID string `json:"session_id"  gorm:"type:varchar(64);not null;default:''"`
	MessageID string `json:"message_id"  gorm:"type:varchar(36);not null;default:''"`
	// Question 是点踩时用户的问题文本（黄金集候选的题目）。
	Question string `json:"question" gorm:"type:text;not null;default:''"`
	// Rating：up / down。
	Rating  string `json:"rating"  gorm:"type:varchar(8);not null;default:'down'"`
	Comment string `json:"comment" gorm:"type:text;not null;default:''"`
	// Reason：点踩的结构化原因（任务156/A82）。空串 = 未分类，保证旧客户端
	// 不传该字段也能落库。
	Reason string `json:"reason" gorm:"type:varchar(32);not null;default:''"`
	// UsedInGolden：已被 eval-runner 导出为黄金集用例，或已被运营「转 FAQ」处理。
	UsedInGolden bool      `json:"used_in_golden" gorm:"not null;default:false"`
	CreatedAt    time.Time `json:"created_at"`
}

// TableName pins the feedback table name.
func (MessageFeedback) TableName() string { return "message_feedback" }

// 反馈评分枚举。
const (
	FeedbackRatingUp   = "up"
	FeedbackRatingDown = "down"
)

// 点踩结构化原因白名单（任务156/A82）。空串表示未分类，属合法取值。
const (
	FeedbackReasonOutdated        = "outdated"
	FeedbackReasonMissingCitation = "missing_citation"
	FeedbackReasonWrongScope      = "wrong_scope"
	FeedbackReasonIrrelevant      = "irrelevant"
	FeedbackReasonOther           = "other"
)

// FeedbackReasons 是运营页筛选项与入参校验共用的白名单（不含空串）。
var FeedbackReasons = []string{
	FeedbackReasonOutdated,
	FeedbackReasonMissingCitation,
	FeedbackReasonWrongScope,
	FeedbackReasonIrrelevant,
	FeedbackReasonOther,
}

// IsValidFeedbackReason 报告 reason 是否为合法点踩原因。
// 空串合法（旧客户端未分类），其余必须命中白名单。
func IsValidFeedbackReason(reason string) bool {
	if reason == "" {
		return true
	}
	for _, allowed := range FeedbackReasons {
		if reason == allowed {
			return true
		}
	}
	return false
}
