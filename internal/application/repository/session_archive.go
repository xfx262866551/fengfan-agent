package repository

import (
	"context"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"time"
)

// SetArchived is an atomic, idempotent mutation. COALESCE preserves the first
// archive timestamp even when concurrent requests reach different replicas.
func (r *sessionRepository) SetArchived(ctx context.Context, tenantID uint64, userID, id string, archived bool) (*types.Session, error) {
	q := applySessionUserScope(r.db.WithContext(ctx).Model(&types.Session{}).
		Where("tenant_id = ? AND id = ?", tenantID, id), userID)
	var value any
	if archived {
		value = gorm.Expr("COALESCE(archived_at, ?)", time.Now().UTC())
	}
	result := q.UpdateColumn("archived_at", value)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, apperrors.ErrSessionNotFound
	}
	return r.Get(ctx, tenantID, userID, id)
}
