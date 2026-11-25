package ratelimit

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLimiterLocalAllowWithRetryAndConcurrency(t *testing.T) {
	lim := New(nil, "test:rl:", 2*time.Second, "inst-1")
	stopCh := make(chan struct{})
	defer close(stopCh)
	go lim.StartCleanup(stopCh)

	ctx := context.Background()
	const maxReq = 5
	var allowed atomic.Int32
	var rejected atomic.Int32

	var wg sync.WaitGroup
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, retryAfter := lim.AllowWithRetry(ctx, "127.0.0.1", maxReq)
			if ok {
				allowed.Add(1)
				if retryAfter != 0 {
					t.Errorf("expected retryAfter=0 when allowed, got %v", retryAfter)
				}
			} else {
				rejected.Add(1)
				if retryAfter < time.Second {
					t.Errorf("expected retryAfter >= 1s when rejected, got %v", retryAfter)
				}
			}
		}()
	}
	wg.Wait()

	if allowed.Load() != maxReq {
		t.Fatalf("allowed=%d, want %d", allowed.Load(), maxReq)
	}
	if rejected.Load() != 24-maxReq {
		t.Fatalf("rejected=%d, want %d", rejected.Load(), 24-maxReq)
	}

	// Verify window resets cleanly after expiration.
	time.Sleep(2100 * time.Millisecond)
	ok, _ := lim.AllowWithRetry(ctx, "127.0.0.1", maxReq)
	if !ok {
		t.Fatal("expected request to be allowed after sliding window elapsed")
	}
}

func TestLimiterLocalCleanupRaceAndCardinalityCap(t *testing.T) {
	lim := New(nil, "test:rl:cap:", 30*time.Millisecond, "inst-cap")
	lim.local.maxEntries = 100

	stopCh := make(chan struct{})
	defer close(stopCh)

	// Hammer concurrent requests and cleanup sweeps under -race
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(gid int) {
			defer wg.Done()
			for i := 0; i < 60; i++ {
				key := "k-" + string(rune('a'+(i%26))) + "-" + string(rune('0'+(gid%10))) + "-" + string(rune('0'+(i%7)))
				lim.AllowWithRetry(context.Background(), key, 3)
				if i%15 == 0 {
					lim.local.evictForCapacityLocked(30 * time.Millisecond)
				}
			}
		}(g)
	}
	wg.Wait()

	if cnt := lim.local.entryCount.Load(); cnt > 100 {
		t.Fatalf("entryCount=%d exceeded maxEntries=100", cnt)
	}
}
