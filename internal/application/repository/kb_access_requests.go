package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ErrRequestNotPending is returned when a review transition targets a request
// that is no longer pending (already approved/rejected/expired) — reviewers
// surface it as "已被处理", never as a silent double-transition.
var ErrRequestNotPending = errors.New("kb_access_requests: request is not pending")

// kbAccessRequestRepository implements interfaces.KBAccessRequestRepository
// on GORM (schema: migrations/versioned/000137_enterprise_kb_access).
type kbAccessRequestRepository struct {
	db *gorm.DB
}

// NewKBAccessRequestRepository constructs the GORM-backed implementation.
func NewKBAccessRequestRepository(db *gorm.DB) interfaces.KBAccessRequestRepository {
	return &kbAccessRequestRepository{db: db}
}

// Create inserts a pending request. Only the intake fields are honored —
// status is forced to pending and review fields are cleared so a caller
// cannot pre-approve itself (A3: 全程留痕，审批产生实效).
func (r *kbAccessRequestRepository) Create(ctx context.Context, req *types.KBAccessRequest) error {
	if req == nil {
		return errors.New("kb_access_requests: nil request")
	}
	if req.KnowledgeBaseID == "" || req.RequesterUserID == "" || req.RequesterTenantID == 0 || req.OwnerTenantID == 0 {
		return errors.New("kb_access_requests: knowledge_base_id, requester_user_id, requester_tenant_id, owner_tenant_id are required")
	}
	req.Status = string(types.KBAccessRequestPending)
	req.ReviewedBy = ""
	req.ReviewedAt = nil
	req.ExpiresAt = nil
	if req.ID == "" {
		req.ID = uuid.NewString()
	}
	return r.db.WithContext(ctx).Create(req).Error
}

func (r *kbAccessRequestRepository) GetByID(ctx context.Context, id string) (*types.KBAccessRequest, error) {
	var req types.KBAccessRequest
	if err := r.db.WithContext(ctx).Where("id = ?", id).First(&req).Error; err != nil {
		return nil, err
	}
	return &req, nil
}

func (r *kbAccessRequestRepository) ListByRequester(ctx context.Context, userID string) ([]*types.KBAccessRequest, error) {
	var rows []*types.KBAccessRequest
	err := r.db.WithContext(ctx).
		Where("requester_user_id = ?", userID).
		Order("created_at DESC").
		Find(&rows).Error
	return rows, err
}

func (r *kbAccessRequestRepository) ListPendingForOwnerTenant(
	ctx context.Context, ownerTenantID uint64,
) ([]*types.KBAccessRequest, error) {
	var rows []*types.KBAccessRequest
	err := r.db.WithContext(ctx).
		Where("owner_tenant_id = ? AND status = ?", ownerTenantID, string(types.KBAccessRequestPending)).
		Order("created_at ASC").
		Find(&rows).Error
	return rows, err
}

// Approve transitions pending → approved with a guarded conditional update:
// the WHERE clause re-checks the pending status so two racing reviews cannot
// both take effect; RowsAffected==0 means someone reviewed first.
func (r *kbAccessRequestRepository) Approve(
	ctx context.Context, id string, reviewedBy string, reviewMessage string, expiresAt *time.Time,
) (*types.KBAccessRequest, error) {
	res := r.db.WithContext(ctx).Model(&types.KBAccessRequest{}).
		Where("id = ? AND status = ?", id, string(types.KBAccessRequestPending)).
		Updates(map[string]interface{}{
			"status":         string(types.KBAccessRequestApproved),
			"reviewed_by":    reviewedBy,
			"reviewed_at":    time.Now().UTC(),
			"review_message": reviewMessage,
			// T-4: store UTC. SQLite compares timestamp TEXT lexicographically,
			// so a local-offset value here would read as "not yet expired".
			"expires_at": utcTimePtrOrNil(expiresAt),
		})
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrRequestNotPending
	}
	logger.Infof(ctx, "kb access request approved: request_id=%s reviewed_by=%s", id, reviewedBy)
	return r.GetByID(ctx, id)
}

