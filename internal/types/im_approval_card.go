package types

import "time"

const (
	IMApprovalChannelDingTalk = "dingtalk"
	IMApprovalChannelFeishu   = "feishu"
	IMApprovalChannelWeCom    = "wecom"

	IMApprovalTypeJoinRequest      = "join_request"
	IMApprovalTypeBorrowRequest    = "borrow_request"
	IMApprovalTypeDocumentWorkflow = "document_workflow"
	// IMApprovalTypeSupervisorDirective 是上级交互指令的 IM 卡片（任务181/A92）。
	// 与审批卡区分开：统计与清理口径不同，混用会污染审批台账。
	IMApprovalTypeSupervisorDirective = "supervisor_directive"
	// IMApprovalTypeAgentWorkflow 是 S1 可视化 Agent 工作流人工审批节点的 IM 卡片。
	IMApprovalTypeAgentWorkflow = "agent_workflow"

	IMApprovalStatusPending    = "pending"
	IMApprovalStatusProcessing = "processing"
	IMApprovalStatusConsumed   = "consumed"
	IMApprovalStatusExpired    = "expired"

	IMApprovalDecisionApprove        = "approve"
	IMApprovalDecisionReject         = "reject"
	IMApprovalDecisionAlreadyHandled = "already_handled"
)

// IMApprovalCard persists a one-time interactive approval card token bound to
// a concrete business approval item and target IM channel (任务159/A85).
type IMApprovalCard struct {
	ID           string     `json:"id"           gorm:"type:varchar(64);primaryKey"`
	ActionNonce  string     `json:"action_nonce" gorm:"type:varchar(128);not null;uniqueIndex:uq_im_approval_cards_action_nonce"`
	Channel      string     `json:"channel"      gorm:"type:varchar(32);not null"`
	ApprovalType string     `json:"approval_type" gorm:"type:varchar(32);not null"`
	BusinessID   string     `json:"business_id"  gorm:"type:varchar(64);not null"`
	TenantID     uint64     `json:"tenant_id"    gorm:"not null;default:0"`
	Status       string     `json:"status"       gorm:"type:varchar(24);not null;default:'pending'"`
	Decision     string     `json:"decision"     gorm:"type:varchar(16);not null;default:''"`
	ConsumedBy   string     `json:"consumed_by"  gorm:"type:varchar(64);not null;default:''"`
	ConsumedAt   *time.Time `json:"consumed_at"`
	ExpiresAt    time.Time  `json:"expires_at"   gorm:"not null"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

func (IMApprovalCard) TableName() string {
	return "im_approval_cards"
}

// IMApprovalCardSpec describes an outgoing interactive approval card request.
type IMApprovalCardSpec struct {
	ActionNonce   string
	Channel       string
	ApprovalType  string
	BusinessID    string
	TenantID      uint64
	Title         string
	Summary       string
	ApplicantName string
	DetailURL     string
	CallbackURL   string
	ExpiresAt     time.Time
}

// IMApprovalCallbackResult is returned by POST /api/v1/im/callbacks/:channel/approval.
type IMApprovalCallbackResult struct {
	Challenge    string `json:"challenge,omitempty"`
	Channel      string `json:"channel,omitempty"`
	ApprovalType string `json:"approval_type,omitempty"`
	BusinessID   string `json:"business_id,omitempty"`
	Decision     string `json:"decision,omitempty"`
	ActorUserID  string `json:"actor_user_id,omitempty"`
	Status       string `json:"status,omitempty"`
}
