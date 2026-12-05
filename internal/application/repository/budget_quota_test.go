package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupBudgetQuotaTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	ddl := []string{
		`CREATE TABLE IF NOT EXISTS budget_quotas (
			id VARCHAR(36) PRIMARY KEY,
			root_tenant_id INTEGER NOT NULL,
			scope_type VARCHAR(16) NOT NULL,
			scope_id VARCHAR(64) NOT NULL,
			department_tenant_id INTEGER,
			monthly_token_limit INTEGER NOT NULL DEFAULT 0,
			monthly_cost_limit_micros INTEGER NOT NULL DEFAULT 0,
			warn_threshold_percent INTEGER NOT NULL DEFAULT 80,
			over_limit_action VARCHAR(24) NOT NULL DEFAULT 'warn_only',
			downgrade_pool_id VARCHAR(36) NOT NULL DEFAULT '',
			enabled INTEGER NOT NULL DEFAULT 1,
			created_by_user_id VARCHAR(36) NOT NULL DEFAULT '',
			updated_by_user_id VARCHAR(36) NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			deleted_at DATETIME
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_budget_quotas_scope ON budget_quotas (root_tenant_id, scope_type, scope_id) WHERE deleted_at IS NULL`,
		`CREATE TABLE IF NOT EXISTS budget_alert_events (
			id VARCHAR(36) PRIMARY KEY,
			quota_id VARCHAR(36) NOT NULL,
			root_tenant_id INTEGER NOT NULL,
			scope_type VARCHAR(16) NOT NULL,
			scope_id VARCHAR(64) NOT NULL,
			month_key VARCHAR(7) NOT NULL,
			threshold INTEGER NOT NULL,
			used_tokens INTEGER NOT NULL DEFAULT 0,
			used_cost_micros INTEGER NOT NULL DEFAULT 0,
			limit_tokens INTEGER NOT NULL DEFAULT 0,
			limit_cost_micros INTEGER NOT NULL DEFAULT 0,
			notified_channels VARCHAR(128) NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_budget_alert_events_once_per_month ON budget_alert_events (scope_type, scope_id, month_key, threshold)`,
		`CREATE TABLE IF NOT EXISTS llm_usage (
			id VARCHAR(36) PRIMARY KEY,
			tenant_id INTEGER NOT NULL,
			user_id VARCHAR(36),
			provider VARCHAR(64) NOT NULL,
			model VARCHAR(128),
			input_tokens INTEGER NOT NULL DEFAULT 0,
			output_tokens INTEGER NOT NULL DEFAULT 0,
			cache_read_tokens INTEGER NOT NULL DEFAULT 0,
			cache_creation_tokens INTEGER NOT NULL DEFAULT 0,
			web_search_requests INTEGER NOT NULL DEFAULT 0,
			web_fetch_requests INTEGER NOT NULL DEFAULT 0,
			scene VARCHAR(64),
			session_id VARCHAR(64),
			request_id VARCHAR(64) NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			model_id VARCHAR(64),
			model_type VARCHAR(24),
			pool_id VARCHAR(64),
			failover_from_model_id VARCHAR(64),
			agent_id VARCHAR(64),
			agent_name VARCHAR(128),
			tools_used TEXT,
			reasoning_effort VARCHAR(16),
			unit_count INTEGER NOT NULL DEFAULT 0,
			duration_ms INTEGER NOT NULL DEFAULT 0,
			estimated_cost_micros INTEGER NOT NULL DEFAULT 0
		)`,
	}
	for _, stmt := range ddl {
		require.NoError(t, db.Exec(stmt).Error)
	}
	return db
}