// Reject transitions pending → rejected with the same race guard as Approve.
func (r *kbAccessRequestRepository) Reject(
	ctx context.Context, id string, reviewedBy string, reviewMessage string,
) (*types.KBAccessRequest, error) {
	res := r.db.WithContext(ctx).Model(&types.KBAccessRequest{}).
		Where("id = ? AND status = ?", id, string(types.KBAccessRequestPending)).
		Updates(map[string]interface{}{
			"status":         string(types.KBAccessRequestRejected),
			"reviewed_by":    reviewedBy,
			"reviewed_at":    time.Now().UTC(),
			"review_message": reviewMessage,
		})
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrRequestNotPending
	}
	return r.GetByID(ctx, id)
}

// HasApprovedGrant reports a currently-valid grant: approved and not expired.
// The read-path gate calls this for cross-department access (A3), and the
// sweep below keeps the answer fresh without trusting stale client state.
func (r *kbAccessRequestRepository) HasApprovedGrant(ctx context.Context, userID string, kbID string) (bool, error) {
	var count int64
	now := time.Now().UTC()
	err := r.db.WithContext(ctx).Model(&types.KBAccessRequest{}).
		Where("requester_user_id = ? AND knowledge_base_id = ? AND status = ? AND (expires_at IS NULL OR expires_at > ?)",
			userID, kbID, string(types.KBAccessRequestApproved), now).
		Count(&count).Error
	return count > 0, err
}

// ExpireSweep flips approved grants past their expires_at to expired.
func (r *kbAccessRequestRepository) ExpireSweep(ctx context.Context, now time.Time) (int64, error) {
	res := r.db.WithContext(ctx).Model(&types.KBAccessRequest{}).
		Where("status = ? AND expires_at IS NOT NULL AND expires_at <= ?", string(types.KBAccessRequestApproved), now).
		Updates(map[string]interface{}{"status": string(types.KBAccessRequestExpired)})
	return res.RowsAffected, res.Error
}

// ListPendingForReminder returns pending requests that need a reminder push:
// either a 24h reminder that has not been sent yet, or a 72h escalation that
// has not been sent yet (tasks.md 任务5；A3 提醒/升级)。
func (r *kbAccessRequestRepository) ListPendingForReminder(
	ctx context.Context, now time.Time, remindAfter time.Duration, escalateAfter time.Duration,
) ([]*types.KBAccessRequest, error) {
	var rows []*types.KBAccessRequest
	err := r.db.WithContext(ctx).
		Where("status = ? AND ((created_at <= ? AND remind_24h_sent_at IS NULL) OR (created_at <= ? AND escalate_72h_sent_at IS NULL))",
			string(types.KBAccessRequestPending), now.Add(-remindAfter), now.Add(-escalateAfter)).
		Order("created_at ASC").
		Find(&rows).Error
	return rows, err
}

// MarkReminder records one reminder stage with a guarded update: the WHERE
// re-checks the stage column so a racing sweep cannot double-send.
// level = "remind_24h" 或 "escalate_72h"。
func (r *kbAccessRequestRepository) MarkReminder(ctx context.Context, id string, level string, at time.Time) error {
	column := map[string]string{
		"remind_24h":   "remind_24h_sent_at",
		"escalate_72h": "escalate_72h_sent_at",
	}[level]
	if column == "" {
		return errors.New("kb_access_requests: unknown reminder level " + level)
	}
	res := r.db.WithContext(ctx).Model(&types.KBAccessRequest{}).
		Where("id = ? AND "+column+" IS NULL", id).
		Updates(map[string]interface{}{column: at})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrRequestNotPending // 同款语义：该阶段已有人标记，不重复发
	}
	return nil
}
