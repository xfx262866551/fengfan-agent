package outbox

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type sideEffect struct {
	ID      string `gorm:"primaryKey"`
	EventID string
}

func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "outbox.db") + "?_busy_timeout=5000&_journal_mode=WAL"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&Event{}, &sideEffect{}))
	return db
}

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *clock) Add(d time.Duration) { c.mu.Lock(); c.now = c.now.Add(d); c.mu.Unlock() }
func newClock() *clock               { return &clock{now: time.Now().UTC()} }
func enqueue(t *testing.T, db *gorm.DB, eventType string, maxAttempts int) string {
	t.Helper()
	evt, err := NewEvent(7, "kb_borrow_request", "req-1", eventType, map[string]any{"k": "v"})
	require.NoError(t, err)
	evt.MaxAttempts = maxAttempts
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error { return Enqueue(context.Background(), tx, &evt) }))
	return evt.ID
}

func load(t *testing.T, db *gorm.DB, id string) Event {
	t.Helper()
	var evt Event
	require.NoError(t, db.Where("id = ?", id).First(&evt).Error)
	return evt
}

func TestEnqueue_IsAtomicWithCallerTransaction(t *testing.T) {
	db := newTestDB(t)
	evt, err := NewEvent(1, "agg", "a1", "test.event", map[string]int{"n": 1})
	require.NoError(t, err)

	boom := errors.New("business failure")
	err = db.Transaction(func(tx *gorm.DB) error {
		require.NoError(t, Enqueue(context.Background(), tx, &evt))
		return boom
	})
	require.ErrorIs(t, err, boom)
	var n int64
	require.NoError(t, db.Model(&Event{}).Count(&n).Error)
	assert.Zero(t, n, "rolled-back business tx must not leave an outbox row")

	evt2, _ := NewEvent(1, "agg", "a1", "test.event", nil)
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error { return Enqueue(context.Background(), tx, &evt2) }))
	got := load(t, db, evt2.ID)
	assert.Equal(t, StatusPending, got.Status)
	assert.Equal(t, DefaultMaxAttempts, got.MaxAttempts)

	require.Error(t, Enqueue(context.Background(), nil, &evt2))
	require.Error(t, Enqueue(context.Background(), db, &Event{}))
	bad := Event{EventType: "x", Payload: []byte("{not json")}
	require.Error(t, Enqueue(context.Background(), db, &bad))
	_, err = NewEvent(1, "a", "b", " ", nil)
	require.Error(t, err)
}

