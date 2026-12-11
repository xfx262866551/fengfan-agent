package outbox

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// A row reclaimed after a crash with its attempt budget already spent is
// dead-lettered instead of getting an extra run.
func TestRelay_ReclaimedExhaustedEventIsDeadLettered(t *testing.T) {
	db := newTestDB(t)
	clk := newClock()
	id := enqueue(t, db, "test.exhausted", 2)
	clk.Add(time.Second)

	crashed := NewRelayWorker(db, RelayConfig{WorkerID: "crashed", Now: clk.Now, Lease: time.Minute})
	for i := 0; i < 2; i++ {
		_, err := crashed.claimBatch(context.Background())
		require.NoError(t, err)
		clk.Add(2 * time.Minute) // lease expires, relay "crashed"
	}
	require.Equal(t, 2, load(t, db, id).Attempts)

	ran := false
	w := NewRelayWorker(db, RelayConfig{WorkerID: "fresh", Now: clk.Now, Lease: time.Minute})
	require.NoError(t, w.Register("test.exhausted",
		func(context.Context, *gorm.DB, *Event) error { ran = true; return nil }))
	_, err := w.RunOnce(context.Background())
	require.NoError(t, err)
	got := load(t, db, id)
	assert.Equal(t, StatusDead, got.Status)
	assert.False(t, ran, "exhausted event must not run again")
}

// Events whose lease is nearly spent (slow batch) are handed back without
// being charged an attempt, then delivered on a later pass.
func TestRelay_NearlyExpiredLeaseIsReleasedWithoutChargingAttempt(t *testing.T) {
	db := newTestDB(t)
	clk := newClock()
	id := enqueue(t, db, "test.release", 3)
	clk.Add(time.Second)

	w := NewRelayWorker(db, RelayConfig{
		WorkerID: "r", Now: clk.Now, Lease: time.Minute, HandlerTimeout: 20 * time.Second,
	})
	runs := 0
	require.NoError(t, w.Register("test.release", func(context.Context, *gorm.DB, *Event) error { runs++; return nil }))

	claimed, err := w.claimBatch(context.Background())
	require.NoError(t, err)
	require.Len(t, claimed, 1)
	clk.Add(50 * time.Second) // only 10s of lease left < 20s handler timeout
	assert.False(t, w.deliver(context.Background(), &claimed[0]))
	got := load(t, db, id)
	assert.Equal(t, StatusPending, got.Status)
	assert.Zero(t, got.Attempts, "released claim must not consume an attempt")
	assert.Zero(t, runs)

	n, err := w.RunOnce(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.Equal(t, StatusDelivered, load(t, db, id).Status)
	assert.Equal(t, 1, runs)
}
