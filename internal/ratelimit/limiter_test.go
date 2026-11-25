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
