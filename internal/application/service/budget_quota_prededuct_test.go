package service

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBlockPolicyPredeductPreventsOvershoot verifies #6:
// 50 concurrent Evaluate calls against a 100K-token block quota with est=4000
// allow at most 25 requests (100K <= 110K), block the rest without leaking quota,
// and RecordUsageDelta releases the in-flight reservation cleanly.
func TestBlockPolicyPredeductPreventsOvershoot(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	svc, _, _, _, _ := newTestBudgetQuotaSvc()
	svc.SetRedisClient(rdb)
	ctx := context.Background()
	deptCaller := types.Caller{TenantID: 11, UserID: "zhangsan"}
	lisiCaller := types.Caller{TenantID: 11, UserID: "lisi"}

	_, err := svc.Create(ctx, deptCaller, BudgetQuotaCreateInput{
		ScopeType: "department", DepartmentTenantID: 11,
		MonthlyTokenLimit: 100_000, OverLimitAction: "block",
	})
	require.NoError(t, err)

	const N = 50
	var wg sync.WaitGroup
	var allowed atomic.Int32
	var blocked atomic.Int32
	start := make(chan struct{})
	for i := 0; i < N; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			dec, evalErr := svc.Evaluate(ctx, lisiCaller)
			if evalErr != nil {
				return
			}
			if dec.Blocked {
				blocked.Add(1)
			} else {
				allowed.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()

	assert.Equal(t, int32(25), allowed.Load(), "100K / 4K = 25 requests allowed")
	assert.Equal(t, int32(25), blocked.Load(), "remaining 25 concurrent requests must be blocked")

	// Rejected calls must not have incremented inflight beyond 100K.
	monthKey, _, _ := monthWindowFor(svc.now())
	k := budgetInflightKey(1, monthKey, types.BudgetScopeDepartment, "11")
	val, err := rdb.Get(ctx, k).Int64()
	require.NoError(t, err)
	assert.Equal(t, int64(100_000), val)

	// Settling one completed usage releases 4000 in-flight tokens.
	svc.RecordUsageDelta(&types.LLMUsage{
		TenantID: 11, UserID: "lisi", InputTokens: 500, OutputTokens: 500, CreatedAt: svc.now(),
	})
	require.Eventually(t, func() bool {
		cur, gErr := rdb.Get(ctx, k).Int64()
		return gErr == nil && cur == 96_000
	}, time.Second, 15*time.Millisecond)
}

// TestBlockPolicyFallsBackOnRedisFailure verifies #6 fail-open when Redis is unavailable.
func TestBlockPolicyFallsBackOnRedisFailure(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	svc, _, _, _, _ := newTestBudgetQuotaSvc()
	svc.SetRedisClient(rdb)
	ctx := context.Background()
	deptCaller := types.Caller{TenantID: 11, UserID: "zhangsan"}
	lisiCaller := types.Caller{TenantID: 11, UserID: "lisi"}

	_, err := svc.Create(ctx, deptCaller, BudgetQuotaCreateInput{
		ScopeType: "department", DepartmentTenantID: 11,
		MonthlyTokenLimit: 100_000, OverLimitAction: "block",
	})
	require.NoError(t, err)

	mr.Close() // Redis down -> fail-open to cache (0 used < 100K -> allow)
	dec, err := svc.Evaluate(ctx, lisiCaller)
	require.NoError(t, err)
	assert.False(t, dec.Blocked)
}
