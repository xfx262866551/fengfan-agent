package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newLLMUsageRepo(t *testing.T) interfaces.LLMUsageRepository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.LLMUsage{}))
	return NewLLMUsageRepository(db)
}

// 正例：落库 → 按租户/时间窗查询
func TestLLMUsageCreateAndList(t *testing.T) {
	r := newLLMUsageRepo(t)
	now := time.Now()
	require.NoError(t, r.Create(context.Background(), &types.LLMUsage{
		TenantID: 100, UserID: "user-1", Provider: "deepseek", Model: "deepseek-flash",
		InputTokens: 9078, OutputTokens: 1686, WebSearchRequests: 1,
		Scene: "chat", SessionID: "sess-1", CreatedAt: now,
	}))
	rows, err := r.ListByTenant(context.Background(), 100, now.Add(-time.Hour), now.Add(time.Hour), 50)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, int64(9078), rows[0].InputTokens)
	assert.Equal(t, 1, rows[0].WebSearchRequests)
}

// A9 聚合：多行求和（含 server_tool_use）
func TestLLMUsageAggregateByTenant(t *testing.T) {
	r := newLLMUsageRepo(t)
	now := time.Now()
	for i := 0; i < 3; i++ {
		require.NoError(t, r.Create(context.Background(), &types.LLMUsage{
			TenantID: 100, UserID: "user-1", Provider: "deepseek",
			InputTokens: 1000, OutputTokens: 500, WebSearchRequests: 2,
			Scene: "chat", CreatedAt: now,
		}))
	}
	input, output, search, err := r.AggregateByTenant(context.Background(), 100, now.Add(-time.Hour), now.Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, int64(3000), input)
	assert.Equal(t, int64(1500), output)
	assert.Equal(t, int64(6), search)
}

// 隔离：租户之间不互见
func TestLLMUsageTenantIsolation(t *testing.T) {
	r := newLLMUsageRepo(t)
	now := time.Now()
	require.NoError(t, r.Create(context.Background(), &types.LLMUsage{
		TenantID: 100, UserID: "u", Provider: "deepseek", CreatedAt: now,
	}))
	_, _, _, err := r.AggregateByTenant(context.Background(), 200, now.Add(-time.Hour), now.Add(time.Hour))
	require.NoError(t, err)
	rows, err := r.ListByTenant(context.Background(), 200, now.Add(-time.Hour), now.Add(time.Hour), 50)
	require.NoError(t, err)
	assert.Empty(t, rows)
}

// 负例：缺租户
func TestLLMUsageCreateValidation(t *testing.T) {
	r := newLLMUsageRepo(t)
	require.Error(t, r.Create(context.Background(), &types.LLMUsage{Provider: "deepseek"}))
	require.Error(t, r.Create(context.Background(), nil))
}

func TestLLMUsageAndOpsStatsCacheTelemetry(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.LLMUsage{}, &types.Model{}))

	now := time.Now()
	usageRepo := NewLLMUsageRepository(db)
	require.NoError(t, usageRepo.Create(context.Background(), &types.LLMUsage{
		TenantID: 100, UserID: "u1", Provider: "zhipu", Model: "glm-5.3-flash", ModelID: "m1",
		ModelType: "KnowledgeQA", Scene: "chat_agent",
		InputTokens: 1000, OutputTokens: 200, CacheReadTokens: 800, CacheCreationTokens: 100,
		CreatedAt: now,
	}))
	require.NoError(t, usageRepo.Create(context.Background(), &types.LLMUsage{
		TenantID: 100, UserID: "u1", Provider: "zhipu", Model: "glm-5.3-flash", ModelID: "m1",
		ModelType: "KnowledgeQA", Scene: "chat_rag",
		InputTokens: 1000, OutputTokens: 100, CacheReadTokens: 600, CacheCreationTokens: 0,
		CreatedAt: now,
	}))

	since, until := now.Add(-time.Hour), now.Add(time.Hour)
	depts, err := usageRepo.AggregateByTenants(context.Background(), []uint64{100}, since, until)
	require.NoError(t, err)
	require.Len(t, depts, 1)
	assert.Equal(t, int64(1400), depts[0].CacheReadTokens)
	assert.Equal(t, int64(100), depts[0].CacheCreationTokens)
	assert.InDelta(t, 0.7, depts[0].CacheHitRate, 1e-6)

	cr, cc, err := usageRepo.(*llmUsageRepository).AggregateCacheByTenant(context.Background(), 100, since, until)
	require.NoError(t, err)
	assert.Equal(t, int64(1400), cr)
	assert.Equal(t, int64(100), cc)

	opsRepo := NewOpsRepository(db)
	ov, err := opsRepo.Overview(context.Background(), []uint64{100}, since, until)
	require.NoError(t, err)
	assert.Equal(t, int64(1400), ov.CacheReadTokens)
	assert.Equal(t, int64(100), ov.CacheCreationTokens)
	assert.InDelta(t, 0.7, ov.CacheHitRate, 1e-6)

	models, err := opsRepo.Models(context.Background(), []uint64{100}, since, until)
	require.NoError(t, err)
	require.Len(t, models, 1)
	assert.Equal(t, int64(1400), models[0].CacheReadTokens)
	assert.Equal(t, int64(100), models[0].CacheCreationTokens)
	assert.InDelta(t, 0.7, models[0].CacheHitRate, 1e-6)

	users, err := opsRepo.Users(context.Background(), []uint64{100}, since, until, 10, "tokens", "", 0)
	require.NoError(t, err)
	require.Len(t, users, 1)
	assert.Equal(t, int64(1400), users[0].CacheReadTokens)
	assert.Equal(t, int64(100), users[0].CacheCreationTokens)
	assert.InDelta(t, 0.7, users[0].CacheHitRate, 1e-6)
}
