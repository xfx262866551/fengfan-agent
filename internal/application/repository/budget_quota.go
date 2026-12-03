package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	// ErrBudgetQuotaNotFound 表示预算配额不存在或已软删。
	ErrBudgetQuotaNotFound = errors.New("budget quota not found")
	// ErrBudgetQuotaDuplicate 表示同租户同作用域下已配置预算配额。
	ErrBudgetQuotaDuplicate = errors.New("budget quota duplicate scope")
)

// BudgetQuotaRepository 读写 FinOps 预算配额与月度预警去重记录，并聚合当月用量。
type BudgetQuotaRepository interface {
	Create(ctx context.Context, row *types.BudgetQuota) error
	Update(ctx context.Context, row *types.BudgetQuota) error
	SoftDelete(ctx context.Context, id string) error
	GetByID(ctx context.Context, id string) (*types.BudgetQuota, error)
	GetByScope(
		ctx context.Context,
		rootTenantID uint64,
		scopeType types.BudgetScopeType,
		scopeID string,
	) (*types.BudgetQuota, error)
	ListByRoot(
		ctx context.Context,
		rootTenantID uint64,
		departmentIDs []uint64,
		includeCompany bool,
	) ([]*types.BudgetQuota, error)
	ListEnabledByRoot(ctx context.Context, rootTenantID uint64) ([]*types.BudgetQuota, error)
	TryInsertAlertEvent(ctx context.Context, evt *types.BudgetAlertEvent) (bool, error)
	ListAlertEvents(
		ctx context.Context,
		rootTenantID uint64,
		monthKey string,
		limit int,
	) ([]*types.BudgetAlertEvent, error)
	SumMonthlyUsageByTenants(
		ctx context.Context,
		tenantIDs []uint64,
		since, until time.Time,
	) (tokens, costMicros int64, err error)
	SumMonthlyUsageByUser(
		ctx context.Context,
		tenantIDs []uint64,
		userID string,
		since, until time.Time,
	) (tokens, costMicros int64, err error)
}

type budgetQuotaRepository struct{ db *gorm.DB }

// NewBudgetQuotaRepository constructs the GORM-backed budget quota repository.
func NewBudgetQuotaRepository(db *gorm.DB) BudgetQuotaRepository {
	return &budgetQuotaRepository{db: db}
}

func (r *budgetQuotaRepository) Create(ctx context.Context, row *types.BudgetQuota) error {
	if row == nil {
		return errors.New("budget_quota: nil row")
	}
	if row.ID == "" {
		row.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	row.CreatedAt = now
	row.UpdatedAt = now
	if err := r.db.WithContext(ctx).Create(row).Error; err != nil {
		if isUniqueViolation(err) {
			return ErrBudgetQuotaDuplicate
		}
		return err
	}
	return nil
}

func (r *budgetQuotaRepository) Update(ctx context.Context, row *types.BudgetQuota) error {
	if row == nil {
		return errors.New("budget_quota: nil row")
	}
	row.UpdatedAt = time.Now().UTC()
	res := r.db.WithContext(ctx).Model(&types.BudgetQuota{}).
		Where("id = ? AND deleted_at IS NULL", row.ID).
		Updates(map[string]interface{}{
			"monthly_token_limit":       row.MonthlyTokenLimit,
			"monthly_cost_limit_micros": row.MonthlyCostLimitMicros,
			"warn_threshold_percent":    row.WarnThresholdPercent,
			"over_limit_action":         row.OverLimitAction,
			"downgrade_pool_id":         row.DowngradePoolID,
			"enabled":                   row.Enabled,
			"updated_by_user_id":        row.UpdatedByUserID,
			"updated_at":                row.UpdatedAt,
		})
	if res.Error != nil {
		if isUniqueViolation(res.Error) {
			return ErrBudgetQuotaDuplicate
		}
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrBudgetQuotaNotFound
	}
	return nil
}

func (r *budgetQuotaRepository) SoftDelete(ctx context.Context, id string) error {
	now := time.Now().UTC()
	res := r.db.WithContext(ctx).Model(&types.BudgetQuota{}).
		Where("id = ? AND deleted_at IS NULL", id).
		Updates(map[string]interface{}{"deleted_at": now, "updated_at": now})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrBudgetQuotaNotFound
	}
	return nil
}

func (r *budgetQuotaRepository) GetByID(ctx context.Context, id string) (*types.BudgetQuota, error) {
	var row types.BudgetQuota
	err := r.db.WithContext(ctx).
		Where("id = ? AND deleted_at IS NULL", id).
		First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrBudgetQuotaNotFound
		}
		return nil, err
	}
	return &row, nil
}

