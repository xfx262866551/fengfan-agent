package common

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestTTLLRU_HitExpirationAndEviction(t *testing.T) {
	t.Parallel()

	now := time.Unix(1_700_000_000, 0)
	var mu sync.Mutex
	cache := NewTTLLRU[int](2, 10*time.Second)
	cache.now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}

	var calls atomic.Int32
	val, hit, err := cache.GetOrLoad(context.Background(), "k1", func(context.Context) (int, error) {
		calls.Add(1)
		return 101, nil
	})
	require.NoError(t, err)
	require.False(t, hit)
	require.Equal(t, 101, val)

	// Immediate hit triggers 0 loader calls.
	val, hit, err = cache.GetOrLoad(context.Background(), "k1", func(context.Context) (int, error) {
		calls.Add(1)
		return 999, nil
	})
	require.NoError(t, err)
	require.True(t, hit)
	require.Equal(t, 101, val)
	require.EqualValues(t, 1, calls.Load())

	// Failed loads must never be cached.
	_, hit, err = cache.GetOrLoad(context.Background(), "k-err", func(context.Context) (int, error) {
		return 0, errors.New("boom")
	})
	require.Error(t, err)
	require.False(t, hit)
	_, ok := cache.Get("k-err")
	require.False(t, ok)

	// Insert k2 and k3 -> evicts k1 (capacity=2), keeping k2/k3.
	cache.Set("k2", 202)
	_, ok = cache.Get("k1") // refresh k1 as MRU so k2 is LRU
	require.True(t, ok)
	cache.Set("k3", 303)
	require.Equal(t, 2, cache.Len())
	_, ok = cache.Get("k2")
	require.False(t, ok, "LRU entry k2 should be evicted")
	v1, ok := cache.Get("k1")
	require.True(t, ok)
	require.Equal(t, 101, v1)

	// Advance clock past TTL -> expires cleanly.
	mu.Lock()
	now = now.Add(11 * time.Second)
	mu.Unlock()
	_, ok = cache.Get("k1")
	require.False(t, ok)
}

func TestTTLLRU_ConcurrentSingleflight(t *testing.T) {
	t.Parallel()

	cache := NewTTLLRU[string](64, time.Minute)
	var loads atomic.Int32
	var wg sync.WaitGroup
	const workers = 32
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			val, _, err := cache.GetOrLoad(context.Background(), "shared-key",
				func(context.Context) (string, error) {
					loads.Add(1)
					time.Sleep(25 * time.Millisecond)
					return "computed-value", nil
				})
			require.NoError(t, err)
			require.Equal(t, "computed-value", val, fmt.Sprintf("worker %d", idx))
		}(i)
	}
	wg.Wait()
	require.EqualValues(t, 1, loads.Load(), "concurrent callers for same key must deduplicate into one loader call")
}

// TestTTLLRU_PanicDoesNotDeadlockWaiters pins the panic guard: a loader that
// panics must not pin the inflight slot forever. The leader gets the panic
// converted into an error, waiters sharing the key get the same error instead
// of blocking on a channel that is never closed, and nothing is cached.
func TestTTLLRU_PanicDoesNotDeadlockWaiters(t *testing.T) {
	t.Parallel()

	cache := NewTTLLRU[string](64, time.Minute)
	entered := make(chan struct{})
	release := make(chan struct{})

	leaderDone := make(chan error, 1)
	go func() {
		_, _, err := cache.GetOrLoad(context.Background(), "panic-key",
			func(context.Context) (string, error) {
				close(entered)
				<-release
				panic("loader exploded")
			})
		leaderDone <- err
	}()

	<-entered
	waiterDone := make(chan error, 1)
	go func() {
		_, _, err := cache.GetOrLoad(context.Background(), "panic-key",
			func(context.Context) (string, error) {
				return "never-run", nil
			})
		waiterDone <- err
	}()

	// Give the waiter time to park on the inflight call before the panic.
	time.Sleep(50 * time.Millisecond)
	close(release)

	select {
	case err := <-leaderDone:
		require.ErrorContains(t, err, "loader panicked")
	case <-time.After(5 * time.Second):
		t.Fatal("leader did not return after loader panic")
	}
	select {
	case err := <-waiterDone:
		require.ErrorContains(t, err, "loader panicked")
	case <-time.After(5 * time.Second):
		t.Fatal("waiter deadlocked on panicked loader")
	}

	// Panic must not poison the key: a later load runs and is cached.
	val, _, err := cache.GetOrLoad(context.Background(), "panic-key",
		func(context.Context) (string, error) { return "recovered", nil })
	require.NoError(t, err)
	require.Equal(t, "recovered", val)
}

