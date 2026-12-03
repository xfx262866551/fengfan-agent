package types

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestBudgetEnumsAndStrictnessBoundaries covers #23 boundary checks on budget types.
func TestBudgetEnumsAndStrictnessBoundaries(t *testing.T) {
	assert.True(t, BudgetScopeCompany.IsValid())
	assert.True(t, BudgetScopeDepartment.IsValid())
	assert.True(t, BudgetScopeUser.IsValid())
	assert.False(t, BudgetScopeType("").IsValid())
	assert.False(t, BudgetScopeType("org").IsValid())

	assert.True(t, BudgetActionWarnOnly.IsValid())
	assert.True(t, BudgetActionDowngradePool.IsValid())
	assert.True(t, BudgetActionBlock.IsValid())
	assert.False(t, BudgetOverLimitAction("").IsValid())
	assert.False(t, BudgetOverLimitAction("throttle").IsValid())

	assert.Greater(t, EffectiveBudgetActionStrictness(BudgetActionBlock), EffectiveBudgetActionStrictness(BudgetActionDowngradePool))
	assert.Greater(t, EffectiveBudgetActionStrictness(BudgetActionDowngradePool), EffectiveBudgetActionStrictness(BudgetActionWarnOnly))
	assert.Greater(t, EffectiveBudgetActionStrictness(BudgetActionWarnOnly), EffectiveBudgetActionStrictness(BudgetOverLimitAction("unknown")))
}

// TestCallerAndTenantFromNilContext covers #23 nil-context safety.
func TestCallerAndTenantFromNilContext(t *testing.T) {
	var nilCtx context.Context
	caller := CallerFromContext(nilCtx)
	assert.Zero(t, caller.TenantID)
	assert.Empty(t, caller.UserID)
	assert.Empty(t, caller.Role)

	tid, ok := TenantIDFromContext(nilCtx)
	assert.False(t, ok)
	assert.Zero(t, tid)

	// Valid context round-trip.
	ctx := WithCaller(context.Background(), Caller{TenantID: 11, UserID: "u-lisi", Role: TenantRoleViewer})
	got := CallerFromContext(ctx)
	assert.Equal(t, uint64(11), got.TenantID)
	assert.Equal(t, "u-lisi", got.UserID)
	assert.Equal(t, TenantRoleViewer, got.Role)
}

// TestTokenUsageAccumulateAndPromptCache covers #23 TokenUsage boundary cases.
func TestTokenUsageAccumulateAndPromptCache(t *testing.T) {
	// Nil receiver must not panic.
	var nilUsage *TokenUsage
	assert.NotPanics(t, func() {
		nilUsage.Accumulate(TokenUsage{PromptTokens: 100, CompletionTokens: 50, TotalTokens: 150})
		nilUsage.SetPromptCacheUsage(10, 5, 85, true)
		nilUsage.MarkPromptCacheUnsupported()
	})

	u := &TokenUsage{}
	u.Accumulate(TokenUsage{
		PromptTokens: 1000, CompletionTokens: 200, TotalTokens: 1200,
		CacheReadTokens: 600, CacheWriteTokens: 100, CacheMissTokens: 300,
		CachedTokens: 600, CacheReported: true, CacheStatus: PromptCacheStatusHit,
	})
	u.Accumulate(TokenUsage{
		PromptTokens: 500, CompletionTokens: 100, TotalTokens: 600,
		CacheReadTokens: 200, CacheWriteTokens: 0, CacheMissTokens: 300,
		CachedTokens: 200, CacheReported: true, CacheStatus: PromptCacheStatusHit,
	})
	assert.Equal(t, 1500, u.PromptTokens)
	assert.Equal(t, 300, u.CompletionTokens)
	assert.Equal(t, 1800, u.TotalTokens)
	assert.Equal(t, 800, u.CacheReadTokens)
	assert.Equal(t, 100, u.CacheWriteTokens)
	assert.Equal(t, 600, u.CacheMissTokens)
	assert.True(t, u.CacheReported)

	// Negative cache metrics are clamped to 0 in SetPromptCacheUsage.
	u2 := &TokenUsage{}
	u2.SetPromptCacheUsage(-5, -1, -2, true)
	assert.Equal(t, 0, u2.CacheReadTokens)
	assert.Equal(t, 0, u2.CacheWriteTokens)
	assert.Equal(t, 0, u2.CacheMissTokens)
	assert.True(t, u2.CacheReported)
}
