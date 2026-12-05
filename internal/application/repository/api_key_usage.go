package repository

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// APIKeyUsageRepository manages API key usage recording and aggregation.
type APIKeyUsageRepository struct {
	db *gorm.DB
}

// NewAPIKeyUsageRepository constructs the repository.
func NewAPIKeyUsageRepository(db *gorm.DB) *APIKeyUsageRepository {
	return &APIKeyUsageRepository{db: db}
}

// Record inserts a single usage record with UTC timestamp for PG/SQLite parity.
func (r *APIKeyUsageRepository) Record(ctx context.Context, rec *types.APIKeyUsageRecord) error {
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = time.Now().UTC()
	} else {
		rec.CreatedAt = rec.CreatedAt.UTC()
	}
	return r.db.WithContext(ctx).Create(rec).Error
}

// SummaryByKey returns aggregated usage for a single key strictly scoped to tenantID
// within [from, to). Uses ANSI CAST so PostgreSQL and SQLite behave identically.
func (r *APIKeyUsageRepository) SummaryByKey(
	ctx context.Context, tenantID uint64, apiKeyID int64, from, to time.Time,
) (*types.APIKeyUsageSummary, error) {
	from, to = from.UTC(), to.UTC()
	var result types.APIKeyUsageSummary
	err := r.db.WithContext(ctx).
		Model(&types.APIKeyUsageRecord{}).
		Where("tenant_id = ? AND api_key_id = ? AND created_at >= ? AND created_at < ?",
			tenantID, apiKeyID, from, to).
		Select(`
			api_key_id,
			COUNT(*) AS total_calls,
			COALESCE(SUM(input_tokens), 0) AS total_input,
			COALESCE(SUM(output_tokens), 0) AS total_output,
			COALESCE(SUM(total_tokens), 0) AS total_tokens,
			COUNT(CASE WHEN status = 'error' THEN 1 END) AS error_count,
			CAST(COALESCE(AVG(duration_ms), 0) AS INTEGER) AS avg_duration_ms
		`).
		Group("api_key_id").
		Scan(&result).Error
	if err != nil {
		return nil, err
	}
	result.APIKeyID = apiKeyID
	return &result, nil
}

// SummaryByTenant returns aggregated usage for all keys in a tenant within [from, to).
func (r *APIKeyUsageRepository) SummaryByTenant(
	ctx context.Context, tenantID uint64, from, to time.Time,
) ([]*types.APIKeyUsageSummary, error) {
	from, to = from.UTC(), to.UTC()
	var results []*types.APIKeyUsageSummary
	err := r.db.WithContext(ctx).
		Model(&types.APIKeyUsageRecord{}).
		Where("tenant_id = ? AND created_at >= ? AND created_at < ?", tenantID, from, to).
		Select(`
			api_key_id,
			COUNT(*) AS total_calls,
			COALESCE(SUM(input_tokens), 0) AS total_input,
			COALESCE(SUM(output_tokens), 0) AS total_output,
			COALESCE(SUM(total_tokens), 0) AS total_tokens,
			COUNT(CASE WHEN status = 'error' THEN 1 END) AS error_count,
			CAST(COALESCE(AVG(duration_ms), 0) AS INTEGER) AS avg_duration_ms
		`).
		Group("api_key_id").
		Find(&results).Error
	return results, err
}