func (r *budgetQuotaRepository) GetByScope(
	ctx context.Context,
	rootTenantID uint64,
	scopeType types.BudgetScopeType,
	scopeID string,
) (*types.BudgetQuota, error) {
	var row types.BudgetQuota
	err := r.db.WithContext(ctx).
		Where("root_tenant_id = ? AND scope_type = ? AND scope_id = ? AND deleted_at IS NULL",
			rootTenantID, string(scopeType), scopeID).
		First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

func (r *budgetQuotaRepository) ListByRoot(
	ctx context.Context,
	rootTenantID uint64,
	departmentIDs []uint64,
	includeCompany bool,
) ([]*types.BudgetQuota, error) {
	q := r.db.WithContext(ctx).Model(&types.BudgetQuota{}).
		Where("root_tenant_id = ? AND deleted_at IS NULL", rootTenantID)
	if !includeCompany {
		if len(departmentIDs) == 0 {
			return []*types.BudgetQuota{}, nil
		}
		q = q.Where("scope_type IN ? AND department_tenant_id IN ?",
			[]string{string(types.BudgetScopeDepartment), string(types.BudgetScopeUser)},
			departmentIDs,
		)
	}
	var rows []*types.BudgetQuota
	orderSQL := "CASE scope_type WHEN 'company' THEN 0 WHEN 'department' THEN 1 ELSE 2 END ASC, created_at ASC"
	if err := q.Order(orderSQL).Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *budgetQuotaRepository) ListEnabledByRoot(
	ctx context.Context,
	rootTenantID uint64,
) ([]*types.BudgetQuota, error) {
	var rows []*types.BudgetQuota
	err := r.db.WithContext(ctx).Model(&types.BudgetQuota{}).
		Where("root_tenant_id = ? AND enabled = ? AND deleted_at IS NULL", rootTenantID, true).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// TryInsertAlertEvent 原子尝试写入月度预警记录；若同月同档同作用域已存在则返回 (false, nil)。
func (r *budgetQuotaRepository) TryInsertAlertEvent(
	ctx context.Context,
	evt *types.BudgetAlertEvent,
) (bool, error) {
	if evt == nil {
		return false, errors.New("budget_alert_event: nil row")
	}
	if evt.ID == "" {
		evt.ID = uuid.NewString()
	}
	if evt.CreatedAt.IsZero() {
		evt.CreatedAt = time.Now().UTC()
	}
	if err := r.db.WithContext(ctx).Create(evt).Error; err != nil {
		if isUniqueViolation(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (r *budgetQuotaRepository) ListAlertEvents(
	ctx context.Context,
	rootTenantID uint64,
	monthKey string,
	limit int,
) ([]*types.BudgetAlertEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := r.db.WithContext(ctx).Model(&types.BudgetAlertEvent{}).
		Where("root_tenant_id = ?", rootTenantID)
	if monthKey != "" {
		q = q.Where("month_key = ?", monthKey)
	}
	var rows []*types.BudgetAlertEvent
	err := q.Order("created_at DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *budgetQuotaRepository) SumMonthlyUsageByTenants(
	ctx context.Context,
	tenantIDs []uint64,
	since, until time.Time,
) (int64, int64, error) {
	if len(tenantIDs) == 0 {
		return 0, 0, nil
	}
	var res struct {
		TotalTokens     int64
		TotalCostMicros int64
	}
	err := r.db.WithContext(ctx).Raw(`
SELECT
  COALESCE(SUM(input_tokens + output_tokens), 0) AS total_tokens,
  COALESCE(SUM(estimated_cost_micros), 0) AS total_cost_micros
FROM llm_usage
WHERE tenant_id IN ? AND created_at >= ? AND created_at < ?`,
		tenantIDs, since, until,
	).Scan(&res).Error
	return res.TotalTokens, res.TotalCostMicros, err
}

func (r *budgetQuotaRepository) SumMonthlyUsageByUser(
	ctx context.Context,
	tenantIDs []uint64,
	userID string,
	since, until time.Time,
) (int64, int64, error) {
	if len(tenantIDs) == 0 || userID == "" {
		return 0, 0, nil
	}
	var res struct {
		TotalTokens     int64
		TotalCostMicros int64
	}
	err := r.db.WithContext(ctx).Raw(`
SELECT
  COALESCE(SUM(input_tokens + output_tokens), 0) AS total_tokens,
  COALESCE(SUM(estimated_cost_micros), 0) AS total_cost_micros
FROM llm_usage
WHERE tenant_id IN ? AND user_id = ? AND created_at >= ? AND created_at < ?`,
		tenantIDs, userID, since, until,
	).Scan(&res).Error
	return res.TotalTokens, res.TotalCostMicros, err
}
