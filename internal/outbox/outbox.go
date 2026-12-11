// Package outbox implements the Transactional Outbox pattern (P3-03 /
// Architecture #6).
//
// A business transaction calls Enqueue with its own *gorm.DB transaction, so
// the event row commits or rolls back together with the state change. The
// RelayWorker then delivers events with these guarantees:
//
//   - Claiming is an atomic compare-and-set UPDATE, so any number of replicas
//     can poll the same table without a distributed lock.
//   - A Handler runs inside a database transaction that also marks the event
//     delivered (guarded by the claim owner). Database side effects of a
//     handler therefore commit exactly once: if the claim was lost to another
//     relay after a lease expiry, the stale transaction rolls back.
//   - Failures are retried with exponential backoff; after max_attempts the
//     event is moved to the "dead" status for operator inspection.
//   - Non-database side effects (HTTP calls, IM messages) remain at-least-once
//     and must be idempotent.
package outbox

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/jobs"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Event statuses.
const (
	StatusPending    = "pending"
	StatusProcessing = "processing"
	StatusDelivered  = "delivered"
	StatusDead       = "dead"
)

// DefaultMaxAttempts is used when an event does not set MaxAttempts.
const DefaultMaxAttempts = 10

const maxLastErrorLen = 2000

// Event is one row of outbox_events (migrations 000196 / sqlite 000100).
type Event struct {
	ID            string     `gorm:"type:varchar(64);primaryKey"`
	TenantID      uint64     `gorm:"not null;default:0"`
	AggregateType string     `gorm:"type:varchar(64);not null;default:''"`
	AggregateID   string     `gorm:"type:varchar(128);not null;default:''"`
	EventType     string     `gorm:"type:varchar(128);not null"`
	Payload       types.JSON `gorm:"not null"`
	Status        string     `gorm:"type:varchar(16);not null;default:'pending'"`
	Attempts      int        `gorm:"not null;default:0"`
	MaxAttempts   int        `gorm:"not null;default:10"`
	NextRetryAt   time.Time  `gorm:"not null"`
	LockedBy      *string    `gorm:"type:varchar(128)"`
	LockedUntil   *time.Time
	LastError     *string
	CreatedAt     time.Time `gorm:"not null"`
	DeliveredAt   *time.Time
}

// TableName binds Event to outbox_events.
func (Event) TableName() string { return "outbox_events" }

// NewEvent builds an event with a JSON-encoded payload.
func NewEvent(tenantID uint64, aggregateType, aggregateID, eventType string, payload any) (Event, error) {
	if strings.TrimSpace(eventType) == "" {
		return Event{}, errors.New("outbox: event type is required")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return Event{}, fmt.Errorf("outbox: marshal payload for %s: %w", eventType, err)
	}
	return Event{
		TenantID:      tenantID,
		AggregateType: aggregateType,
		AggregateID:   aggregateID,
		EventType:     eventType,
		Payload:       types.JSON(raw),
	}, nil
}

// Enqueue inserts evt using tx, which must be the caller's open transaction so
// the event commits atomically with the business change.
func Enqueue(ctx context.Context, tx *gorm.DB, evt *Event) error {
	if tx == nil {
		return errors.New("outbox: transaction is required")
	}
	if evt == nil || strings.TrimSpace(evt.EventType) == "" {
		return errors.New("outbox: event with a type is required")
	}
	now := time.Now().UTC()
	if evt.ID == "" {
		evt.ID = uuid.NewString()
	}
	if len(evt.Payload) == 0 {
		evt.Payload = types.JSON("{}")
	}
	if !json.Valid(evt.Payload) {
		return fmt.Errorf("outbox: payload for %s is not valid JSON", evt.EventType)
	}
	if evt.MaxAttempts <= 0 {
		evt.MaxAttempts = DefaultMaxAttempts
	}
	evt.Status = StatusPending
	evt.Attempts = 0
	evt.LockedBy = nil
	evt.LockedUntil = nil
	evt.LastError = nil
	evt.DeliveredAt = nil
	evt.CreatedAt = now
	if evt.NextRetryAt.IsZero() {
		evt.NextRetryAt = now
	}
	return tx.WithContext(ctx).Create(evt).Error
}

// Handler delivers one event. tx is a transaction in which the event is also
// marked delivered; database writes made through tx commit only if delivery
// is recorded. Returning an error schedules a retry.
type Handler func(ctx context.Context, tx *gorm.DB, evt *Event) error

