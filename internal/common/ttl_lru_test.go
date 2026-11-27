package common

import (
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
	val, hit, err := cache.GetOrLoad("k1", func() (int, error) {
		calls.Add(1)
		return 101, nil
	})
	require.NoError(t, err)
	require.False(t, hit)
	require.Equal(t, 101, val)

	// Immediate hit triggers 0 loader calls.
	val, hit, err = cache.GetOrLoad("k1", func() (int, error) {
		calls.Add(1)
		return 999, nil
	})
	require.NoError(t, err)
	require.True(t, hit)
	require.Equal(t, 101, val)
	require.EqualValues(t, 1, calls.Load())

	// Failed loads must never be cached.
	_, hit, err = cache.GetOrLoad("k-err", func() (int, error) {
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
			val, _, err := cache.GetOrLoad("shared-key", func() (string, error) {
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