func TestRelay_DeliversAndCommitsHandlerWritesWithDeliveryMark(t *testing.T) {
	db := newTestDB(t)
	clk := newClock()
	id := enqueue(t, db, "test.ok", 3)
	clk.Add(time.Second)

	w := NewRelayWorker(db, RelayConfig{WorkerID: "r1", Now: clk.Now})
	require.NoError(t, w.Register("test.ok", func(ctx context.Context, tx *gorm.DB, evt *Event) error {
		return tx.Create(&sideEffect{ID: "se-" + evt.ID, EventID: evt.ID}).Error
	}))
	require.Error(t, w.Register("test.ok", func(context.Context, *gorm.DB, *Event) error { return nil }))

	n, err := w.RunOnce(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	got := load(t, db, id)
	assert.Equal(t, StatusDelivered, got.Status)
	assert.Equal(t, 1, got.Attempts)
	assert.Nil(t, got.LockedBy)
	assert.NotNil(t, got.DeliveredAt)
	var se int64
	require.NoError(t, db.Model(&sideEffect{}).Count(&se).Error)
	assert.EqualValues(t, 1, se)

	n, err = w.RunOnce(context.Background())
	require.NoError(t, err)
	assert.Zero(t, n, "delivered events are never re-dispatched")
}

func TestRelay_RetriesWithBackoffThenDeadLetters_AndRollsBackFailedWrites(t *testing.T) {
	db := newTestDB(t)
	clk := newClock()
	id := enqueue(t, db, "test.fail", 3)
	clk.Add(time.Second)

	w := NewRelayWorker(db, RelayConfig{
		WorkerID: "r1", Now: clk.Now, BaseBackoff: 10 * time.Second, MaxBackoff: time.Minute,
	})
	require.NoError(t, w.Register("test.fail", func(ctx context.Context, tx *gorm.DB, evt *Event) error {
		require.NoError(t, tx.Create(&sideEffect{ID: fmt.Sprintf("se-%d", evt.Attempts), EventID: evt.ID}).Error)
		return errors.New("downstream unavailable")
	}))

	_, err := w.RunOnce(context.Background())
	require.NoError(t, err)
	got := load(t, db, id)
	assert.Equal(t, StatusPending, got.Status)
	assert.Equal(t, 1, got.Attempts)
	assert.Equal(t, clk.Now().Add(10*time.Second).Unix(), got.NextRetryAt.UTC().Unix())
	require.NotNil(t, got.LastError)
	assert.Contains(t, *got.LastError, "downstream unavailable")

	// Not due yet.
	n, err := w.RunOnce(context.Background())
	require.NoError(t, err)
	assert.Zero(t, n)

	clk.Add(11 * time.Second)
	_, err = w.RunOnce(context.Background())
	require.NoError(t, err)
	got = load(t, db, id)
	assert.Equal(t, 2, got.Attempts)
	assert.Equal(t, clk.Now().Add(20*time.Second).Unix(), got.NextRetryAt.UTC().Unix(), "exponential backoff")

	clk.Add(21 * time.Second)
	_, err = w.RunOnce(context.Background())
	require.NoError(t, err)
	got = load(t, db, id)
	assert.Equal(t, StatusDead, got.Status)
	assert.Equal(t, 3, got.Attempts)

	var se int64
	require.NoError(t, db.Model(&sideEffect{}).Count(&se).Error)
	assert.Zero(t, se, "writes from failed handler attempts must roll back")

	require.NoError(t, Requeue(context.Background(), db, id))
	got = load(t, db, id)
	assert.Equal(t, StatusPending, got.Status)
	assert.Zero(t, got.Attempts)
	require.Error(t, Requeue(context.Background(), db, id))
}

func TestRelay_UnknownHandlerAndPanicAreRetried(t *testing.T) {
	db := newTestDB(t)
	clk := newClock()
	unknown := enqueue(t, db, "test.unknown", 1)
	panicky := enqueue(t, db, "test.panic", 5)
	clk.Add(time.Second)

	w := NewRelayWorker(db, RelayConfig{WorkerID: "r1", Now: clk.Now})
	require.NoError(t, w.Register("test.panic", func(context.Context, *gorm.DB, *Event) error { panic("kaboom") }))

	_, err := w.RunOnce(context.Background())
	require.NoError(t, err)
	assert.Equal(t, StatusDead, load(t, db, unknown).Status, "max_attempts=1 dead-letters immediately")
	p := load(t, db, panicky)
	assert.Equal(t, StatusPending, p.Status)
	require.NotNil(t, p.LastError)
	assert.Contains(t, *p.LastError, "panic")
}

func TestRelay_ExpiredLeaseIsReclaimed_AndStaleOwnerCannotCommit(t *testing.T) {
	db := newTestDB(t)
	clk := newClock()
	id := enqueue(t, db, "test.slow", 5)
	clk.Add(time.Second)

	stale := NewRelayWorker(db, RelayConfig{WorkerID: "stale", Now: clk.Now, Lease: time.Minute})
	claimed, err := stale.claimBatch(context.Background())
	require.NoError(t, err)
	require.Len(t, claimed, 1)

	// Lease still valid: a second relay cannot claim it.
	fresh := NewRelayWorker(db, RelayConfig{WorkerID: "fresh", Now: clk.Now, Lease: time.Minute})
	again, err := fresh.claimBatch(context.Background())
	require.NoError(t, err)
	assert.Empty(t, again)

	// Lease expires; fresh relay reclaims and delivers.
	clk.Add(2 * time.Minute)
	var freshRuns atomic.Int32
	require.NoError(t, fresh.Register("test.slow", func(ctx context.Context, tx *gorm.DB, evt *Event) error {
		freshRuns.Add(1)
		return tx.Create(&sideEffect{ID: "fresh-" + evt.ID, EventID: evt.ID}).Error
	}))
	n, err := fresh.RunOnce(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.Equal(t, StatusDelivered, load(t, db, id).Status)
	assert.Equal(t, 2, load(t, db, id).Attempts)

	// The stale owner finally finishes: its delivery must roll back.
	require.NoError(t, stale.Register("test.slow", func(ctx context.Context, tx *gorm.DB, evt *Event) error {
		return tx.Create(&sideEffect{ID: "stale-" + evt.ID, EventID: evt.ID}).Error
	}))
	assert.False(t, stale.deliver(context.Background(), &claimed[0]))
	var se []sideEffect
	require.NoError(t, db.Find(&se).Error)
	require.Len(t, se, 1)
	assert.Equal(t, "fresh-"+id, se[0].ID)
	assert.EqualValues(t, 1, freshRuns.Load())
}

func TestRelay_ConcurrentRelaysDeliverEachEventExactlyOnce(t *testing.T) {
	db := newTestDB(t)
	clk := newClock()
	const total = 40
	for i := 0; i < total; i++ {
		enqueue(t, db, "test.count", 3)
	}
	clk.Add(time.Second)

	var mu sync.Mutex
	seen := map[string]int{}
	handler := func(ctx context.Context, tx *gorm.DB, evt *Event) error {
		mu.Lock()
		seen[evt.ID]++
		mu.Unlock()
		return tx.Create(&sideEffect{ID: "se-" + evt.ID, EventID: evt.ID}).Error
	}
	var wg sync.WaitGroup
	for r := 0; r < 4; r++ {
		w := NewRelayWorker(db, RelayConfig{WorkerID: fmt.Sprintf("r%d", r), Now: clk.Now, BatchSize: 7})
		require.NoError(t, w.Register("test.count", handler))
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				_, err := w.RunOnce(context.Background())
				assert.NoError(t, err)
			}
		}()
	}
	wg.Wait()

	var delivered int64
	require.NoError(t, db.Model(&Event{}).Where("status = ?", StatusDelivered).Count(&delivered).Error)
	assert.EqualValues(t, total, delivered)
	assert.Len(t, seen, total)
	for id, c := range seen {
		assert.Equal(t, 1, c, "event %s dispatched more than once", id)
	}
	var se int64
	require.NoError(t, db.Model(&sideEffect{}).Count(&se).Error)
	assert.EqualValues(t, total, se)
}

