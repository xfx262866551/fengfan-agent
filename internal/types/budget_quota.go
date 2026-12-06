package types

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// BudgetScopeType 表示 FinOps 预算配额的作用域层级（任务155/A81）。
type BudgetScopeType string

const (
	BudgetScopeCompany    BudgetScopeType = "company"
	BudgetScopeDepartment BudgetScopeType = "department"
	BudgetScopeUser       BudgetScopeType = "user"
)

// IsValid reports whether s is a supported budget quota scope.
func (s BudgetScopeType) IsValid() bool {
	return s == BudgetScopeCompany || s == BudgetScopeDepartment || s == BudgetScopeUser
}

// BudgetOverLimitAction 定义月度预算达到 100% 后的调控策略。
type BudgetOverLimitAction string

const (
	BudgetActionWarnOnly      BudgetOverLimitAction = "warn_only"
	BudgetActionDowngradePool BudgetOverLimitAction = "downgrade_pool"
	BudgetActionBlock         BudgetOverLimitAction = "block"
)

// IsValid reports whether a is a supported over-limit policy.
func (a BudgetOverLimitAction) IsValid() bool {
	return a == BudgetActionWarnOnly || a == BudgetActionDowngradePool || a == BudgetActionBlock
}

// BudgetQuota 对应 budget_quotas 表（PG 000168 / SQLite 000074）。
type BudgetQuota struct {
	ID                     string         `json:"id" gorm:"type:varchar(36);primaryKey"`
	RootTenantID           uint64         `json:"root_tenant_id" gorm:"not null;index"`
	ScopeType              string         `json:"scope_type" gorm:"type:varchar(16);not null"`
	ScopeID                string         `json:"scope_id" gorm:"type:varchar(64);not null"`
	DepartmentTenantID     *uint64        `json:"department_tenant_id,omitempty"`
	MonthlyTokenLimit      int64          `json:"monthly_token_limit" gorm:"not null;default:0"`
	MonthlyCostLimitMicros int64          `json:"monthly_cost_limit_micros" gorm:"not null;default:0"`
	WarnThresholdPercent   int            `json:"warn_threshold_percent" gorm:"not null;default:80"`
	OverLimitAction        string         `json:"over_limit_action" gorm:"type:varchar(24);not null;default:'warn_only'"`
	DowngradePoolID        string         `json:"downgrade_pool_id" gorm:"type:varchar(36);not null;default:''"`
	Enabled                bool           `json:"enabled" gorm:"not null;default:true"`
	CreatedByUserID        string         `json:"created_by_user_id" gorm:"type:varchar(36);not null;default:''"`
	UpdatedByUserID        string         `json:"updated_by_user_id" gorm:"type:varchar(36);not null;default:''"`
	CreatedAt              time.Time      `json:"created_at"`
	UpdatedAt              time.Time      `json:"updated_at"`
	DeletedAt              gorm.DeletedAt `json:"deleted_at,omitempty" gorm:"index"`
}

func (BudgetQuota) TableName() string { return "budget_quotas" }

func (q *BudgetQuota) BeforeCreate(*gorm.DB) error {
	if q.ID == "" {
		q.ID = uuid.NewString()
	}
	return nil
}

// BudgetAlertEvent 对应 budget_alert_events 表：同月同档同作用域最多落库告警一次。
type BudgetAlertEvent struct {
	ID               string    `json:"id" gorm:"type:varchar(36);primaryKey"`
	QuotaID          string    `json:"quota_id" gorm:"type:varchar(36);not null"`
	RootTenantID     uint64    `json:"root_tenant_id" gorm:"not null;index"`
	ScopeType        string    `json:"scope_type" gorm:"type:varchar(16);not null"`
	ScopeID          string    `json:"scope_id" gorm:"type:varchar(64);not null"`
	MonthKey         string    `json:"month_key" gorm:"type:varchar(7);not null"`
	Threshold        int       `json:"threshold" gorm:"not null"`
	UsedTokens       int64     `json:"used_tokens" gorm:"not null;default:0"`
	UsedCostMicros   int64     `json:"used_cost_micros" gorm:"not null;default:0"`
	LimitTokens      int64     `json:"limit_tokens" gorm:"not null;default:0"`
	LimitCostMicros  int64     `json:"limit_cost_micros" gorm:"not null;default:0"`
	NotifiedChannels string    `json:"notified_channels" gorm:"type:varchar(128);not null;default:''"`
	CreatedAt        time.Time `json:"created_at"`
}

func (BudgetAlertEvent) TableName() string { return "budget_alert_events" }

func (e *BudgetAlertEvent) BeforeCreate(*gorm.DB) error {
	if e.ID == "" {
		e.ID = uuid.NewString()
	}
	return nil
}

// BudgetDecision 表示一次问答入口的预算判定结论（通过 Context 传递，避免 handler 与 service 重复查库）。
type BudgetDecision struct {
	Blocked         bool                  `json:"blocked"`
	Action          BudgetOverLimitAction `json:"action,omitempty"`
	Message         string                `json:"message,omitempty"`
	WarningHeader   string                `json:"warning_header,omitempty"`
	ScopeType       BudgetScopeType       `json:"scope_type,omitempty"`
	ScopeID         string                `json:"scope_id,omitempty"`
	UsagePercent    int                   `json:"usage_percent"`
	DowngradePoolID string                `json:"downgrade_pool_id,omitempty"`
	UsedTokens      int64                 `json:"used_tokens"`
	LimitTokens     int64                 `json:"limit_tokens"`
	UsedCostMicros  int64                 `json:"used_cost_micros"`
	LimitCostMicros int64                 `json:"limit_cost_micros"`
	// Release 幂等归还本次 Evaluate 在 Redis 预扣的在途 token（由 sync.Once 保护，结算与异常收尾可安全重复调用）。
	Release func() `json:"-"`
}

// ReleaseInflight 幂等释放本次判定持有的在途预留额度（nil 安全）。
func (d *BudgetDecision) ReleaseInflight() {
	if d != nil && d.Release != nil {
		d.Release()
	}
}

type budgetDecisionContextKeyType struct{}

var budgetDecisionContextKey = budgetDecisionContextKeyType{}

// WithBudgetDecision attaches the pre-evaluated budget decision to ctx so downstream
// QA/model resolution reuses the same snapshot without hitting the DB again.
func WithBudgetDecision(ctx context.Context, d *BudgetDecision) context.Context {
	if ctx == nil || d == nil {
		return ctx
	}
	return context.WithValue(ctx, budgetDecisionContextKey, d)
}

// BudgetDecisionFromContext returns the pre-evaluated budget decision, or nil.
func BudgetDecisionFromContext(ctx context.Context) *BudgetDecision {
	if ctx == nil {
		return nil
	}
	d, _ := ctx.Value(budgetDecisionContextKey).(*BudgetDecision)
	return d
}

// EffectiveBudgetActionStrictness ranks over-limit actions: block > downgrade_pool > warn_only.
func EffectiveBudgetActionStrictness(a BudgetOverLimitAction) int {
	switch BudgetOverLimitAction(strings.TrimSpace(string(a))) {
	case BudgetActionBlock:
		return 3
	case BudgetActionDowngradePool:
		return 2
	case BudgetActionWarnOnly:
		return 1
	default:
		return 0
	}
}
