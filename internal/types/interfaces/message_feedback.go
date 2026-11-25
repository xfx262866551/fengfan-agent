package interfaces

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// MessageFeedbackRepository persists answer feedback and exposes the
// disliked questions that feed the golden eval set (tasks.md 任务27).
type MessageFeedbackRepository interface {
	// Create inserts one feedback row; ID generated when empty.
	Create(ctx context.Context, fb *types.MessageFeedback) error
	// ListDisliked returns a tenant's not-yet-exported down votes, newest first.
	ListDisliked(ctx context.Context, tenantID uint64, limit int) ([]*types.MessageFeedback, error)
	// MarkUsedInGolden flags rows as exported into the golden set. tenantID is
	// part of the predicate so a stale or forged id list cannot touch another
	// workspace's rows.
	MarkUsedInGolden(ctx context.Context, tenantID uint64, ids []string) error
	// GetByID loads one feedback row scoped to its tenant. Returns (nil, nil)
	// when the row does not exist in that workspace.
	GetByID(ctx context.Context, tenantID uint64, id string) (*types.MessageFeedback, error)
	// GetByUserAndMessage returns the caller's existing feedback for one message
	// (任务156返工 P1-1, used by the upsert path in Submit). messageID == ""
	// has no "same message" semantics and returns (nil, nil).
	GetByUserAndMessage(
		ctx context.Context, tenantID uint64, userID, messageID string,
	) (*types.MessageFeedback, error)
	// Update rewrites the judgement columns only (rating / reason / comment /
	// question). It deliberately never touches used_in_golden or created_at:
	// re-voting must not un-export a row from the golden set, and the first
	// feedback time stays authoritative.
	Update(ctx context.Context, fb *types.MessageFeedback) error
	// ListPendingDown returns unprocessed down votes for the operations queue,
	// optionally filtered by reason. Newest first; total is the untruncated
	// match count. reasonCounts always covers every reason among the
	// unprocessed down votes in scope, so the UI can render its filter tabs
	// without a second round trip.
	//
	// tenantIDs is the company-wide scope (root tenant + its departments) so the
	// queue reflects the whole company, not one department.
	ListPendingDown(
		ctx context.Context, tenantIDs []uint64, reason string, limit, offset int,
	) (rows []*types.MessageFeedback, total int64, reasonCounts map[string]int64, err error)
}
