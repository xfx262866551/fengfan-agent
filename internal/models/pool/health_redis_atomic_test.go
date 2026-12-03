package pool

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRecordFailureIsAtomic verifies concurrent RecordFailure + RecordSuccess leaves
// no ghost cooldown without failures count (#8).
func TestRecordFailureIsAtomic(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	store := NewRedisHealth(rdb, "pool:atomic")
	ctx := context.Background()

	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			store.RecordFailure(ctx, "m1", OutcomeRateLimited, "429", 2, 30*time.Second)
		}()
		go func() {
			defer wg.Done()
			store.RecordSuccess(ctx, "m1")
		}()
	}
	wg.Wait()

	// Final deterministic RecordSuccess must leave clean non-cooling state.
	store.RecordSuccess(ctx, "m1")
	snap := store.Snapshot(ctx, []string{"m1"})
	assert.False(t, snap["m1"].Cooling)
	assert.Equal(t, 0, snap["m1"].ConsecutiveFailures)

	// Two failures via Lua must atomically set both failures=2 and Cooling=true.
	store.RecordFailure(ctx, "m1", OutcomeRateLimited, "429", 2, 30*time.Second)
	h := store.RecordFailure(ctx, "m1", OutcomeRateLimited, "429", 2, 30*time.Second)
	assert.Equal(t, 2, h.ConsecutiveFailures)
	assert.True(t, h.Cooling)
}

// TestFallbackSyncOnRedisRecovery verifies failures recorded while Redis is down are pushed
// to Redis once connectivity returns (#8).
func TestFallbackSyncOnRedisRecovery(t *testing.T) {
	mr := miniredis.RunT(t)
	addr := mr.Addr()
	rdbA := redis.NewClient(&redis.Options{Addr: addr})
	rdbB := redis.NewClient(&redis.Options{Addr: addr})
	t.Cleanup(func() {
		_ = rdbA.Close()
		_ = rdbB.Close()
	})

	replicaA := NewRedisHealth(rdbA, "pool:recover")
	replicaB := NewRedisHealth(rdbB, "pool:recover")
	ctx := context.Background()

	// Simulate Redis outage.
	mr.Close()
	replicaA.RecordFailure(ctx, "m1", OutcomeRateLimited, "429-offline", 1, 60*time.Second)
	snapOffline := replicaA.Snapshot(ctx, []string{"m1"})
	assert.True(t, snapOffline["m1"].Cooling, "fallback must keep member cooling during Redis outage")

	// Restart Redis on the exact same address.
	mr2 := miniredis.NewMiniRedis()
	require.NoError(t, mr2.StartAddr(addr))
	t.Cleanup(mr2.Close)

	// Snapshot on replicaA pushes dirty offline failure to recovered Redis.
	snapAfter := replicaA.Snapshot(ctx, []string{"m1"})
	assert.True(t, snapAfter["m1"].Cooling)
	assert.Equal(t, 1, snapAfter["m1"].ConsecutiveFailures)

	// ReplicaB now observes the synced cooldown in Redis!
	snapB := replicaB.Snapshot(ctx, []string{"m1"})
	assert.True(t, snapB["m1"].Cooling, "recovered Redis must share synced offline failure with other replicas")
	assert.Equal(t, "429-offline", snapB["m1"].LastError)
}
