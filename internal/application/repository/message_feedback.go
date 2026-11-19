package repository

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// messageFeedbackRepository implements interfaces.MessageFeedbackRepository
// (schema: migrations/versioned/000146_message_feedback).
type messageFeedbackRepository struct {
	db *gorm.DB
}

// NewMessageFeedbackRepository constructs the GORM-backed implementation.
func NewMessageFeedbackRepository(db *gorm.DB) interfaces.MessageFeedbackRepository {
	return &messageFeedbackRepository{db: db}
}

// Create inserts one feedback row; ID generated when empty.
func (r *messageFeedbackRepository) Create(ctx context.Context, fb *types.MessageFeedback) error {
	if fb == nil {
		return errors.New("message_feedback: nil feedback")
	}
	if fb.TenantID == 0 || fb.UserID == "" {
		return errors.New("message_feedback: tenant_id and user_id are required")
	}
	if fb.ID == "" {
		fb.ID = uuid.NewString()
	}
	return r.db.WithContext(ctx).Create(fb).Error
}

// ListDisliked returns a tenant's down votes not yet exported, newest first.
func (r *messageFeedbackRepository) ListDisliked(
	ctx context.Context, tenantID uint64, limit int,
) ([]*types.MessageFeedback, error) {
	if limit <= 0 {
		limit = 100
	}
	var rows []*types.MessageFeedback
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND rating = ? AND used_in_golden = ? AND question <> ''",
			tenantID, types.FeedbackRatingDown, false).
		Order("created_at DESC").
		Limit(limit).
		Find(&rows).Error
	return rows, err
}

// MarkUsedInGolden flags rows as exported into the golden set.
// tenantID is part of the predicate on purpose: ids come from a server-side
// query today, but scoping the write keeps a future caller from crossing
// workspaces with a stale or forged id list.
func (r *messageFeedbackRepository) MarkUsedInGolden(ctx context.Context, tenantID uint64, ids []string) error {
	if len(ids) == 0 || tenantID == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Model(&types.MessageFeedback{}).
		Where("tenant_id = ? AND id IN ?", tenantID, ids).
		Update("used_in_golden", true).Error
}
