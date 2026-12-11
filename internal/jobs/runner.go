// Package jobs provides a unified distributed task execution and locking base
// built on internal/common/redislock. All periodic sweeps and single-flight
// background jobs use this package for consistent lease acquisition, optional
// lease renewal, Lua CAS unlock, fail-closed Redis error semantics, panic
// recovery, and bounded graceful shutdown.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"runtime/debug"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/common/redislock"
	"github.com/Tencent/WeKnora/internal/logger"
	appruntime "github.com/Tencent/WeKnora/internal/runtime"
	"github.com/redis/go-redis/v9"
)

const (
	defaultAcquireTimeout = 2 * time.Second
	defaultReleaseTimeout = 2 * time.Second
	minRenewalInterval    = 1 * time.Second
)

// LockPolicy controls behavior when a configured Redis client returns an error
// while attempting to acquire a distributed lock.
type LockPolicy int

const (
	// LockFailClosed skips job execution on Redis errors (default for multi-replica safety).
	LockFailClosed LockPolicy = iota
	// LockFailOpenLocal allows execution to proceed locally on Redis errors
	// (only for callers that already enforce an in-process singleflight guard).
	LockFailOpenLocal
)

// LockOptions configures distributed lock acquisition, renewal, and release.
type LockOptions struct {
	// JobName is a short log prefix describing the job (e.g. "audit-retention").
	JobName string
	// Policy controls Redis error handling (defaults to LockFailClosed).
	Policy LockPolicy
	// AcquireTimeout bounds the Redis SET NX RPC (default 2s).
	AcquireTimeout time.Duration
	// ReleaseTimeout bounds the Redis Lua CAS DEL RPC (default 2s).
	ReleaseTimeout time.Duration
	// EnableRenewal spawns a background heartbeat renewing the lease every lease/3
	// (or RenewInterval if set) and cancels Lease.Context() on ownership loss.
	EnableRenewal bool
	// RenewInterval overrides the default lease/3 heartbeat interval (must be < lease).
	RenewInterval time.Duration
	// KeepUntilExpiry skips DEL on Release (used for fixed cron slot deduplication).
	KeepUntilExpiry bool
}

// Lease represents an acquired distributed (or single-node no-op) lock lease.
type Lease struct {
	rdb             redis.UniversalClient
	key             string
	token           string
	releaseTimeout  time.Duration
	keepUntilExpiry bool
	lockedInRedis   bool

	ctx         context.Context
	cancelWork  context.CancelCauseFunc
	stopRenewal context.CancelFunc
	renewalDone chan struct{}
	releaseOnce sync.Once
}

// Context returns the work context bound to this lease. When renewal is enabled
// and lock ownership is lost, this context is canceled with redislock.ErrLockOwnershipLost.
func (l *Lease) Context() context.Context {
	if l == nil || l.ctx == nil {
		return context.Background()
	}
	return l.ctx
}

// Release stops lease renewal (if active) and atomically releases the Redis lock
// via Lua CAS unless KeepUntilExpiry is set. Safe to call multiple times.
func (l *Lease) Release() {
	if l == nil {
		return
	}
	l.releaseOnce.Do(func() {
		if l.stopRenewal != nil {
			l.stopRenewal()
		}
		if l.renewalDone != nil {
			<-l.renewalDone
		}
		if l.cancelWork != nil {
			l.cancelWork(nil)
		}
		if !l.lockedInRedis || l.keepUntilExpiry || l.rdb == nil {
			return
		}
		timeout := l.releaseTimeout
		if timeout <= 0 {
			timeout = defaultReleaseTimeout
		}
		relCtx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		if _, err := redislock.Release(relCtx, l.rdb, l.key, l.token); err != nil {
			logger.Warnf(relCtx, "[jobs] release redis lock %q failed: %v", l.key, err)
		}
	})
}

func isNilRedisClient(rdb redis.UniversalClient) bool {
	if rdb == nil {
		return true
	}
	switch c := rdb.(type) {
	case *redis.Client:
		return c == nil
	case *redis.ClusterClient:
		return c == nil
	case *redis.Ring:
		return c == nil
	}
	v := reflect.ValueOf(rdb)
	return v.Kind() == reflect.Pointer && v.IsNil()
}

