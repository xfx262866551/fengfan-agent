package types

// OfficeKnockStatus enumerates lifecycle states of a spatial light-collaboration knock invitation.
type OfficeKnockStatus string

const (
	OfficeKnockStatusPending   OfficeKnockStatus = "pending"
	OfficeKnockStatusAccepted  OfficeKnockStatus = "accepted"
	OfficeKnockStatusDismissed OfficeKnockStatus = "dismissed"
)

// OfficeKnockCreateRequest is the body of POST /api/v1/tenants/:id/office/knocks (Task 220 / A126).
type OfficeKnockCreateRequest struct {
	TargetUserID string `json:"target_user_id" binding:"required"`
	Topic        string `json:"topic"          binding:"required"`
	KnowledgeID  string `json:"knowledge_id,omitempty"`
	CanvasTitle  string `json:"canvas_title,omitempty"`
	SessionHint  string `json:"session_hint,omitempty"`
}

// OfficeKnockAckRequest is the body of POST /api/v1/tenants/:id/office/knocks/:knock_id/ack.
type OfficeKnockAckRequest struct {
	Action string `json:"action" binding:"required"` // "accepted" | "dismissed"
}

// OfficeKnockItem is the sanitized whitelist DTO delivered to the recipient's 3D office inbox.
// It deliberately carries zero raw document content, prompt text, or private KB names.
type OfficeKnockItem struct {
	ID                 string            `json:"id"`
	CompanyTenantID    uint64            `json:"company_tenant_id"`
	SenderUserID       string            `json:"sender_user_id"`
	SenderName         string            `json:"sender_name"`
	SenderDeptID       uint64            `json:"sender_dept_id"`
	TargetUserID       string            `json:"target_user_id"`
	Topic              string            `json:"topic"`
	KnowledgeID        string            `json:"knowledge_id,omitempty"`
	KnowledgeBaseID    string            `json:"knowledge_base_id,omitempty"`
	KnowledgeTitle     string            `json:"knowledge_title,omitempty"`
	CanvasTitle        string            `json:"canvas_title,omitempty"`
	SessionHint        string            `json:"session_hint,omitempty"`
	RecipientFocusMode bool              `json:"recipient_focus_mode,omitempty"`
	Status             OfficeKnockStatus `json:"status"`
	CreatedAt          string            `json:"created_at"`
	ExpiresAt          string            `json:"expires_at"`
}
