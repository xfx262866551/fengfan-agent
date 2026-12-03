package types

import (
	"errors"
	"time"
)

// 任务181/A92：上级交互指令与只追加追溯（design D6）。
//
// **不可篡改**的落法：本文件与仓储层**不提供**任何修改正文或删除事件的
// 方法。指令正文 `Content` 一旦写入就没有更新入口；事件流水只有 INSERT。
// 状态推进只更新 status 与对应时间戳（那是流程事实，不是内容）。

var (
	// ErrDirectiveForbidden 表示无权发令/阅令（403）。
	ErrDirectiveForbidden = errors.New("supervisor directive access denied")
	// ErrDirectiveInvalid 表示入参非法（400）。
	ErrDirectiveInvalid = errors.New("invalid supervisor directive")
	// ErrDirectiveNotFound 表示指令不存在（404）。
	ErrDirectiveNotFound = errors.New("supervisor directive not found")
	// ErrDirectiveStateConflict 表示状态流转非法（409）。
	ErrDirectiveStateConflict = errors.New("supervisor directive state transition not allowed")
	// ErrDirectiveTargetInvalid 表示收件人不可用（离职/停用/无部门）。
	ErrDirectiveTargetInvalid = errors.New("supervisor directive target is not eligible")
)

// DirectiveType 是指令类型（4 值枚举，design D6）。
type DirectiveType string

const (
	// DirectiveTypeInstruct 批示：单向下达要求。
	DirectiveTypeInstruct DirectiveType = "instruct"
	// DirectiveTypeUrge 催办：对既有事项的加急提醒。
	DirectiveTypeUrge DirectiveType = "urge"
	// DirectiveTypeAssign 交办：把某事项交由对方推进。
	DirectiveTypeAssign DirectiveType = "assign"
	// DirectiveTypeFeedback 审批反馈：对审批/文稿的意见回传。
	DirectiveTypeFeedback DirectiveType = "feedback"
)

// IsValidDirectiveType 校验类型取值。
func IsValidDirectiveType(t DirectiveType) bool {
	switch t {
	case DirectiveTypeInstruct, DirectiveTypeUrge, DirectiveTypeAssign, DirectiveTypeFeedback:
		return true
	}
	return false
}

// DirectiveStatus 是指令的 5 态（design D6）。
type DirectiveStatus string

const (
	DirectiveStatusSent      DirectiveStatus = "sent"
	DirectiveStatusDelivered DirectiveStatus = "delivered"
	DirectiveStatusRead      DirectiveStatus = "read"
	DirectiveStatusReplied   DirectiveStatus = "replied"
	DirectiveStatusCompleted DirectiveStatus = "completed"
)

// directiveStatusRank 给状态排序：只允许**向前**推进。
func directiveStatusRank(s DirectiveStatus) int {
	switch s {
	case DirectiveStatusSent:
		return 1
	case DirectiveStatusDelivered:
		return 2
	case DirectiveStatusRead:
		return 3
	case DirectiveStatusReplied:
		return 4
	case DirectiveStatusCompleted:
		return 5
	}
	return 0
}

// IsValidDirectiveStatus 校验状态取值。
func IsValidDirectiveStatus(s DirectiveStatus) bool {
	return directiveStatusRank(s) > 0
}

// DirectiveChannel 是触达渠道。
type DirectiveChannel string

const (
	DirectiveChannelWebSSE   DirectiveChannel = "web_sse"
	DirectiveChannelDingTalk DirectiveChannel = "dingtalk"
	DirectiveChannelFeishu   DirectiveChannel = "feishu"
	DirectiveChannelWeCom    DirectiveChannel = "wecom"
)

// DirectiveChannelIM 是「按已配置渠道分发」的派发提示，**不是**落库渠道。
//
// 发令时我们不知道企业到底配了钉钉/飞书/企微中的哪一个（也可能一个都没配），
// 所以用这个哨兵让投递器自己去探测；真正落到 directive_events.channel 的
// 仍是具体渠道或 web_sse，因此它**刻意不**被 IsValidDirectiveChannel 接受。
const DirectiveChannelIM DirectiveChannel = "im"

// IsValidDirectiveChannel 校验渠道取值。
func IsValidDirectiveChannel(c DirectiveChannel) bool {
	switch c {
	case DirectiveChannelWebSSE, DirectiveChannelDingTalk, DirectiveChannelFeishu, DirectiveChannelWeCom:
		return true
	}
	return false
}

// DirectiveTitleMaxRunes 是指令标题长度上限。
const DirectiveTitleMaxRunes = 200

// DirectiveContentMaxRunes 是指令正文长度上限。
const DirectiveContentMaxRunes = 4000

