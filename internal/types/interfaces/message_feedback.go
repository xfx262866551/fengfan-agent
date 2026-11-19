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
}
