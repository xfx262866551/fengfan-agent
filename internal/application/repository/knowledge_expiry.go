package repository

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

// 任务156/A82：文档有效期扫描的读模型。
//
// 刻意只提供「查到期文档」与「写提醒标记」两个方法。本文件里没有任何
// Delete/Update 文档内容的路径——到期只提醒，删除必须人工（防坑 #2）。

type knowledgeExpiryRepository struct{ db *gorm.DB }

// NewKnowledgeExpiryRepository builds the expiry scan repository.
func NewKnowledgeExpiryRepository(db *gorm.DB) interfaces.KnowledgeExpiryRepository {
	return &knowledgeExpiryRepository{db: db}
}

// ListDueExpiry returns documents that are already expired or expire within
// `within`, oldest deadline first.
//
// includeReminded=false filters out rows already reminded for the current
// deadline, which is what the daily scan uses to avoid paging admins about the
// same document every day (防坑 #10).
func (r *knowledgeExpiryRepository) ListDueExpiry(
	ctx context.Context, tenantIDs []uint64, now time.Time, within time.Duration, includeReminded bool, limit int,
) ([]*types.Knowledge, error) {
	if limit <= 0 {
		limit = 500
	}
	horizon := now.Add(within)
	query := r.db.WithContext(ctx).Model(&types.Knowledge{}).
		Where("expires_at IS NOT NULL AND expires_at <= ?", horizon).
		Where("deleted_at IS NULL").
		Order("expires_at ASC").
		Limit(limit)
	if len(tenantIDs) > 0 {
		query = query.Where("tenant_id IN ?", tenantIDs)
	}
	if !includeReminded {
		// 区分「临期提醒」与「已过期升级提醒」（任务156 审计 P2-3）：
		// - 未提醒过：expiry_notified_at IS NULL；
		// - 此前仅在过期前发过临期提醒，现已真正到期：expires_at <= now AND expiry_notified_at < expires_at；
		// - 尚未到期且已提醒过的文档两项皆不满足，不会重复刷屏；
		// - 已过期阶段被标记（notifiedAt >= expires_at）后，两项皆不满足，也不会重复刷屏。
		query = query.Where(
			"expiry_notified_at IS NULL OR (expires_at <= ? AND expiry_notified_at < expires_at)",
			now,
		)
	}
	var rows []*types.Knowledge
	if err := query.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// MarkExpiryNotified stamps the reminder time for one document.
func (r *knowledgeExpiryRepository) MarkExpiryNotified(
	ctx context.Context, knowledgeID string, notifiedAt time.Time,
) error {
	if knowledgeID == "" {
		return nil
	}
	return r.db.WithContext(ctx).Model(&types.Knowledge{}).
		Where("id = ?", knowledgeID).
		Update("expiry_notified_at", notifiedAt).Error
}