// SupervisorDirective 是一条上级指令（supervisor_directives 行）。
type SupervisorDirective struct {
	ID                 string        `json:"id" gorm:"primaryKey;type:varchar(36)" extensions:"x-agent=directive_id,x-agent-response"`
	CompanyTenantID    uint64        `json:"company_tenant_id" gorm:"column:company_tenant_id;not null"`
	SenderUserID       string        `json:"sender_user_id" gorm:"column:sender_user_id;type:varchar(36);not null"`
	SenderRole         string        `json:"sender_role" gorm:"column:sender_role;type:varchar(20);not null"`
	TargetUserID       string        `json:"target_user_id" gorm:"column:target_user_id;type:varchar(36);not null"`
	TargetDeptTenantID uint64        `json:"target_dept_tenant_id" gorm:"column:target_dept_tenant_id;not null;default:0"`
	DirectiveType      DirectiveType `json:"directive_type" gorm:"column:directive_type;type:varchar(24);not null;default:'instruct'" extensions:"x-agent"`
	Title              string        `json:"title" gorm:"type:varchar(512);not null;default:''" extensions:"x-agent"`
	// Content 是正文。**没有任何更新路径**——见文件头说明。
	Content           string          `json:"content" gorm:"type:text;not null;default:''" extensions:"x-agent"`
	RelatedEntityType string          `json:"related_entity_type,omitempty" gorm:"column:related_entity_type;type:varchar(32);not null;default:''"`
	RelatedEntityID   string          `json:"related_entity_id,omitempty" gorm:"column:related_entity_id;type:varchar(64);not null;default:''"`
	BatchID           string          `json:"batch_id,omitempty" gorm:"column:batch_id;type:varchar(36);not null;default:''"`
	Status            DirectiveStatus `json:"status" gorm:"type:varchar(16);not null;default:'sent'" extensions:"x-agent"`
	// ReplySummary 是收件人的回复摘要（属于流程事实，允许在回复时写入一次）。
	ReplySummary string     `json:"reply_summary,omitempty" gorm:"column:reply_summary;type:text;not null;default:''" extensions:"x-agent"`
	SentAt       time.Time  `json:"sent_at" gorm:"column:sent_at;not null" extensions:"x-agent"`
	DeliveredAt  *time.Time `json:"delivered_at,omitempty" gorm:"column:delivered_at"`
	ReadAt       *time.Time `json:"read_at,omitempty" gorm:"column:read_at" extensions:"x-agent"`
	RepliedAt    *time.Time `json:"replied_at,omitempty" gorm:"column:replied_at" extensions:"x-agent"`
	CompletedAt  *time.Time `json:"completed_at,omitempty" gorm:"column:completed_at" extensions:"x-agent"`
	CreatedAt    time.Time  `json:"created_at" gorm:"column:created_at"`
	UpdatedAt    time.Time  `json:"updated_at" gorm:"column:updated_at"`
}

// TableName 固定表名。
func (SupervisorDirective) TableName() string { return "supervisor_directives" }

// DirectiveEvent 是只追加的事件流水（directive_events 行）。
type DirectiveEvent struct {
	ID          string           `json:"id" gorm:"primaryKey;type:varchar(36)" extensions:"x-agent=event_id,x-agent-response"`
	DirectiveID string           `json:"directive_id" gorm:"column:directive_id;type:varchar(36);not null"`
	ActorUserID string           `json:"actor_user_id" gorm:"column:actor_user_id;type:varchar(36);not null;default:''"`
	EventType   string           `json:"event_type" gorm:"column:event_type;type:varchar(16);not null" extensions:"x-agent"`
	Channel     DirectiveChannel `json:"channel" gorm:"type:varchar(16);not null;default:'web_sse'" extensions:"x-agent"`
	Note        string           `json:"note,omitempty" gorm:"type:text;not null;default:''"`
	CreatedAt   time.Time        `json:"created_at" gorm:"column:created_at" extensions:"x-agent"`
}

// TableName 固定表名。
func (DirectiveEvent) TableName() string { return "directive_events" }

// DirectiveCreateInput 是发令入参。
type DirectiveCreateInput struct {
	// TargetUserID 单发时必填；群发时由 TargetDeptTenantID 推导。
	TargetUserID string
	// TargetDeptTenantID 群发时填部门租户；单发时用于校验收件人归属。
	TargetDeptTenantID uint64
	// Broadcast 为真表示「本部门群发」（目标由服务端枚举该部门活跃成员）。
	Broadcast         bool
	DirectiveType     DirectiveType
	Title             string
	Content           string
	RelatedEntityType string
	RelatedEntityID   string
}

// DirectiveListQuery 是台账检索条件。
type DirectiveListQuery struct {
	// CompanyTenantID 由服务端按调用者身份填，不接受外部传入。
	CompanyTenantID    uint64
	TargetDeptTenantID uint64
	TargetUserID       string
	SenderUserID       string
	Status             DirectiveStatus
	DirectiveType      DirectiveType
	// Since / Until 是发送时间范围（零值表示不限）。
	Since  time.Time
	Until  time.Time
	Limit  int
	Offset int
}

// DirectiveAuditAction 是审计动作名。
type DirectiveAuditAction string

const (
	DirectiveAuditSent      DirectiveAuditAction = "directive.sent"
	DirectiveAuditDelivered DirectiveAuditAction = "directive.delivered"
	DirectiveAuditRead      DirectiveAuditAction = "directive.read"
	DirectiveAuditReplied   DirectiveAuditAction = "directive.replied"
	DirectiveAuditCompleted DirectiveAuditAction = "directive.completed"
	// DirectiveAuditExported 记录台账导出（CSV/JSONL）。
	DirectiveAuditExported DirectiveAuditAction = "directive.exported"
)