// AcquireLease attempts a single non-blocking distributed lock acquisition.
//
// If ctx is already canceled/expired, AcquireLease returns (nil, false, ctx.Err())
// regardless of LockPolicy or Redis configuration.
// When rdb is nil (Lite / single-node mode), it succeeds immediately with a no-op
// lease bound to ctx. When rdb is non-nil and another replica holds the key, it
// returns (nil, false, nil). On Redis error, LockFailClosed returns (nil, false, err);
// LockFailOpenLocal logs a warning and returns a local no-op lease (lease, true, nil).
func AcquireLease(
	ctx context.Context,
	rdb redis.UniversalClient,
	key string,
	lease time.Duration,
	opts LockOptions,
) (*Lease, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if isNilRedisClient(rdb) || key == "" {
		return &Lease{ctx: ctx}, true, nil
	}
	if lease <= 0 {
		return nil, false, errors.New("jobs: lock lease must be positive")
	}

	var renewInterval time.Duration
	if opts.EnableRenewal && !opts.KeepUntilExpiry {
		if opts.RenewInterval > 0 {
			if opts.RenewInterval >= lease {
				return nil, false, fmt.Errorf(
					"jobs(%s): renew interval (%s) must be shorter than lease (%s)",
					opts.JobName, opts.RenewInterval, lease)
			}
			renewInterval = opts.RenewInterval
		} else {
			renewInterval = lease / 3
			if renewInterval < minRenewalInterval {
				renewInterval = lease / 2
			}
			if renewInterval <= 0 || renewInterval >= lease {
				return nil, false, fmt.Errorf("jobs(%s): lease (%s) too short for renewal", opts.JobName, lease)
			}
		}
	}

	token, err := redislock.NewToken()
	if err != nil {
		if opts.Policy == LockFailOpenLocal {
			logger.Warnf(ctx, "[jobs:%s] generate lock token failed (failing open locally): %v", opts.JobName, err)
			return &Lease{ctx: ctx}, true, nil
		}
		logger.Warnf(ctx, "[jobs:%s] generate lock token failed (fail-closed): %v", opts.JobName, err)
		return nil, false, fmt.Errorf("jobs(%s): generate lock token: %w", opts.JobName, err)
	}

	acqTimeout := opts.AcquireTimeout
	if acqTimeout <= 0 {
		acqTimeout = defaultAcquireTimeout
	}
	acqCtx, acqCancel := context.WithTimeout(ctx, acqTimeout)
	acquired, acqErr := redislock.TryAcquire(acqCtx, rdb, key, token, lease)
	acqCancel()
	if acqErr != nil {
		if ctx.Err() != nil {
			return nil, false, ctx.Err()
		}
		if opts.Policy == LockFailOpenLocal {
			logger.Warnf(ctx, "[jobs:%s] redis lock error on %q (failing open locally): %v", opts.JobName, key, acqErr)
			return &Lease{ctx: ctx}, true, nil
		}
		logger.Warnf(ctx, "[jobs:%s] redis lock error on %q (fail-closed): %v", opts.JobName, key, acqErr)
		return nil, false, acqErr
	}
	if !acquired {
		return nil, false, nil
	}

	workCtx, cancelWork := context.WithCancelCause(ctx)
	l := &Lease{
		rdb:             rdb,
		key:             key,
		token:           token,
		releaseTimeout:  opts.ReleaseTimeout,
		keepUntilExpiry: opts.KeepUntilExpiry,
		lockedInRedis:   true,
		ctx:             workCtx,
		cancelWork:      cancelWork,
	}

	if opts.EnableRenewal && !opts.KeepUntilExpiry && renewInterval > 0 {
		renewTimeout := acqTimeout
		if budget := lease - renewInterval; budget > 0 && renewTimeout > budget {
			renewTimeout = budget
		}
		if renewTimeout <= 0 {
			renewTimeout = 10 * time.Millisecond
		}
		renewCtx, stopRenewal := context.WithCancel(context.WithoutCancel(ctx))
		done := make(chan struct{})
		l.stopRenewal = stopRenewal
		l.renewalDone = done
		go runLeaseRenewal(renewCtx, done, cancelWork, rdb, key, token, lease, renewInterval, renewTimeout, opts.JobName)
	}

	return l, true, nil
}

func runLeaseRenewal(
	ctx context.Context,
	done chan<- struct{},
	cancelWork context.CancelCauseFunc,
	rdb redis.UniversalClient,
	key string,
	token string,
	lease time.Duration,
	interval time.Duration,
	rpcTimeout time.Duration,
	jobName string,
) {
	defer close(done)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	lastConfirmed := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			rctx, cancel := context.WithTimeout(ctx, rpcTimeout)
			renewed, err := redislock.Renew(rctx, rdb, key, token, lease)
			cancel()
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				// Tolerate a brief transient Redis error while sufficient confirmed lease
				// headroom remains; cancel strictly before the confirmed lease could expire.
				if time.Since(lastConfirmed)+interval < lease {
					logger.Warnf(context.Background(),
						"[jobs:%s] transient lock renewal error for %q (retrying while lease headroom remains): %v",
						jobName, key, err)
					continue
				}
				cause := fmt.Errorf("%w: %w", redislock.ErrLockOwnershipLost, err)
				logger.Warnf(context.Background(),
					"[jobs:%s] lock renewal failed for %q near lease expiry (canceling work): %v",
					jobName, key, err)
				cancelWork(cause)
				return
			}
			if !renewed {
				cause := fmt.Errorf("%w for %q", redislock.ErrLockOwnershipLost, key)
				logger.Warnf(context.Background(), "[jobs:%s] lock ownership lost for %q (canceling work)", jobName, key)
				cancelWork(cause)
				return
			}
			lastConfirmed = time.Now()
		}
	}
}