// RelayConfig configures a RelayWorker.
type RelayConfig struct {
	// WorkerID identifies this relay in locked_by. Defaults to host+random.
	WorkerID string
	// BatchSize bounds events claimed per poll (default 50).
	BatchSize int
	// Lease is how long a claim is held before other relays may reclaim it (default 2m).
	Lease time.Duration
	// PollInterval is the delay between polls (default 2s).
	PollInterval time.Duration
	// BaseBackoff / MaxBackoff bound exponential retry delays (defaults 5s / 30m).
	BaseBackoff time.Duration
	MaxBackoff  time.Duration
	// HandlerTimeout bounds one handler invocation (default 1m).
	HandlerTimeout time.Duration
	// Now overrides the clock (tests).
	Now func() time.Time
}

// RelayWorker polls outbox_events and dispatches to registered handlers.
type RelayWorker struct {
	db       *gorm.DB
	cfg      RelayConfig
	mu       sync.RWMutex
	handlers map[string]Handler
	runner   *jobs.PeriodicRunner
}

// NewRelayWorker creates a relay bound to db.
func NewRelayWorker(db *gorm.DB, cfg RelayConfig) *RelayWorker {
	if cfg.WorkerID == "" {
		cfg.WorkerID = defaultWorkerID()
	}
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = 50
	}
	if cfg.Lease <= 0 {
		cfg.Lease = 2 * time.Minute
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 2 * time.Second
	}
	if cfg.BaseBackoff <= 0 {
		cfg.BaseBackoff = 5 * time.Second
	}
	if cfg.MaxBackoff <= 0 {
		cfg.MaxBackoff = 30 * time.Minute
	}
	if cfg.MaxBackoff < cfg.BaseBackoff {
		cfg.MaxBackoff = cfg.BaseBackoff
	}
	if cfg.HandlerTimeout <= 0 {
		cfg.HandlerTimeout = time.Minute
	}
	if cfg.HandlerTimeout >= cfg.Lease {
		// A handler must finish well inside its claim lease.
		cfg.HandlerTimeout = cfg.Lease / 2
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	return &RelayWorker{db: db, cfg: cfg, handlers: make(map[string]Handler)}
}

