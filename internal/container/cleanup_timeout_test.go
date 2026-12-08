package container

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCleanupSkipsHangingHookAfterTimeout verifies #20: a single hanging cleanup hook
// times out after hookTimeout without preventing remaining cleanup hooks from executing.
func TestCleanupSkipsHangingHookAfterTimeout(t *testing.T) {
	c := &ResourceCleaner{
		cleanups:    make([]cleanupEntry, 0),
		hookTimeout: 40 * time.Millisecond,
	}
	var ranAfterHang bool
	unblock := make(chan struct{})
	defer close(unblock)

	// LIFO order: hanging hook runs first, tail hook runs second.
	c.RegisterWithName("tail", func() error {
		ranAfterHang = true
		return nil
	})
	c.RegisterWithName("hanging", func() error {
		<-unblock
		return nil
	})

	errs := c.Cleanup(context.Background())
	require.Len(t, errs, 1)
	assert.Contains(t, errs[0].Error(), "timed out")
	assert.True(t, ranAfterHang, "remaining cleanup hook must still execute after a hanging hook times out")
}

// TestCleanupRespectsTotalDeadlineBudget verifies GO-BIZ-8: when multiple hooks hang
// under an outer shutdown deadline, Cleanup bounds each hook by the remaining deadline
// (down to minHookTimeout) instead of burning N * hookTimeout serially, while still
// running critical tail hooks.
func TestCleanupRespectsTotalDeadlineBudget(t *testing.T) {
	c := &ResourceCleaner{
		cleanups:       make([]cleanupEntry, 0),
		hookTimeout:    5 * time.Second,
		minHookTimeout: 25 * time.Millisecond,
	}
	unblock := make(chan struct{})
	defer close(unblock)

	var tailRan bool
	c.RegisterWithName("Database", func() error {
		tailRan = true
		return nil
	})
	c.RegisterWithName("hang-2", func() error { <-unblock; return nil })
	c.RegisterWithName("hang-1", func() error { <-unblock; return nil })

	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()

	start := time.Now()
	errs := c.Cleanup(ctx)
	elapsed := time.Since(start)

	require.Len(t, errs, 2)
	assert.True(t, tailRan, "critical tail hook must still run after budget-bounded timeouts")
	assert.Less(t, elapsed, 600*time.Millisecond, "cleanup must respect outer deadline budget instead of burning N * 5s")
}

// TestOrderProductionCleanupsFlushesUsageBeforeBudgetAndStores verifies GO-BIZ-8:
// PoolUsageRecorder always flushes BEFORE BudgetQuotaService closes, and both close
// BEFORE Redis and Database even though PoolUsageRecorder is constructed earlier in DI.
func TestOrderProductionCleanupsFlushesUsageBeforeBudgetAndStores(t *testing.T) {
	cleaner := NewResourceCleaner()
	var order []string
	record := func(name string) {
		cleaner.RegisterWithName(name, func() error {
			order = append(order, name)
			return nil
		})
	}
	// Mimic real container.go registration order (PoolUsageRecorder early, BudgetQuotaService late).
	record("Database")
	record("Redis")
	record("PoolUsageRecorder")
	record("BackgroundScheduler")
	record("BudgetQuotaService")
	record("AsynqServers")
	record("SyncTaskExecutor")

	orderProductionCleanups(cleaner)
	errs := cleaner.Cleanup(context.Background())
	require.Empty(t, errs)

	idx := make(map[string]int, len(order))
	for i, name := range order {
		idx[name] = i
	}
	assert.Less(t, idx["SyncTaskExecutor"], idx["BackgroundScheduler"])
	assert.Less(t, idx["AsynqServers"], idx["BackgroundScheduler"])
	assert.Less(t, idx["BackgroundScheduler"], idx["PoolUsageRecorder"])
	assert.Less(t, idx["PoolUsageRecorder"], idx["BudgetQuotaService"], "PoolUsageRecorder must flush before BudgetQuotaService closes")
	assert.Less(t, idx["BudgetQuotaService"], idx["Redis"], "BudgetQuotaService must drain Redis releases before Redis closes")
	assert.Less(t, idx["Redis"], idx["Database"], "Redis must close before Database")
}

// TestCleanupEarlyCanceledDeadlineAndPanicRecovery verifies that an early-canceled
// deadline context uses minHookTimeout (not full remaining deadline) and a panicking
// hook is recovered without aborting remaining tail hooks.
func TestCleanupEarlyCanceledDeadlineAndPanicRecovery(t *testing.T) {
	c := &ResourceCleaner{
		cleanups:       make([]cleanupEntry, 0),
		hookTimeout:    5 * time.Second,
		minHookTimeout: 25 * time.Millisecond,
	}
	unblock := make(chan struct{})
	defer close(unblock)

	var tailRan bool
	c.RegisterWithName("tail", func() error {
		tailRan = true
		return nil
	})
	c.RegisterWithName("panicker", func() error {
		panic("boom")
	})
	c.RegisterWithName("hanging", func() error {
		<-unblock
		return nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	cancel()

	start := time.Now()
	errs := c.Cleanup(ctx)
	elapsed := time.Since(start)

	require.Len(t, errs, 2)
	assert.Contains(t, errs[0].Error(), "timed out")
	assert.Contains(t, errs[1].Error(), "panicked")
	assert.True(t, tailRan, "tail hook must still run after timeout and panic")
	assert.Less(t, elapsed, 400*time.Millisecond, "early-canceled deadline ctx must use minHookTimeout floor")
}
