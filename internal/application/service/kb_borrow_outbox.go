package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Tencent/WeKnora/internal/outbox"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// EventKBBorrowApproved is the outbox event type emitted when a borrow request
// is approved (P3-03). Its handler writes the approval audit row and the
// requester notification in the same transaction that marks the event
// delivered, so they can no longer be lost when the process dies between the
// approval commit and the best-effort side effects.
const EventKBBorrowApproved = "kb_borrow.approved"

// BorrowOutboxTarget is the narrow dig key for wiring KBBorrowService to the
// transactional outbox relay.
type BorrowOutboxTarget interface {
	EnableOutbox()
	HandleBorrowApprovedOutbox(ctx context.Context, tx *gorm.DB, evt *outbox.Event) error
}

var _ BorrowOutboxTarget = (*kbBorrowService)(nil)

type kbBorrowApprovedPayload struct {
	TenantID          uint64 `json:"tenant_id"`
	ActorUserID       string `json:"actor_user_id"`
	ActorRole         string `json:"actor_role"`
	KBID              string `json:"kb_id"`
	GrantID           string `json:"grant_id"`
	RequestID         string `json:"request_id"`
	Target            string `json:"target"`
	RequesterUserID   string `json:"requester_user_id"`
	Days              int    `json:"days"`
	RecipientTenantID uint64 `json:"recipient_tenant_id"`
	// ApprovedAt keeps the audit row on the approval time even if delivery lags.
	ApprovedAt time.Time `json:"approved_at"`
}

// EnableOutbox switches approval side effects (audit + notification) from
// best-effort post-commit calls to the transactional outbox. Call it only when
// a RelayWorker with HandleBorrowApprovedOutbox registered is running.
func (s *kbBorrowService) EnableOutbox() {
	if s != nil {
		s.outboxEnabled = true
	}
}

func (s *kbBorrowService) newBorrowApprovedEvent(p kbBorrowApprovedPayload) (*outbox.Event, error) {
	evt, err := outbox.NewEvent(p.TenantID, "kb_borrow_request", p.RequestID, EventKBBorrowApproved, p)
	if err != nil {
		return nil, err
	}
	return &evt, nil
}

// borrowApprovedNotificationID is deterministic per request so a redelivered
// event cannot create a second notification.
func borrowApprovedNotificationID(requestID string) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(EventKBBorrowApproved+":"+requestID)).String()
}

// HandleBorrowApprovedOutbox delivers an EventKBBorrowApproved event.
func (s *kbBorrowService) HandleBorrowApprovedOutbox(ctx context.Context, tx *gorm.DB, evt *outbox.Event) error {
	if tx == nil || evt == nil {
		return errors.New("kb borrow outbox: tx and event are required")
	}
	var p kbBorrowApprovedPayload
	if err := json.Unmarshal(evt.Payload, &p); err != nil {
		return fmt.Errorf("kb borrow outbox: decode payload: %w", err)
	}
	if p.RequestID == "" || p.GrantID == "" {
		return errors.New("kb borrow outbox: payload missing request_id or grant_id")
	}
	details, err := json.Marshal(map[string]interface{}{
		"target": p.Target, "requester": p.RequesterUserID, "days": p.Days,
		"outbox_event_id": evt.ID,
	})
	if err != nil {
		return err
	}
	createdAt := p.ApprovedAt.UTC()
	if p.ApprovedAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	if err := tx.WithContext(ctx).Create(&types.AuditLog{
		TenantID:    p.TenantID,
		ActorUserID: p.ActorUserID,
		ActorRole:   p.ActorRole,
		Action:      types.AuditActionKBBorrowApproved,
		ScopeType:   "knowledge_base",
		ScopeID:     p.KBID,
		TargetType:  "kb_access_grant",
		TargetID:    p.GrantID,
		Outcome:     types.AuditOutcomeSuccess,
		Details:     types.JSON(details),
		CreatedAt:   createdAt,
	}).Error; err != nil {
		return fmt.Errorf("kb borrow outbox: write audit: %w", err)
	}
	if p.RequesterUserID == "" {
		return nil
	}
	return outbox.InsertIgnoreDuplicate(tx.WithContext(ctx), &types.Notification{
		ID: borrowApprovedNotificationID(p.RequestID), TenantID: p.RecipientTenantID, UserID: p.RequesterUserID,
		Kind: "kb_borrow", Title: "借调申请已批准", Body: "你申请借调的知识库已获批准。", Link: "/knowledge",
		SourceType: "kb_access_grant", SourceID: p.RequestID,
	})
}
