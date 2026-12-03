package pool

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stressStreamChat struct {
	id         string
	blockStart time.Duration
	chunkGap   time.Duration
	failErr    error
	calls      atomic.Int32
}

func (s *stressStreamChat) Chat(ctx context.Context, _ []chat.Message, _ *chat.ChatOptions) (*types.ChatResponse, error) {
	s.calls.Add(1)
	if s.blockStart > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(s.blockStart):
		}
	}
	if s.failErr != nil {
		return nil, s.failErr
	}
	return &types.ChatResponse{Content: "ok-" + s.id}, nil
}

func (s *stressStreamChat) ChatStream(ctx context.Context, _ []chat.Message, _ *chat.ChatOptions) (<-chan types.StreamResponse, error) {
	s.calls.Add(1)
	if s.blockStart > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(s.blockStart):
		}
	}
	if s.failErr != nil {
		return nil, s.failErr
	}
	ch := make(chan types.StreamResponse, 3)
	go func() {
		defer close(ch)
		chunks := []types.StreamResponse{
			{ResponseType: types.ResponseTypeAnswer, Content: "A"},
			{ResponseType: types.ResponseTypeAnswer, Content: "B"},
			{ResponseType: types.ResponseTypeAnswer, Content: "C", Done: true},
		}
		for _, c := range chunks {
			if s.chunkGap > 0 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(s.chunkGap):
				}
			}
			select {
			case <-ctx.Done():
				return
			case ch <- c:
			}
		}
	}()
	return ch, nil
}

func (s *stressStreamChat) GetModelName() string { return s.id }
func (s *stressStreamChat) GetModelID() string   { return s.id }

// TestFailoverChainRespectsTimeout verifies #9: fallback FailoverTimeout caps hung chains
// while committed multi-chunk streams with context.Background() complete every chunk cleanly.
func TestFailoverChainRespectsTimeout(t *testing.T) {
	t.Run("hung failover chain terminates at FailoverTimeout", func(t *testing.T) {
		m1 := &stressStreamChat{id: "m1", blockStart: 500 * time.Millisecond}
		m2 := &stressStreamChat{id: "m2", blockStart: 500 * time.Millisecond}
		sched := NewScheduler(Config{
			FailoverTimeout: 60 * time.Millisecond,
			Members: []Member{
				{ID: "m1", Name: "M1", Priority: 10, Weight: 100},
				{ID: "m2", Name: "M2", Priority: 5, Weight: 100},
			},
		})
		fc, err := NewFailoverChat(sched, []chat.Chat{m1, m2}, nil)
		require.NoError(t, err)

		started := time.Now()
		_, err = fc.ChatStream(context.Background(), nil, nil)
		require.Error(t, err)
		assert.ErrorIs(t, err, context.DeadlineExceeded)
		assert.Less(t, time.Since(started), 350*time.Millisecond)
	})

	t.Run("committed multi-chunk stream is not cancelled when ChatStream returns", func(t *testing.T) {
		m1 := &stressStreamChat{id: "m1", chunkGap: 15 * time.Millisecond}
		sched := NewScheduler(Config{
			FailoverTimeout: 2 * time.Second,
			Members:         []Member{{ID: "m1", Name: "M1", Priority: 10, Weight: 100}},
		})
		fc, err := NewFailoverChat(sched, []chat.Chat{m1}, nil)
		require.NoError(t, err)

		ch, err := fc.ChatStream(context.Background(), nil, nil)
		require.NoError(t, err)
		var out string
		for ev := range ch {
			out += ev.Content
		}
		assert.Equal(t, "ABC", out, "relayStream must forward all chunks after ChatStream returns")
	})
}

// TestTenantGateAllowsNormalRate verifies normal low-rate requests pass (#10).
func TestTenantGateAllowsNormalRate(t *testing.T) {
	gate := NewTenantGate(100, 10)
	for i := 0; i < 10; i++ {
		assert.True(t, gate.Allow(11))
	}
}

// TestTenantGateBlocksBurst verifies burst overflow returns false / ErrTenantRateLimited (#10).
func TestTenantGateBlocksBurst(t *testing.T) {
	now := time.Now()
	gate := NewTenantGate(1, 2)
	gate.now = func() time.Time { return now }

	m1 := &stressStreamChat{id: "m1"}
	sched := NewScheduler(Config{
		Members: []Member{{ID: "m1", Name: "M1", Priority: 10, Weight: 100}},
	})
	fc, err := NewFailoverChat(sched, []chat.Chat{m1}, nil)
	require.NoError(t, err)
	fc.WithTenantGate(gate)

	ctx := types.WithCaller(context.Background(), types.Caller{TenantID: 11, UserID: "u1"})
	_, err = fc.Chat(ctx, nil, nil)
	require.NoError(t, err)
	_, err = fc.Chat(ctx, nil, nil)
	require.NoError(t, err)

	_, err = fc.Chat(ctx, nil, nil)
	assert.ErrorIs(t, err, ErrTenantRateLimited)
}

