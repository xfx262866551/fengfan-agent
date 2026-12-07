package pool

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type slowRecoveringChat struct {
	id    string
	delay time.Duration
	calls atomic.Int32
}

func (m *slowRecoveringChat) GetModelID() string   { return m.id }
func (m *slowRecoveringChat) GetModelName() string { return m.id }

func (m *slowRecoveringChat) Chat(
	ctx context.Context, messages []chat.Message, _ *chat.ChatOptions,
) (*types.ChatResponse, error) {
	m.calls.Add(1)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(m.delay):
		content := "ok"
		if len(messages) > 0 {
			content = "reply:" + messages[len(messages)-1].Content
		}
		return &types.ChatResponse{Content: content}, nil
	}
}

func (m *slowRecoveringChat) ChatStream(
	ctx context.Context, _ []chat.Message, _ *chat.ChatOptions,
) (<-chan types.StreamResponse, error) {
	ch := make(chan types.StreamResponse, 1)
	go func() {
		defer close(ch)
		select {
		case <-ctx.Done():
			return
		case <-time.After(m.delay):
			ch <- types.StreamResponse{Content: "stream-ok", ResponseType: types.ResponseTypeAnswer, Done: true}
		}
	}()
	return ch, nil
}

func TestFailoverChat_SingleflightProbeLeaderCancelDoesNotPoisonFollower(t *testing.T) {
	store := NewMemoryHealth()
	member := Member{ID: "m-cool-1", Name: "Primary", Weight: 100}
	sched := NewScheduler(Config{
		PoolID:           "pool-probe",
		PoolName:         "Probe Pool",
		Members:          []Member{member},
		FailureThreshold: 1,
		CooldownSeconds:  30,
		Health:           store,
		FailoverTimeout:  5 * time.Second,
	})
	// Trip member into cooldown so OrderWithCoolingState returns allCooling=true.
	sched.RecordFailure(context.Background(), member.Key(), OutcomeRateLimited, "429")

	mockChat := &slowRecoveringChat{id: "m-cool-1", delay: 60 * time.Millisecond}
	fc, err := NewFailoverChat(sched, []chat.Chat{mockChat}, nil)
	require.NoError(t, err)

	// Caller A (leader) cancels after 10ms while singleflight probe takes 60ms.
	ctxA, cancelA := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancelA()

	// Caller B (follower) has a generous 2s deadline and must NOT fail with context.Canceled!
	ctxB, cancelB := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelB()

	errChA := make(chan error, 1)
	go func() {
		_, err := fc.Chat(ctxA, []chat.Message{{Role: "user", Content: "from-A"}}, nil)
		errChA <- err
	}()

	time.Sleep(3 * time.Millisecond)
	respB, errB := fc.Chat(ctxB, []chat.Message{{Role: "user", Content: "from-B"}}, nil)
	errA := <-errChA

	require.Error(t, errA)
	assert.True(t, errors.Is(errA, context.DeadlineExceeded) || errors.Is(errA, context.Canceled))

	require.NoError(t, errB, "follower B must not be poisoned by leader A context cancellation")
	require.NotNil(t, respB)
	assert.Equal(t, "reply:from-B", respB.Content)
}
