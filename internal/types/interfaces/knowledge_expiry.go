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
	// tenantIDs 为空时扫描全库，非空时仅限于给定租户集合。
	// includeReminded=false 时过滤已提醒的行，但已过期且上次仅在过期前提醒过
	// 的文档允许再次进入队列发送一次性「已过期」升级提醒。
	ListDueExpiry(
		ctx context.Context, tenantIDs []uint64, now time.Time, within time.Duration, includeReminded bool, limit int,
	) ([]*types.Knowledge, error)
	// MarkExpiryNotified 写入提醒标记，使同一文档同一到期阶段只提醒一次。
	MarkExpiryNotified(ctx context.Context, knowledgeID string, notifiedAt time.Time) error
}
