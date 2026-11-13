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

// AggregateByTenant sums tokens and server_tool_use for one tenant window.
func (r *llmUsageRepository) AggregateByTenant(
	ctx context.Context, tenantID uint64, since, until time.Time,
) (inputTokens, outputTokens, webSearchRequests int64, err error) {
	var result struct {
		InputTokens      int64
		OutputTokens     int64
		WebSearchReqs    int64
	}
	err = r.db.WithContext(ctx).Model(&types.LLMUsage{}).
		Select("COALESCE(SUM(input_tokens),0) as input_tokens, COALESCE(SUM(output_tokens),0) as output_tokens, COALESCE(SUM(web_search_requests),0) as web_search_reqs").
		Where("tenant_id = ? AND created_at >= ? AND created_at <= ?", tenantID, since, until).
		Scan(&result).Error
	return result.InputTokens, result.OutputTokens, result.WebSearchReqs, err
}
