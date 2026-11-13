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

// noAnswerRecordRepository implements interfaces.NoAnswerRecordRepository
// (schema: migrations/versioned/000139_no_answer_records.up.sql).
type noAnswerRecordRepository struct {
	db *gorm.DB
}

// NewNoAnswerRecordRepository constructs the GORM-backed implementation.
func NewNoAnswerRecordRepository(db *gorm.DB) interfaces.NoAnswerRecordRepository {
	return &noAnswerRecordRepository{db: db}
}

// Create inserts one unanswered-question record; ID generated when empty.
func (r *noAnswerRecordRepository) Create(ctx context.Context, rec *types.NoAnswerRecord) error {
	if rec == nil {
		return errors.New("no_answer_records: nil record")
	}
	if rec.TenantID == 0 || rec.Question == "" {
		return errors.New("no_answer_records: tenant_id and question are required")
	}
	if rec.ID == "" {
		rec.ID = uuid.NewString()
	}
	return r.db.WithContext(ctx).Create(rec).Error
}

// ListByTenant returns records for one tenant within a time window, newest first.
func (r *noAnswerRecordRepository) ListByTenant(
	ctx context.Context, tenantID uint64, since time.Time, limit int,
) ([]*types.NoAnswerRecord, error) {
	if limit <= 0 {
		limit = 100
	}
	var rows []*types.NoAnswerRecord
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND created_at >= ?", tenantID, since).
		Order("created_at DESC").
		Limit(limit).
		Find(&rows).Error
	return rows, err
}

// CountByReason aggregates records by reason for one tenant since a time.
func (r *noAnswerRecordRepository) CountByReason(
	ctx context.Context, tenantID uint64, since time.Time,
) (map[string]int64, error) {
	type reasonCount struct {
		Reason string `json:"reason"`
		Count  int64  `json:"count"`
	}
	var rows []reasonCount
	err := r.db.WithContext(ctx).Model(&types.NoAnswerRecord{}).
		Select("reason, count(*) as count").
		Where("tenant_id = ? AND created_at >= ?", tenantID, since).
		Group("reason").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, row := range rows {
		out[row.Reason] = row.Count
	}
	return out, nil
}
