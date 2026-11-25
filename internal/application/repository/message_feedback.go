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

// GetByUserAndMessage returns the caller's existing feedback for one message.
//
// messageID == "" returns (nil, nil): an empty id carries no "same message"
// meaning, and the unique index (000170/000076) deliberately excludes empty ids.
func (r *messageFeedbackRepository) GetByUserAndMessage(
	ctx context.Context, tenantID uint64, userID, messageID string,
) (*types.MessageFeedback, error) {
	if tenantID == 0 || userID == "" || messageID == "" {
		return nil, nil
	}
	var row types.MessageFeedback
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND user_id = ? AND message_id = ?", tenantID, userID, messageID).
		Order("created_at DESC").
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// Update rewrites only the judgement columns.
//
// used_in_golden and created_at are intentionally absent from the SET clause:
//   - used_in_golden marks "already exported to the golden set"; re-voting must
//     not reset it, or the same question gets exported twice.
//   - created_at is the first feedback time, which stays authoritative.
func (r *messageFeedbackRepository) Update(ctx context.Context, fb *types.MessageFeedback) error {
	if fb == nil || fb.ID == "" || fb.TenantID == 0 {
		return errors.New("message_feedback: id and tenant_id are required for update")
	}
	return r.db.WithContext(ctx).Model(&types.MessageFeedback{}).
		Where("id = ? AND tenant_id = ?", fb.ID, fb.TenantID).
		Updates(map[string]interface{}{
			"rating":   fb.Rating,
			"reason":   fb.Reason,
			"comment":  fb.Comment,
			"question": fb.Question,
		}).Error
}

// GetByID loads one feedback row scoped to its tenant (nil, nil when absent).
func (r *messageFeedbackRepository) GetByID(
	ctx context.Context, tenantID uint64, id string,
) (*types.MessageFeedback, error) {
	if tenantID == 0 || id == "" {
		return nil, nil
	}
	var row types.MessageFeedback
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// pendingDownFilter is the shared predicate for the operations queue:
// unprocessed down votes with a question to promote.
const pendingDownFilter = "rating = ? AND used_in_golden = ? AND question <> ''"

// ListPendingDown returns unprocessed down votes plus the per-reason counts
// the queue UI needs for its filter tabs.
//
// Two queries instead of one window function: the aggregate must ignore the
// active reason filter (the tabs always show every bucket), while the page
// query must apply it. Keeping them separate also keeps this portable across
// PostgreSQL and SQLite.
func (r *messageFeedbackRepository) ListPendingDown(
	ctx context.Context, tenantIDs []uint64, reason string, limit, offset int,
) ([]*types.MessageFeedback, int64, map[string]int64, error) {
	if len(tenantIDs) == 0 {
		return nil, 0, nil, nil
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}

	type reasonCount struct {
		Reason string
		Count  int64
	}
	var counts []reasonCount
	if err := r.db.WithContext(ctx).Model(&types.MessageFeedback{}).
		Select("reason, count(*) AS count").
		Where("tenant_id IN ?", tenantIDs).
		Where(pendingDownFilter, types.FeedbackRatingDown, false).
		Group("reason").
		Scan(&counts).Error; err != nil {
		return nil, 0, nil, err
	}
	reasonCounts := make(map[string]int64, len(counts)+1)
	for _, row := range counts {
		reasonCounts[row.Reason] = row.Count
	}

	pageQuery := r.db.WithContext(ctx).Model(&types.MessageFeedback{}).
		Where("tenant_id IN ?", tenantIDs).
		Where(pendingDownFilter, types.FeedbackRatingDown, false)
	if reason != "" {
		pageQuery = pageQuery.Where("reason = ?", reason)
	}

	var total int64
	if err := pageQuery.Count(&total).Error; err != nil {
		return nil, 0, nil, err
	}

	var rows []*types.MessageFeedback
	if err := pageQuery.
		Order("created_at DESC").
		Limit(limit).
		Offset(offset).
		Find(&rows).Error; err != nil {
		return nil, 0, nil, err
	}
	return rows, total, reasonCounts, nil
}