func TestBudgetQuotaRepositoryCRUDAndDedup(t *testing.T) {
	db := setupBudgetQuotaTestDB(t)
	repo := NewBudgetQuotaRepository(db)
	ctx := context.Background()

	deptID := uint64(11)
	row := &types.BudgetQuota{
		RootTenantID:           1,
		ScopeType:              string(types.BudgetScopeDepartment),
		ScopeID:                "11",
		DepartmentTenantID:     &deptID,
		MonthlyTokenLimit:      50000,
		MonthlyCostLimitMicros: 2000000,
		WarnThresholdPercent:   80,
		OverLimitAction:        string(types.BudgetActionBlock),
		Enabled:                true,
		CreatedByUserID:        "admin-1",
	}
	require.NoError(t, repo.Create(ctx, row))
	require.NotEmpty(t, row.ID)

	// 同级同作用域重复创建必须报 ErrBudgetQuotaDuplicate。
	dup := &types.BudgetQuota{
		RootTenantID: 1,
		ScopeType:    string(types.BudgetScopeDepartment),
		ScopeID:      "11",
	}
	require.ErrorIs(t, repo.Create(ctx, dup), ErrBudgetQuotaDuplicate)

	// 读取与更新
	got, err := repo.GetByID(ctx, row.ID)
	require.NoError(t, err)
	require.Equal(t, int64(50000), got.MonthlyTokenLimit)

	got.MonthlyTokenLimit = 60000
	got.Enabled = false
	require.NoError(t, repo.Update(ctx, got))

	enabledList, err := repo.ListEnabledByRoot(ctx, 1)
	require.NoError(t, err)
	require.Empty(t, enabledList)

	// 软删后同作用域允许重新创建
	require.NoError(t, repo.SoftDelete(ctx, got.ID))
	require.ErrorIs(t, repo.SoftDelete(ctx, got.ID), ErrBudgetQuotaNotFound)
	require.NoError(t, repo.Create(ctx, dup))

	// 月度预警原子去重
	evt := &types.BudgetAlertEvent{
		QuotaID:      dup.ID,
		RootTenantID: 1,
		ScopeType:    string(types.BudgetScopeDepartment),
		ScopeID:      "11",
		MonthKey:     "2026-11",
		Threshold:    80,
		UsedTokens:   40000,
		LimitTokens:  50000,
	}
	inserted, err := repo.TryInsertAlertEvent(ctx, evt)
	require.NoError(t, err)
	require.True(t, inserted)

	insertedAgain, err := repo.TryInsertAlertEvent(ctx, &types.BudgetAlertEvent{
		QuotaID:      dup.ID,
		RootTenantID: 1,
		ScopeType:    string(types.BudgetScopeDepartment),
		ScopeID:      "11",
		MonthKey:     "2026-11",
		Threshold:    80,
	})
	require.NoError(t, err)
	require.False(t, insertedAgain, "同月同档同作用域二次写入必须幂等忽略")
}

func TestBudgetQuotaRepositoryUsageAggregation(t *testing.T) {
	db := setupBudgetQuotaTestDB(t)
	repo := NewBudgetQuotaRepository(db)
	ctx := context.Background()

	now := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	lastMonth := time.Date(2026, 10, 31, 23, 59, 0, 0, time.UTC)
	require.NoError(t, db.Create(&types.LLMUsage{
		ID: "u1", TenantID: 11, UserID: "alice", Provider: "openai",
		InputTokens: 1000, OutputTokens: 500, EstimatedCostMicros: 3000, CreatedAt: now,
	}).Error)
	require.NoError(t, db.Create(&types.LLMUsage{
		ID: "u2", TenantID: 11, UserID: "bob", Provider: "openai",
		InputTokens: 200, OutputTokens: 300, EstimatedCostMicros: 1000, CreatedAt: now,
	}).Error)
	require.NoError(t, db.Create(&types.LLMUsage{
		ID: "u3-old", TenantID: 11, UserID: "alice", Provider: "openai",
		InputTokens: 9999, OutputTokens: 9999, EstimatedCostMicros: 99999, CreatedAt: lastMonth,
	}).Error)

	since := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	until := since.AddDate(0, 1, 0)

	deptTokens, deptCost, err := repo.SumMonthlyUsageByTenants(ctx, []uint64{11}, since, until)
	require.NoError(t, err)
	require.Equal(t, int64(2000), deptTokens)
	require.Equal(t, int64(4000), deptCost)

	aliceTokens, aliceCost, err := repo.SumMonthlyUsageByUser(ctx, []uint64{11}, "alice", since, until)
	require.NoError(t, err)
	require.Equal(t, int64(1500), aliceTokens)
	require.Equal(t, int64(3000), aliceCost)
}
