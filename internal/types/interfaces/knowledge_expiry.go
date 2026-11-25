package interfaces

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// KnowledgeExpiryRepository 是文档有效期扫描的读写模型（任务156/A82）。
//
// 只有读 + 写提醒标记，**没有任何删除方法**：到期只提醒，删除必须人工
// （防坑 #2：自动删除 = 数据丢失）。
type KnowledgeExpiryRepository interface {
	// ListDueExpiry 返回已过期或将在 within 内到期的文档（按到期时间升序）。
	// includeReminded=false 时只返回还没提醒过的行，供一轮扫描避免刷屏。
	ListDueExpiry(
		ctx context.Context, now time.Time, within time.Duration, includeReminded bool, limit int,
	) ([]*types.Knowledge, error)
	// MarkExpiryNotified 写入提醒标记，使同一文档同一到期时间只提醒一次。
	MarkExpiryNotified(ctx context.Context, knowledgeID string, notifiedAt time.Time) error
}