func TestRelay_StartStopAndBackoffBounds(t *testing.T) {
	db := newTestDB(t)
	w := NewRelayWorker(db, RelayConfig{
		WorkerID: "r", PollInterval: 10 * time.Millisecond, BaseBackoff: time.Second,
		MaxBackoff: 4 * time.Second, Lease: time.Second, HandlerTimeout: time.Hour,
	})
	assert.Equal(t, 500*time.Millisecond, w.cfg.HandlerTimeout, "handler timeout is clamped inside the lease")
	assert.Equal(t, time.Second, w.backoff(1))
	assert.Equal(t, 2*time.Second, w.backoff(2))
	assert.Equal(t, 4*time.Second, w.backoff(3))
	assert.Equal(t, 4*time.Second, w.backoff(30))

	delivered := make(chan struct{}, 1)
	require.NoError(t, w.Register("test.loop", func(context.Context, *gorm.DB, *Event) error {
		select {
		case delivered <- struct{}{}:
		default:
		}
		return nil
	}))
	enqueue(t, db, "test.loop", 3)
	w.Start(context.Background())
	w.Start(context.Background())
	select {
	case <-delivered:
	case <-time.After(5 * time.Second):
		t.Fatal("relay loop did not deliver")
	}
	w.StopWithin(2 * time.Second)

	stopped := NewRelayWorker(db, RelayConfig{})
	stopped.StopWithin(0)
	stopped.Start(context.Background()) // must not start after stop
	assert.NotEmpty(t, stopped.cfg.WorkerID)
}