// TestTenantGateIsolatesTenants verifies tenant A hitting its cap does not block tenant B (#10).
func TestTenantGateIsolatesTenants(t *testing.T) {
	now := time.Now()
	gate := NewTenantGate(1, 2)
	gate.now = func() time.Time { return now }

	assert.True(t, gate.Allow(11))
	assert.True(t, gate.Allow(11))
	assert.False(t, gate.Allow(11), "tenant 11 should be limited after burst=2")

	assert.True(t, gate.Allow(12), "tenant 12 must have an independent bucket")
	assert.True(t, gate.Allow(12))
}

// TestModelPoolConcurrentStress covers #22:
// 1. 200 concurrent ChatStream across 4 members where first 2 return 429;
// 2. 200 concurrent ChatStream when all members cooling (singleflight 1 probe);
// 3. 100 concurrent alternating RecordSuccess/RecordFailure health consistency.
func TestModelPoolConcurrentStress(t *testing.T) {
	t.Run("200_concurrent_chatstream_with_2_of_4_rate_limited", func(t *testing.T) {
		health := NewMemoryHealth()
		m1 := &stressStreamChat{id: "m1", failErr: errors.New("429 too many requests")}
		m2 := &stressStreamChat{id: "m2", failErr: errors.New("429 too many requests")}
		m3 := &stressStreamChat{id: "m3"}
		m4 := &stressStreamChat{id: "m4"}

		sched := NewScheduler(Config{
			PoolID:           "pool-stress-200",
			Health:           health,
			FailureThreshold: 1,
			CooldownSeconds:  60,
			Members: []Member{
				{ID: "m1", Name: "M1", Priority: 20, Weight: 100},
				{ID: "m2", Name: "M2", Priority: 20, Weight: 100},
				{ID: "m3", Name: "M3", Priority: 10, Weight: 100},
				{ID: "m4", Name: "M4", Priority: 10, Weight: 100},
			},
		})
		fc, err := NewFailoverChat(sched, []chat.Chat{m1, m2, m3, m4}, nil)
		require.NoError(t, err)

		const N = 200
		var wg sync.WaitGroup
		var succeeded atomic.Int32
		start := make(chan struct{})
		for i := 0; i < N; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				ch, callErr := fc.ChatStream(context.Background(), nil, nil)
				if callErr != nil {
					return
				}
				var got string
				for ev := range ch {
					got += ev.Content
				}
				if got == "ABC" {
					succeeded.Add(1)
				}
			}()
		}
		close(start)
		wg.Wait()
		assert.Equal(t, int32(N), succeeded.Load(), "all 200 streams must failover cleanly to healthy members")
	})

	t.Run("200_concurrent_all_cooling_singleflight", func(t *testing.T) {
		health := NewMemoryHealth()
		m1 := &probeTestChat{id: "m1", probeDelay: 40 * time.Millisecond}
		m2 := &probeTestChat{id: "m2", probeDelay: 40 * time.Millisecond}
		m1.shouldFail.Store(true)
		m2.shouldFail.Store(true)

		sched := NewScheduler(Config{
			PoolID:           "pool-stress-sf-200",
			Health:           health,
			FailureThreshold: 1,
			CooldownSeconds:  60,
			Members: []Member{
				{ID: "m1", Name: "M1", Priority: 10, Weight: 100},
				{ID: "m2", Name: "M2", Priority: 10, Weight: 100},
			},
		})
		sched.RecordFailure(context.Background(), "m1", OutcomeRateLimited, "429")
		sched.RecordFailure(context.Background(), "m2", OutcomeRateLimited, "429")

		fc, err := NewFailoverChat(sched, []chat.Chat{m1, m2}, nil)
		require.NoError(t, err)

		const N = 200
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := 0; i < N; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, _ = fc.ChatStream(context.Background(), nil, nil)
			}()
		}
		close(start)
		wg.Wait()
		assert.Equal(t, int32(1), m1.calls.Load()+m2.calls.Load())
	})

	t.Run("100_concurrent_alternating_health_consistency", func(t *testing.T) {
		health := NewMemoryHealth()
		ctx := context.Background()
		var wg sync.WaitGroup
		for i := 0; i < 100; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				if idx%2 == 0 {
					health.RecordFailure(ctx, "m1", OutcomeRateLimited, "429", 2, 30*time.Second)
				} else {
					health.RecordSuccess(ctx, "m1")
				}
				_ = health.Snapshot(ctx, []string{"m1"})
			}(i)
		}
		wg.Wait()
		health.RecordSuccess(ctx, "m1")
		snap := health.Snapshot(ctx, []string{"m1"})
		assert.False(t, snap["m1"].Cooling)
		assert.Equal(t, 0, snap["m1"].ConsecutiveFailures)
	})
}
