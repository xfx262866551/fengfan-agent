package stream

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/alicebob/miniredis/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStageBRedisStreamManagerPubSubWakeup(t *testing.T) {
	mr := miniredis.RunT(t)
	mgr, err := NewRedisStreamManager(mr.Addr(), "", "", 0, "stream:events", time.Hour)
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	notifyCh, cleanup := mgr.SubscribeEvents(ctx, "sess-b1", "msg-b1")
	defer cleanup()

	require.NoError(t, mgr.AppendEvent(ctx, "sess-b1", "msg-b1", interfaces.StreamEvent{
		ID:      "evt-1",
		Type:    "answer",
		Content: "hello pubsub",
	}))

	select {
	case <-notifyCh:
		// Woke up immediately (<10ms instead of 100ms ticker)
	case <-time.After(500 * time.Millisecond):
		t.Fatal("expected immediate Redis Pub/Sub wakeup after AppendEvent")
	}

	evts, next, err := mgr.GetEvents(ctx, "sess-b1", "msg-b1", 0)
	require.NoError(t, err)
	assert.Equal(t, 1, next)
	require.Len(t, evts, 1)
	assert.Equal(t, "hello pubsub", evts[0].Content)
}