// TryRunLocked acquires a distributed lease, executes fn with panic recovery,
// and releases the lease atomically upon completion.
func TryRunLocked(
	ctx context.Context,
	rdb redis.UniversalClient,
	key string,
	lease time.Duration,
	opts LockOptions,
	fn func(context.Context) error,
) (ran bool, err error) {
	if fn == nil {
		return false, nil
	}
	l, acquired, acqErr := AcquireLease(ctx, rdb, key, lease, opts)
	if acqErr != nil || !acquired {
		return false, acqErr
	}
	defer l.Release()

	return true, runWithRecovery(l.Context(), opts.JobName, fn)
}

func runWithRecovery(ctx context.Context, jobName string, fn func(context.Context) error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf(ctx, "[jobs:%s] panic recovered: %v\n%s", jobName, r, string(debug.Stack()))
			err = fmt.Errorf("jobs(%s): panic: %v", jobName, r)
		}
	}()
	return fn(ctx)
}

// PeriodicConfig configures a PeriodicRunner lifecycle loop.
type PeriodicConfig struct {
	Name         string
	InitialDelay time.Duration
	Interval     time.Duration
	RunTimeout   time.Duration
	Redis        redis.UniversalClient
	LockKey      string
	LockLease    time.Duration
	LockOptions  LockOptions
	Run          func(context.Context) error
}

// PeriodicRunner manages a single background periodic loop with distributed
// locking, panic recovery, and bounded graceful shutdown.
type PeriodicRunner struct {
	cfg     PeriodicConfig
	mu      sync.Mutex
	started bool
	stopped bool
	runCtx  context.Context
	cancel  context.CancelFunc
	doneCh  chan struct{}
}

// NewPeriodicRunner creates a PeriodicRunner from cfg.
func NewPeriodicRunner(cfg PeriodicConfig) *PeriodicRunner {
	if cfg.LockOptions.JobName == "" {
		cfg.LockOptions.JobName = cfg.Name
	}
	if !isNilRedisClient(cfg.Redis) && cfg.LockKey != "" && cfg.LockLease <= 0 {
		lease := cfg.Interval * 2
		if lease < 30*time.Second {
			lease = 30 * time.Second
		}
		cfg.LockLease = lease
	}
	return &PeriodicRunner{
		cfg: cfg,
	}
}

// Start begins the background periodic loop; subsequent calls or calls after
// Stop/StopWithin are no-ops so no goroutine can ever leak.
func (r *PeriodicRunner) Start(ctx context.Context) {
	if r == nil || r.cfg.Run == nil || r.cfg.Interval <= 0 {
		return
	}
	r.mu.Lock()
	if r.started || r.stopped {
		r.mu.Unlock()
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	r.runCtx, r.cancel = context.WithCancel(ctx)
	r.doneCh = make(chan struct{})
	r.started = true
	runCtx := r.runCtx
	doneCh := r.doneCh
	r.mu.Unlock()

	go r.loop(runCtx, doneCh)
}

// Stop signals the loop to exit and waits until completion.
func (r *PeriodicRunner) Stop() { r.StopWithin(0) }

// StopWithin cancels any running iteration and waits up to timeout for exit.
// Calling StopWithin before Start permanently prevents Start from launching a goroutine.
func (r *PeriodicRunner) StopWithin(timeout time.Duration) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.stopped = true
	cancel := r.cancel
	doneCh := r.doneCh
	wasStarted := r.started
	r.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if !wasStarted || doneCh == nil {
		return
	}
	if !appruntime.WaitFor(doneCh, timeout) {
		logger.Warnf(context.Background(), "[jobs:%s] shutdown timed out after %s", r.cfg.Name, timeout)
	}
}

// RunOnce executes a single cycle synchronously (useful for tests and manual triggers).
func (r *PeriodicRunner) RunOnce(ctx context.Context) (bool, error) {
	if r == nil || r.cfg.Run == nil {
		return false, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if r.cfg.RunTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, r.cfg.RunTimeout)
		defer cancel()
	}
	return TryRunLocked(ctx, r.cfg.Redis, r.cfg.LockKey, r.cfg.LockLease, r.cfg.LockOptions, r.cfg.Run)
}

func (r *PeriodicRunner) loop(runCtx context.Context, doneCh chan struct{}) {
	defer close(doneCh)

	runCycle := func() {
		if runCtx.Err() != nil {
			return
		}
		if _, err := r.RunOnce(runCtx); err != nil && runCtx.Err() == nil {
			logger.Warnf(runCtx, "[jobs:%s] cycle error: %v", r.cfg.Name, err)
		}
	}

	if r.cfg.InitialDelay > 0 {
		timer := time.NewTimer(r.cfg.InitialDelay)
		select {
		case <-timer.C:
		case <-runCtx.Done():
			timer.Stop()
			return
		}
		runCycle()
	}

	ticker := time.NewTicker(r.cfg.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			runCycle()
		case <-runCtx.Done():
			return
		}
	}
}
