package repository

import (
	"context"
	"encoding/json"
	"sort"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

// 任务156/A82：零命中/低命中文档巡检。
//
// 口径：在统计窗口内，统计每个文档被问答答案引用的次数。引用来源是
// messages.knowledge_references（References = []*SearchResult），每条引用的
// knowledge_id 就是被用到的那篇文档。
//
// 为什么在 Go 里聚合而不是 SQL：knowledge_references 在 PostgreSQL 是 JSONB、
// 在 SQLite 是 TEXT，两边的解析函数完全不同（jsonb_array_elements vs json_each）。
// 巡检是运营页的按需查询（窗口内 + 有上限），数据量远小于计量表，取回后在
// 内存聚合既省掉一套方言分支，也不会把正文带出来（引用里没有答案正文）。

type knowledgeQualityRepository struct{ db *gorm.DB }

// NewKnowledgeQualityRepository builds the zero-hit inspection repository.
func NewKnowledgeQualityRepository(db *gorm.DB) interfaces.KnowledgeQualityRepository {
	return &knowledgeQualityRepository{db: db}
}

// referenceScanCap bounds how many assistant messages one inspection pass parses.
// 20k messages is far above a month of real traffic for one company and keeps the
// JSON unmarshal bounded if a tenant's history is pathological.
const referenceScanCap = 20000

func (r *knowledgeQualityRepository) ZeroHitDocs(
	ctx context.Context, scopeTenantIDs []uint64, since time.Time, maxHits int, limit int,
) ([]*interfaces.ZeroHitDocRow, error) {
	if len(scopeTenantIDs) == 0 {
		return []*interfaces.ZeroHitDocRow{}, nil
	}
	if maxHits < 0 {
		maxHits = 0
	}
	if limit <= 0 {
		limit = 200
	}
	if limit > 1000 {
		limit = 1000
	}

	hits, lastHit, err := r.referenceHits(ctx, scopeTenantIDs, since)
	if err != nil {
		return nil, err
	}

	// 必须关联 knowledge_bases 排除个人私密库与 FAQ 虚拟文档行；
	// 且严禁在命中过滤前对数据库 LIMIT，否则最新 N 篇均有命中时会漏掉更早的零命中文档（任务156 审计 P1-1）。
	rows := make([]*types.Knowledge, 0)
	query := r.db.WithContext(ctx).Model(&types.Knowledge{}).
		Select("knowledges.*").
		Joins("JOIN knowledge_bases kb ON kb.id = knowledges.knowledge_base_id AND kb.deleted_at IS NULL").
		Where("knowledges.tenant_id IN ? AND knowledges.deleted_at IS NULL", scopeTenantIDs).
		Where("knowledges.enable_status = ?", "enabled").
		Where("COALESCE(kb.hierarchy, '') <> ?", string(types.KBHierarchyPersonal)).
		Where("COALESCE(kb.type, '') <> ? AND COALESCE(knowledges.type, '') <> ?", types.KnowledgeBaseTypeFAQ, types.KnowledgeBaseTypeFAQ)
	if err := query.Find(&rows).Error; err != nil {
		return nil, err
	}

	out := make([]*interfaces.ZeroHitDocRow, 0, len(rows))
	for _, knowledge := range rows {
		count := hits[knowledge.ID]
		if count > int64(maxHits) {
			continue
		}
		row := &interfaces.ZeroHitDocRow{
			KnowledgeID:     knowledge.ID,
			Title:           knowledge.Title,
			FileName:        knowledge.FileName,
			TenantID:        knowledge.TenantID,
			KnowledgeBaseID: knowledge.KnowledgeBaseID,
			HitCount:        count,
			CreatedAt:       knowledge.CreatedAt,
			ExpiresAt:       knowledge.ExpiresAt,
		}
		if ts, ok := lastHit[knowledge.ID]; ok {
			row.LastHitAt = &ts
		}
		out = append(out, row)
	}

	// 零命中优先，其次命中少的，最后按最近创建，排序过滤后再按 limit 截断。
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].HitCount != out[j].HitCount {
			return out[i].HitCount < out[j].HitCount
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// referenceHits tallies per-document reference counts and the newest reference
// timestamp from assistant messages inside the window.
func (r *knowledgeQualityRepository) referenceHits(
	ctx context.Context, scopeTenantIDs []uint64, since time.Time,
) (map[string]int64, map[string]time.Time, error) {
	type messageRefRow struct {
		KnowledgeReferences string
		CreatedAt           time.Time
	}
	var rows []messageRefRow

	// messages 表没有 tenant_id 列，租户范围要通过 sessions 关联。
	if err := r.db.WithContext(ctx).Raw(`
SELECT m.knowledge_references AS knowledge_references, m.created_at AS created_at
FROM messages m
JOIN sessions s ON s.id = m.session_id AND s.deleted_at IS NULL
WHERE s.tenant_id IN ? AND m.deleted_at IS NULL AND m.created_at >= ?
  AND m.role = ? AND m.knowledge_references IS NOT NULL
ORDER BY m.created_at DESC
LIMIT ?`, scopeTenantIDs, since, "assistant", referenceScanCap).
		Scan(&rows).Error; err != nil {
		return nil, nil, err
	}

	hits := make(map[string]int64, len(rows))
	lastHit := make(map[string]time.Time, len(rows))
	for _, row := range rows {
		raw := row.KnowledgeReferences
		if raw == "" || raw == "[]" || raw == "null" {
			continue
		}
		var refs []struct {
			KnowledgeID string `json:"knowledge_id"`
		}
		if err := json.Unmarshal([]byte(raw), &refs); err != nil {
			// 单条脏引用不影响整轮巡检。
			continue
		}
		seen := make(map[string]bool, len(refs))
		for _, ref := range refs {
			if ref.KnowledgeID == "" || seen[ref.KnowledgeID] {
				// 同一条答案多次引用同一文档只算一次命中。
				continue
			}
			seen[ref.KnowledgeID] = true
			hits[ref.KnowledgeID]++
			if prev, ok := lastHit[ref.KnowledgeID]; !ok || row.CreatedAt.After(prev) {
				lastHit[ref.KnowledgeID] = row.CreatedAt
			}
		}
	}
	return hits, lastHit, nil
}
