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

type probeTestChat struct {
	id          string
	calls       atomic.Int32
	shouldFail  atomic.Bool
	probeDelay  time.Duration
	probeStart  chan struct{}
	startOnce   sync.Once
	releaseGate chan struct{}
}

func (m *probeTestChat) Chat(ctx context.Context, _ []chat.Message, _ *chat.ChatOptions) (*types.ChatResponse, error) {
	m.calls.Add(1)
	if m.probeStart != nil {
		m.startOnce.Do(func() { close(m.probeStart) })
	}
	if m.releaseGate != nil {
		<-m.releaseGate
	} else if m.probeDelay > 0 {
		time.Sleep(m.probeDelay)
	}
	if m.shouldFail.Load() {
		return nil, errors.New("429 too many requests")
	}
	return &types.ChatResponse{Content: "ok-" + m.id}, nil
}

func (m *probeTestChat) ChatStream(ctx context.Context, _ []chat.Message, _ *chat.ChatOptions) (<-chan types.StreamResponse, error) {
	m.calls.Add(1)
	if m.probeStart != nil {
		m.startOnce.Do(func() { close(m.probeStart) })
	}
	if m.releaseGate != nil {
		<-m.releaseGate
	} else if m.probeDelay > 0 {
		time.Sleep(m.probeDelay)
	}
	if m.shouldFail.Load() {
		return nil, errors.New("429 too many requests")
	}
	ch := make(chan types.StreamResponse, 2)
	ch <- types.StreamResponse{ResponseType: types.ResponseTypeAnswer, Content: "chunk-1"}
	ch <- types.StreamResponse{ResponseType: types.ResponseTypeAnswer, Content: "chunk-2", Done: true}
	close(ch)
	return ch, nil
}

func (m *probeTestChat) GetModelName() string { return m.id }
func (m *probeTestChat) GetModelID() string   { return m.id }

// TestAllCoolingProbeIsSingleflight verifies 100 concurrent ChatStream calls against
// an all-cooling pool produce only 1 upstream probe (#3).
func TestAllCoolingProbeIsSingleflight(t *testing.T) {
	health := NewMemoryHealth()
	m1 := &probeTestChat{id: "m1", probeDelay: 60 * time.Millisecond}
	m2 := &probeTestChat{id: "m2", probeDelay: 60 * time.Millisecond}
	m1.shouldFail.Store(true)
	m2.shouldFail.Store(true)

	sched := NewScheduler(Config{
		PoolID:           "pool-sf-fail",
		Health:           health,
		FailureThreshold: 1,
		CooldownSeconds:  60,
		Members: []Member{
			{ID: "m1", Name: "M1", Priority: 10, Weight: 100},
			{ID: "m2", Name: "M2", Priority: 10, Weight: 100},
		},
	})
	// Put both members into cooldown.
	sched.RecordFailure(context.Background(), "m1", OutcomeRateLimited, "429")
	sched.RecordFailure(context.Background(), "m2", OutcomeRateLimited, "429")

	fc, err := NewFailoverChat(sched, []chat.Chat{m1, m2}, nil)
	require.NoError(t, err)

	const N = 100
	var wg sync.WaitGroup
	var errCount atomic.Int32
	start := make(chan struct{})
	for i := 0; i < N; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, callErr := fc.ChatStream(context.Background(), nil, nil)
			if callErr != nil {
				errCount.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()

	assert.Equal(t, int32(N), errCount.Load(), "all 100 callers should receive the probe failure")
	totalCalls := m1.calls.Load() + m2.calls.Load()
	assert.Equal(t, int32(1), totalCalls, "all-cooling probe must send exactly 1 upstream request")
}

// TestProbeSuccessUnblocksFutureRequests verifies that once the singleflight probe succeeds,
// cooldown clears and concurrent/future callers each get their own complete stream (#3).
func TestProbeSuccessUnblocksFutureRequests(t *testing.T) {
	health := NewMemoryHealth()
	m1 := &probeTestChat{id: "m1", probeDelay: 30 * time.Millisecond}
	m1.shouldFail.Store(false)

	sched := NewScheduler(Config{
		PoolID:           "pool-sf-recover",
		Health:           health,
		FailureThreshold: 1,
		CooldownSeconds:  60,
		Members:          []Member{{ID: "m1", Name: "M1", Priority: 10, Weight: 100}},
	})
	sched.RecordFailure(context.Background(), "m1", OutcomeRateLimited, "429")

	fc, err := NewFailoverChat(sched, []chat.Chat{m1}, nil)
	require.NoError(t, err)

	const N = 8
	var wg sync.WaitGroup
	var okCount atomic.Int32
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
			if got == "chunk-1chunk-2" {
				okCount.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()

	assert.Equal(t, int32(N), okCount.Load(), "leader and all unblocked waiters must each receive their full stream")
	_, allCooling := sched.OrderWithCoolingState(context.Background(), "")
	assert.False(t, allCooling, "member cooldown must be cleared after probe success")
}