// Register binds a handler to an event type. Registering twice is an error.
func (w *RelayWorker) Register(eventType string, h Handler) error {
	if w == nil {
		return errors.New("outbox: nil relay")
	}
	eventType = strings.TrimSpace(eventType)
	if eventType == "" || h == nil {
		return errors.New("outbox: event type and handler are required")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, dup := w.handlers[eventType]; dup {
		return fmt.Errorf("outbox: handler for %q already registered", eventType)
	}
	w.handlers[eventType] = h
	return nil
}

func (w *RelayWorker) handler(eventType string) Handler {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.handlers[eventType]
}

// Start launches the polling loop. Safe to call once; later calls are no-ops.
func (w *RelayWorker) Start(ctx context.Context) {
	if w == nil || w.db == nil {
		return
	}
	w.mu.Lock()
	if w.runner == nil {
		w.runner = jobs.NewPeriodicRunner(jobs.PeriodicConfig{
			Name:         "outbox-relay",
			InitialDelay: w.cfg.PollInterval,
			Interval:     w.cfg.PollInterval,
			// No Redis lock: CAS claims already make concurrent relays safe.
			Run: func(runCtx context.Context) error {
				_, err := w.RunOnce(runCtx)
				return err
			},
		})
	}
	runner := w.runner
	w.mu.Unlock()
	runner.Start(ctx)
}

// StopWithin stops the polling loop, waiting up to timeout.
func (w *RelayWorker) StopWithin(timeout time.Duration) {
	if w == nil {
		return
	}
	w.mu.Lock()
	runner := w.runner
	if runner == nil {
		// Prevent a later Start from launching a loop.
		runner = jobs.NewPeriodicRunner(jobs.PeriodicConfig{Name: "outbox-relay"})
		w.runner = runner
	}
	w.mu.Unlock()
	runner.StopWithin(timeout)
}

// RunOnce claims one batch and delivers it. It returns the number of events
// that reached a terminal or rescheduled state in this pass.
func (w *RelayWorker) RunOnce(ctx context.Context) (int, error) {
	if w == nil || w.db == nil {
		return 0, nil
	}
	claimed, err := w.claimBatch(ctx)
	processed := 0
	// Deliver whatever was claimed even if claiming stopped early, so those
	// rows are not left in processing until their lease expires.
	for i := range claimed {
		if ctx.Err() != nil {
			return processed, ctx.Err()
		}
		if w.deliver(ctx, &claimed[i]) {
			processed++
		}
	}
	return processed, err
}

func (w *RelayWorker) claimable(q *gorm.DB, now time.Time) *gorm.DB {
	return q.Where(
		"(status = ? AND next_retry_at <= ?) OR (status = ? AND locked_until < ?)",
		StatusPending, now, StatusProcessing, now,
	)
}

func (w *RelayWorker) claimBatch(ctx context.Context) ([]Event, error) {
	now := w.cfg.Now()
	var candidates []string
	if err := w.claimable(w.db.WithContext(ctx).Model(&Event{}), now).
		Order("next_retry_at ASC").Order("created_at ASC").
		Limit(w.cfg.BatchSize).
		Pluck("id", &candidates).Error; err != nil {
		return nil, fmt.Errorf("outbox: list claimable events: %w", err)
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	leaseUntil := now.Add(w.cfg.Lease)
	owner := w.cfg.WorkerID
	claimed := make([]Event, 0, len(candidates))
	for _, id := range candidates {
		res := w.claimable(w.db.WithContext(ctx).Model(&Event{}).Where("id = ?", id), now).
			Updates(map[string]any{
				"status":       StatusProcessing,
				"locked_by":    owner,
				"locked_until": leaseUntil,
				"attempts":     gorm.Expr("attempts + 1"),
			})
		if res.Error != nil {
			return claimed, fmt.Errorf("outbox: claim %s: %w", id, res.Error)
		}
		if res.RowsAffected != 1 {
			continue // another relay won the CAS
		}
		var evt Event
		if err := w.db.WithContext(ctx).Where("id = ? AND locked_by = ?", id, owner).First(&evt).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			return claimed, fmt.Errorf("outbox: load claimed %s: %w", id, err)
		}
		claimed = append(claimed, evt)
	}
	return claimed, nil
}

var errClaimLost = errors.New("outbox: claim lost before delivery was recorded")

// deliver runs the handler and records the outcome. It reports whether the
// event's state was updated by this relay.
func (w *RelayWorker) deliver(ctx context.Context, evt *Event) bool {
	maxAttempts := evt.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = DefaultMaxAttempts
	}
	if evt.Attempts > maxAttempts {
		// Reclaimed after a crash with the budget already spent: dead-letter
		// instead of granting an extra run.
		return w.recordFailure(ctx, evt, fmt.Errorf("outbox: attempt budget (%d) exhausted", maxAttempts))
	}
	if evt.LockedUntil != nil && w.cfg.Now().Add(w.cfg.HandlerTimeout).After(*evt.LockedUntil) {
		// Not enough lease left to finish safely (a slow batch); hand the
		// event back without charging an attempt so another pass can claim it.
		w.releaseClaim(ctx, evt)
		return false
	}
	h := w.handler(evt.EventType)
	var handlerErr error
	if h == nil {
		handlerErr = fmt.Errorf("outbox: no handler registered for event type %q", evt.EventType)
	} else {
		handlerErr = w.runHandlerTx(ctx, h, evt)
		if handlerErr == nil {
			return true
		}
		if errors.Is(handlerErr, errClaimLost) {
			logger.Warnf(ctx, "[outbox] event %s (%s): %v", evt.ID, evt.EventType, handlerErr)
			return false
		}
	}
	return w.recordFailure(ctx, evt, handlerErr)
}