// TestTTLLRU_LeaderCancelDoesNotPoisonWaiters pins the cancel-isolation
// contract: the leader's context being cancelled mid-load must not abort the
// shared load or the waiters riding on it.
func TestTTLLRU_LeaderCancelDoesNotPoisonWaiters(t *testing.T) {
	t.Parallel()

	cache := NewTTLLRU[string](64, time.Minute)
	entered := make(chan struct{})
	release := make(chan struct{})
	loaderCtxCancelled := make(chan struct{})

	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	var sawCancel atomic.Bool
	leaderDone := make(chan error, 1)
	go func() {
		_, _, err := cache.GetOrLoad(leaderCtx, "iso-key", func(loadCtx context.Context) (string, error) {
			close(entered)
			<-release
			// The loader runs on a WithoutCancel context, so its own ctx.Err()
			// must stay nil even though the caller's context was cancelled.
			sawCancel.Store(loadCtx.Err() != nil)
			close(loaderCtxCancelled)
			return "loaded-anyway", nil
		})
		leaderDone <- err
	}()

	<-entered
	waiterDone := make(chan error, 1)
	go func() {
		val, shared, err := cache.GetOrLoad(context.Background(), "iso-key",
			func(context.Context) (string, error) { return "never-run", nil })
		require.True(t, shared, "waiter must share the leader's flight")
		require.NoError(t, err)
		require.Equal(t, "loaded-anyway", val)
		waiterDone <- nil
	}()

	time.Sleep(50 * time.Millisecond)
	cancelLeader() // leader's request goes away mid-load
	close(release)

	require.NoError(t, <-leaderDone)
	require.NoError(t, <-waiterDone)
	require.False(t, sawCancel.Load(), "leader cancellation must not reach the loader context")

	// The completed load lands in the cache for later callers.
	val, hit, err := cache.GetOrLoad(context.Background(), "iso-key",
		func(context.Context) (string, error) { return "second-load", nil })
	require.NoError(t, err)
	require.True(t, hit)
	require.Equal(t, "loaded-anyway", val)
}

// TestTTLLRU_WaiterContextIndependentExit pins the waiter half: a waiter whose
// own context is cancelled must return promptly with ctx.Err() while the
// leader keeps loading for everyone else.
func TestTTLLRU_WaiterContextIndependentExit(t *testing.T) {
	t.Parallel()

	cache := NewTTLLRU[string](64, time.Minute)
	entered := make(chan struct{})
	release := make(chan struct{})

	leaderDone := make(chan error, 1)
	go func() {
		_, _, err := cache.GetOrLoad(context.Background(), "waiter-ctx-key",
			func(context.Context) (string, error) {
				close(entered)
				<-release
				return "slow-value", nil
			})
		leaderDone <- err
	}()

	<-entered
	waiterCtx, cancelWaiter := context.WithCancel(context.Background())
	waiterDone := make(chan error, 1)
	go func() {
		_, _, err := cache.GetOrLoad(waiterCtx, "waiter-ctx-key",
			func(context.Context) (string, error) { return "never-run", nil })
		waiterDone <- err
	}()

	// Wait until the waiter is parked on the inflight call, then cancel it.
	time.Sleep(50 * time.Millisecond)
	cancelWaiter()

	select {
	case err := <-waiterDone:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(5 * time.Second):
		t.Fatal("waiter must exit on its own context cancellation")
	}

	// The leader keeps loading and the value still lands in the cache.
	close(release)
	require.NoError(t, <-leaderDone)
	val, hit, err := cache.GetOrLoad(context.Background(), "waiter-ctx-key",
		func(context.Context) (string, error) { return "second-load", nil })
	require.NoError(t, err)
	require.True(t, hit)
	require.Equal(t, "slow-value", val)
}

func TestTTLLRU_CanceledContextSkipsNewLoad(t *testing.T) {
	t.Parallel()

	cache := NewTTLLRU[string](64, time.Minute)
	var loads atomic.Int32

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	// Cache miss with already-canceled ctx fails fast without invoking loader.
	_, hit, err := cache.GetOrLoad(canceledCtx, "miss-key", func(context.Context) (string, error) {
		loads.Add(1)
		return "should-not-run", nil
	})
	require.ErrorIs(t, err, context.Canceled)
	require.False(t, hit)
	require.EqualValues(t, 0, loads.Load())

	// Cached entry is still returned cleanly even if the caller passes a canceled ctx.
	cache.Set("cached-key", "cached-value")
	val, hit, err := cache.GetOrLoad(canceledCtx, "cached-key", func(context.Context) (string, error) {
		loads.Add(1)
		return "should-not-run", nil
	})
	require.NoError(t, err)
	require.True(t, hit)
	require.Equal(t, "cached-value", val)
	require.EqualValues(t, 0, loads.Load())
}
