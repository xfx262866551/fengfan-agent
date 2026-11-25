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
	ctx context.Context, now time.Time, within time.Duration, includeReminded bool, limit int,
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
	if !includeReminded {
		// 只提醒"这一轮到期还没提醒过"的行。
		//
		// 谓词只能是 expiry_notified_at IS NULL：曾经写成
		// `expiry_notified_at < expires_at`，本意是"改了到期时间就重新提醒"，
		// 但它对**尚未过期**的文档永远为真（通知时间必然早于到期时间），
		// 于是「7 天内到期」那类每轮都会重发，正好把防坑 #10 的刷屏问题
		// 又造了回来。续期后重新提醒由写入路径负责——UpdateKnowledge 改了
		// expires_at 就把 expiry_notified_at 清空。
		query = query.Where("expiry_notified_at IS NULL")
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