func (w *RelayWorker) runHandlerTx(ctx context.Context, h Handler, evt *Event) (err error) {
	// Detach from poll-loop cancellation so a delivery that already started can
	// commit during graceful shutdown; HandlerTimeout still bounds it.
	hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), w.cfg.HandlerTimeout)
	defer cancel()
	owner := w.cfg.WorkerID
	return w.db.WithContext(hctx).Transaction(func(tx *gorm.DB) (txErr error) {
		defer func() {
			if r := recover(); r != nil {
				logger.Errorf(hctx, "[outbox] handler panic for %s (%s): %v\n%s",
					evt.ID, evt.EventType, r, debug.Stack())
				txErr = fmt.Errorf("outbox: handler panic: %v", r)
			}
		}()
		if err := h(hctx, tx, evt); err != nil {
			return err
		}
		now := w.cfg.Now()
		res := tx.Model(&Event{}).
			Where("id = ? AND status = ? AND locked_by = ?", evt.ID, StatusProcessing, owner).
			Updates(map[string]any{
				"status":       StatusDelivered,
				"delivered_at": now,
				"locked_by":    nil,
				"locked_until": nil,
				"last_error":   nil,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errClaimLost
		}
		return nil
	})
}

func (w *RelayWorker) backoff(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	d := w.cfg.BaseBackoff
	for i := 1; i < attempts; i++ {
		d *= 2
		if d >= w.cfg.MaxBackoff || d <= 0 {
			return w.cfg.MaxBackoff
		}
	}
	return d
}

func (w *RelayWorker) recordFailure(ctx context.Context, evt *Event, cause error) bool {
	msg := cause.Error()
	if len(msg) > maxLastErrorLen {
		msg = msg[:maxLastErrorLen]
	}
	now := w.cfg.Now()
	maxAttempts := evt.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = DefaultMaxAttempts
	}
	updates := map[string]any{
		"locked_by":    nil,
		"locked_until": nil,
		"last_error":   msg,
	}
	if evt.Attempts >= maxAttempts {
		updates["status"] = StatusDead
		logger.Errorf(ctx, "[outbox] event %s (%s) moved to dead letter after %d attempts: %s",
			evt.ID, evt.EventType, evt.Attempts, msg)
	} else {
		updates["status"] = StatusPending
		updates["next_retry_at"] = now.Add(w.backoff(evt.Attempts))
		logger.Warnf(ctx, "[outbox] event %s (%s) attempt %d/%d failed, will retry: %s",
			evt.ID, evt.EventType, evt.Attempts, maxAttempts, msg)
	}
	// Use a fresh context: the poll context may be canceled during shutdown,
	// and the claim should not stay locked for a full lease when avoidable.
	recCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	res := w.db.WithContext(recCtx).Model(&Event{}).
		Where("id = ? AND status = ? AND locked_by = ?", evt.ID, StatusProcessing, w.cfg.WorkerID).
		Updates(updates)
	if res.Error != nil {
		logger.Warnf(ctx, "[outbox] record failure for %s: %v", evt.ID, res.Error)
		return false
	}
	return res.RowsAffected == 1
}

// releaseClaim returns a claimed event to pending without charging the attempt.
func (w *RelayWorker) releaseClaim(ctx context.Context, evt *Event) {
	relCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	res := w.db.WithContext(relCtx).Model(&Event{}).
		Where("id = ? AND status = ? AND locked_by = ?", evt.ID, StatusProcessing, w.cfg.WorkerID).
		Updates(map[string]any{
			"status":       StatusPending,
			"attempts":     gorm.Expr("CASE WHEN attempts > 0 THEN attempts - 1 ELSE 0 END"),
			"locked_by":    nil,
			"locked_until": nil,
		})
	if res.Error != nil {
		logger.Warnf(ctx, "[outbox] release claim for %s: %v", evt.ID, res.Error)
	}
}

// Requeue moves a dead event back to pending with a fresh attempt budget.
func Requeue(ctx context.Context, db *gorm.DB, id string) error {
	res := db.WithContext(ctx).Model(&Event{}).
		Where("id = ? AND status = ?", id, StatusDead).
		Updates(map[string]any{
			"status":        StatusPending,
			"attempts":      0,
			"next_retry_at": time.Now().UTC(),
			"last_error":    nil,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("outbox: event %s is not dead", id)
	}
	return nil
}

// InsertIgnoreDuplicate creates row with ON CONFLICT DO NOTHING; handlers can
// use it to make writes keyed by a deterministic ID idempotent.
func InsertIgnoreDuplicate(tx *gorm.DB, row any) error {
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(row).Error
}

func defaultWorkerID() string {
	host, _ := os.Hostname()
	if host == "" {
		host = "relay"
	}
	var b [6]byte
	_, _ = rand.Read(b[:])
	id := host + "-" + hex.EncodeToString(b[:])
	if len(id) > 128 {
		id = id[len(id)-128:]
	}
	return id
}
