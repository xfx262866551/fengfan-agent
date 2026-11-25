package interfaces

import (
	"context"
	"time"
)

// ZeroHitDocRow 是零命中/低命中巡检的一行（任务156/A82）。
type ZeroHitDocRow struct {
	KnowledgeID     string     `json:"knowledge_id"`
	Title           string     `json:"title"`
	FileName        string     `json:"file_name"`
	TenantID        uint64     `json:"tenant_id"`
	KnowledgeBaseID string     `json:"knowledge_base_id"`
	HitCount        int64      `json:"hit_count"`
	LastHitAt       *time.Time `json:"last_hit_at"`
	CreatedAt       time.Time  `json:"created_at"`
	ExpiresAt       *time.Time `json:"expires_at"`
}

// KnowledgeQualityRepository 提供零命中/低命中文档巡检所需的读模型。
//
// 统计窗口内「文档被问答答案引用了多少次」，引用来源是
// messages.knowledge_references。只读：这个接口没有任何删除方法，
// 巡检永远不删文档。
type KnowledgeQualityRepository interface {
	// ZeroHitDocs 返回窗口内命中次数 <= maxHits 的文档，按命中次数升序
	// （零命中的排最前）。scopeTenantIDs 是调用者可见的租户集合。
	ZeroHitDocs(
		ctx context.Context, scopeTenantIDs []uint64, since time.Time, maxHits int, limit int,
	) ([]*ZeroHitDocRow, error)
}
