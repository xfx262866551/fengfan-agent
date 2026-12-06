package stream

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStageAMemoryStreamManagerEvictsExpiredCompletedStreams(t *testing.T) {
	ctx := context.Background()
	mgr := NewMemoryStreamManager()
	mgr.streamTTL = 25 * time.Millisecond

	require.NoError(t, mgr.AppendEvent(ctx, "s-old", "m-old", interfaces.StreamEvent{ID: "e1", Type: "answer"}))
	require.NoError(t, mgr.SetLiveRun(ctx, "s-live", "m-live", "req-live"))
	require.NoError(t, mgr.AppendEvent(ctx, "s-live", "m-live", interfaces.StreamEvent{ID: "e2", Type: "answer"}))

	time.Sleep(40 * time.Millisecond)

	// Trigger sweep via new stream write
	require.NoError(t, mgr.AppendEvent(ctx, "s-new", "m-new", interfaces.StreamEvent{ID: "e3", Type: "answer"}))

	oldEvts, _, err := mgr.GetEvents(ctx, "s-old", "m-old", 0)
	require.NoError(t, err)
	assert.Empty(t, oldEvts, "completed expired stream must be evicted")

	liveEvts, _, err := mgr.GetEvents(ctx, "s-live", "m-live", 0)
	require.NoError(t, err)
	assert.Len(t, liveEvts, 1, "active liveRun stream must never be evicted mid-flight")
}
