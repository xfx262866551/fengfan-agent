package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// llmUsageRepository implements interfaces.LLMUsageRepository
// (schema: migrations/versioned/000137_enterprise_kb_access.up.sql llm_usage).
type llmUsageRepository struct {
	db *gorm.DB
}

// NewLLMUsageRepository constructs the GORM-backed implementation.
func NewLLMUsageRepository(db *gorm.DB) interfaces.LLMUsageRepository {
	return &llmUsageRepository{db: db}
}

// Create records one metered call; ID generated when empty.
func (r *llmUsageRepository) Create(ctx context.Context, usage *types.LLMUsage) error {
	if usage == nil {
		return errors.New("llm_usage: nil usage")
	}
	if usage.TenantID == 0 {
		return errors.New("llm_usage: tenant_id is required")
	}
	if usage.ID == "" {
		usage.ID = uuid.NewString()
	}
	return r.db.WithContext(ctx).Create(usage).Error
}

// ListByTenant returns usage rows within a time window, newest first.
func (r *llmUsageRepository) ListByTenant(
	ctx context.Context, tenantID uint64, since, until time.Time, limit int,
) ([]*types.LLMUsage, error) {
	if limit <= 0 {
		limit = 100
	}
	var rows []*types.LLMUsage
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND created_at >= ? AND created_at <= ?", tenantID, since, until).
		Order("created_at DESC").
		Limit(limit).
		Find(&rows).Error
	return rows, err
}

// AggregateByTenants 按租户分组合计用量（任务19 部门维度报表）。
// tenantIDs 为空时返回空集；按总 token 降序，便于报表直接展示。
func (r *llmUsageRepository) AggregateByTenants(
	ctx context.Context, tenantIDs []uint64, since, until time.Time,
) ([]interfaces.DepartmentUsage, error) {
	if len(tenantIDs) == 0 {
		return nil, nil
	}
	var rows []interfaces.DepartmentUsage
	err := r.db.WithContext(ctx).Model(&types.LLMUsage{}).
		Select(`tenant_id,
			COALESCE(SUM(input_tokens),0) as input_tokens,
			COALESCE(SUM(output_tokens),0) as output_tokens,
			COALESCE(SUM(cache_read_tokens),0) as cache_read_tokens,
			COALESCE(SUM(cache_creation_tokens),0) as cache_creation_tokens,
			COALESCE(SUM(web_search_requests),0) as web_search_requests`).
		Where("tenant_id IN ? AND created_at >= ? AND created_at <= ?", tenantIDs, since, until).
		Group("tenant_id").
		Order("SUM(input_tokens + output_tokens) DESC").
		Scan(&rows).Error
	for i := range rows {
		rows[i].CacheHitRate = calcCacheHitRate(rows[i].CacheReadTokens, rows[i].InputTokens)
	}
	return rows, err
}

func (r *llmUsageRepository) AggregateCacheByTenant(
	ctx context.Context, tenantID uint64, since, until time.Time,
) (cacheReadTokens, cacheCreationTokens int64, err error) {
	var result struct {
		CacheReadTokens     int64
		CacheCreationTokens int64
	}
	err = r.db.WithContext(ctx).Model(&types.LLMUsage{}).
		Select("COALESCE(SUM(cache_read_tokens),0) as cache_read_tokens, COALESCE(SUM(cache_creation_tokens),0) as cache_creation_tokens").
		Where("tenant_id = ? AND created_at >= ? AND created_at <= ?", tenantID, since, until).
		Scan(&result).Error
	return result.CacheReadTokens, result.CacheCreationTokens, err
}
func (r *llmUsageRepository) AggregateByTenant(
	ctx context.Context, tenantID uint64, since, until time.Time,
) (inputTokens, outputTokens, webSearchRequests int64, err error) {
	var result struct {
		InputTokens   int64
		OutputTokens  int64
		WebSearchReqs int64
	}
	err = r.db.WithContext(ctx).Model(&types.LLMUsage{}).
		Select("COALESCE(SUM(input_tokens),0) as input_tokens, COALESCE(SUM(output_tokens),0) as output_tokens, COALESCE(SUM(web_search_requests),0) as web_search_reqs").
		Where("tenant_id = ? AND created_at >= ? AND created_at <= ?", tenantID, since, until).
		Scan(&result).Error
	return result.InputTokens, result.OutputTokens, result.WebSearchReqs, err
}
