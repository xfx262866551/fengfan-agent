package service

import (
	"context"
	"errors"
	"runtime/debug"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/common/redislock"
	"github.com/Tencent/WeKnora/internal/jobs"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/runtime"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/redis/go-redis/v9"
)

const (
	defaultCloudConnectorPollInterval = 1 * time.Minute
	cloudConnectorSyncRunTimeout      = 5 * time.Minute
	cloudConnectorLockKeyPrefix       = "weknora:cloud_connector:sync_lock:"
	cloudConnectorBackoffKeyPrefix    = "weknora:cloud_connector:backoff:"
	cloudConnectorMaxConcurrency      = 4
	cloudConnectorBaseBackoff         = 2 * time.Minute
	cloudConnectorMaxBackoff          = 60 * time.Minute
	cloudConnectorBackoffTTL          = 2 * cloudConnectorMaxBackoff
	cloudConnectorRedisOpTimeout      = 250 * time.Millisecond
	cloudConnectorMaxLocalBackoffKeys = 1024
)

// cloudConnectorBackoffScript atomically increments consecutive failures and computes
// exponential backoff in Unix milliseconds (well within Lua 5.1's exact 2^53 integer range).
var cloudConnectorBackoffScript = redis.NewScript(`
local failures = tonumber(redis.call('HINCRBY', KEYS[1], 'failures', 1))
local nowMs = tonumber(ARGV[1])
local baseMs = tonumber(ARGV[2])
local maxMs = tonumber(ARGV[3])
local ttlMs = tonumber(ARGV[4])
local shift = failures - 1
if shift < 0 then shift = 0 end
if shift > 6 then shift = 6 end
local delayMs = baseMs * (2 ^ shift)
if delayMs > maxMs then delayMs = maxMs end
local nextMs = nowMs + delayMs
redis.call('HSET', KEYS[1], 'next_retry_ms', string.format('%.0f', math.floor(nextMs)))
redis.call('PEXPIRE', KEYS[1], ttlMs)
return {failures, math.floor(nextMs)}
`)

type cloudConnectorBackoffState struct {
	consecutiveFailures int
	nextRetryAt         time.Time
}

// CloudConnectorScheduledSyncer is the narrow sync port invoked by CloudConnectorScheduler.
type CloudConnectorScheduledSyncer interface {
	SyncConnectorScheduled(ctx context.Context, conn *types.CloudKnowledgeConnector) error
}

// CloudConnectorScheduler polls enabled cloud connectors and triggers incremental sync when due.
type CloudConnectorScheduler struct {
	repo     *repository.CloudConnectorRepository
	syncer   CloudConnectorScheduledSyncer
	redis    *redis.Client
	interval time.Duration
	nowFn    func() time.Time

	inFlightMu     sync.Mutex
	inFlight       map[string]struct{}
	backoffMu      sync.Mutex
	backoff        map[string]cloudConnectorBackoffState
	maxConcurrency int

	startOnce sync.Once
	stopOnce  sync.Once
	runCtx    context.Context
	cancelRun context.CancelFunc
	stopCh    chan struct{}
	doneCh    chan struct{}
	started   atomic.Bool
}

// NewCloudConnectorScheduler creates a background periodic sync scheduler for cloud connectors.
func NewCloudConnectorScheduler(
	repo *repository.CloudConnectorRepository,
	syncer CloudConnectorScheduledSyncer,
	redisClient *redis.Client,
) *CloudConnectorScheduler {
	return &CloudConnectorScheduler{
		repo:           repo,
		syncer:         syncer,
		redis:          redisClient,
		interval:       defaultCloudConnectorPollInterval,
		nowFn:          time.Now,
		inFlight:       make(map[string]struct{}),
		backoff:        make(map[string]cloudConnectorBackoffState),
		maxConcurrency: cloudConnectorMaxConcurrency,
		stopCh:         make(chan struct{}),
		doneCh:         make(chan struct{}),
	}
}

// WithInterval overrides the poll interval (useful in fast unit tests).
func (s *CloudConnectorScheduler) WithInterval(d time.Duration) *CloudConnectorScheduler {
	if s != nil && d > 0 {
		s.interval = d
	}
	return s
}

func (s *CloudConnectorScheduler) now() time.Time {
	if s != nil && s.nowFn != nil {
		return s.nowFn()
	}
	return time.Now()
}

// IsConnectorDue reports whether an enabled connector is due for periodic sync at `now`.
func IsConnectorDue(conn *types.CloudKnowledgeConnector, now time.Time) bool {
	if conn == nil || !conn.Enabled {
		return false
	}
	if conn.LastSyncedAt == nil {
		return true
	}
	mins := conn.SyncIntervalMins
	if mins <= 0 {
		mins = 60
	}
	return !now.Before(conn.LastSyncedAt.Add(time.Duration(mins) * time.Minute))
}

// Start begins background polling until Stop/StopWithin or parent ctx cancellation.
func (s *CloudConnectorScheduler) Start(ctx context.Context) {
	if s == nil || s.repo == nil || s.syncer == nil {
		return
	}
	s.startOnce.Do(func() {
		if ctx == nil {
			ctx = context.Background()
		}
		s.runCtx, s.cancelRun = context.WithCancel(ctx)
		s.started.Store(true)
		go s.loop()
	})
}

// Stop stops background polling cleanly.
func (s *CloudConnectorScheduler) Stop() {
	s.StopWithin(0)
}

// StopWithin cancels any in-flight poll and waits up to timeout for the loop goroutine to exit.
func (s *CloudConnectorScheduler) StopWithin(timeout time.Duration) {
	if s == nil || !s.started.Load() {
		return
	}
	s.stopOnce.Do(func() {
		close(s.stopCh)
		if s.cancelRun != nil {
			s.cancelRun()
		}
	})
	if runtime.WaitFor(s.doneCh, timeout) {
		return
	}
	logger.Warnf(context.Background(), "[cloud-connector-scheduler] shutdown timed out after %s", timeout)
}

func (s *CloudConnectorScheduler) loop() {
	defer close(s.doneCh)
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case <-s.runCtx.Done():
			return
		case <-ticker.C:
			s.RunOnce(s.runCtx)
		}
	}
}

// RunOnce scans enabled connectors once and executes incremental sync for every due connector
// with bounded concurrency and exponential backoff for failing connectors (PROD-P2-05).
func (s *CloudConnectorScheduler) RunOnce(ctx context.Context) int {
	if s == nil || s.repo == nil || s.syncer == nil {
		return 0
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return 0
	}
	connectors, err := s.repo.ListEnabledConnectors(ctx)
	if err != nil {
		logger.Warnf(ctx, "[cloud-connector-scheduler] list enabled connectors failed: %v", err)
		return 0
	}
	now := s.now()
	due := make([]*types.CloudKnowledgeConnector, 0, len(connectors))
	for _, conn := range connectors {
		if !IsConnectorDue(conn, now) {
			continue
		}
		if s.isInBackoff(ctx, conn.ID, now) {
			continue
		}
		due = append(due, conn)
	}
	if len(due) == 0 {
		return 0
	}
	conc := s.maxConcurrency
	if conc <= 0 {
		conc = cloudConnectorMaxConcurrency
	}
	sem := make(chan struct{}, conc)
	var (
		wg  sync.WaitGroup
		ran atomic.Int64
	)
dispatchLoop:
	for _, conn := range due {
		if ctx.Err() != nil {
			break
		}
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			break dispatchLoop
		}
		if ctx.Err() != nil {
			<-sem
			break
		}
		leaseCtx, release, acquired := s.acquireConnectorLock(ctx, conn.ID)
		if !acquired {
			<-sem
			continue
		}
		wg.Add(1)
		go func(c *types.CloudKnowledgeConnector, lctx context.Context, rel func()) {
			defer wg.Done()
			defer func() { <-sem }()
			defer rel()
			defer func() {
				if rec := recover(); rec != nil {
					logger.Errorf(ctx, "[cloud-connector-scheduler] panic syncing connector %s (%s): %v\n%s",
						c.ID, c.Provider, rec, string(debug.Stack()))
				}
			}()
			runCtx, cancel := context.WithTimeout(lctx, cloudConnectorSyncRunTimeout)
			defer cancel()
			syncErr := s.syncer.SyncConnectorScheduled(runCtx, c)
			if errors.Is(context.Cause(lctx), redislock.ErrLockOwnershipLost) || ctx.Err() != nil {
				logger.Warnf(ctx, "[cloud-connector-scheduler] sync connector %s aborted due to "+
					"lock loss or shutdown (skipping shared backoff update)", c.ID)
				return
			}
			if syncErr != nil {
				s.recordFailureBackoff(ctx, c.ID, s.now())
				logger.Warnf(ctx, "[cloud-connector-scheduler] sync connector %s (%s) failed: %v",
					c.ID, c.Provider, syncErr)
				return
			}
			s.clearFailureBackoff(ctx, c.ID)
			ran.Add(1)
		}(conn, leaseCtx, release)
	}
	wg.Wait()
	return int(ran.Load())
}

func (s *CloudConnectorScheduler) setLocalBackoffLocked(id string, st cloudConnectorBackoffState, now time.Time) {
	if s.backoff == nil {
		s.backoff = make(map[string]cloudConnectorBackoffState)
	}
	if _, exists := s.backoff[id]; !exists && len(s.backoff) >= cloudConnectorMaxLocalBackoffKeys {
		for k, v := range s.backoff {
			if k != id && !now.Before(v.nextRetryAt) {
				delete(s.backoff, k)
			}
		}
		if len(s.backoff) >= cloudConnectorMaxLocalBackoffKeys {
			for k := range s.backoff {
				if k != id {
					delete(s.backoff, k)
					break
				}
			}
		}
	}
	s.backoff[id] = st
}

func (s *CloudConnectorScheduler) isInBackoff(ctx context.Context, id string, now time.Time) bool {
	if s.redis != nil {
		bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cloudConnectorRedisOpTimeout)
		vals, err := s.redis.HMGet(bctx, cloudConnectorBackoffKeyPrefix+id, "failures", "next_retry_ms").Result()
		cancel()
		if err == nil && len(vals) == 2 {
			if vals[0] == nil && vals[1] == nil {
				s.backoffMu.Lock()
				delete(s.backoff, id)
				s.backoffMu.Unlock()
				return false
			}
			if rawNext, ok := vals[1].(string); ok {
				if nextMs, pErr := strconv.ParseInt(rawNext, 10, 64); pErr == nil {
					var failures int
					if rawFail, okF := vals[0].(string); okF {
						if fVal, fErr := strconv.Atoi(rawFail); fErr == nil && fVal > 0 {
							failures = fVal
						}
					}
					s.backoffMu.Lock()
					s.setLocalBackoffLocked(id, cloudConnectorBackoffState{
						consecutiveFailures: failures,
						nextRetryAt:         time.UnixMilli(nextMs),
					}, now)
					s.backoffMu.Unlock()
					return now.UnixMilli() < nextMs
				}
			}
		} else if err == redis.Nil {
			s.backoffMu.Lock()
			delete(s.backoff, id)
			s.backoffMu.Unlock()
			return false
		} else if err != nil {
			logger.Warnf(ctx, "[cloud-connector-scheduler] redis backoff read failed for %s "+
				"(falling back to local): %v", id, err)
		}
	}
	s.backoffMu.Lock()
	defer s.backoffMu.Unlock()
	if st, ok := s.backoff[id]; ok && now.Before(st.nextRetryAt) {
		return true
	}
	return false
}

func (s *CloudConnectorScheduler) recordFailureBackoff(ctx context.Context, id string, now time.Time) {
	s.backoffMu.Lock()
	st := s.backoff[id]
	st.consecutiveFailures++
	shift := st.consecutiveFailures - 1
	if shift > 6 {
		shift = 6
	}
	delay := cloudConnectorBaseBackoff << shift
	if delay > cloudConnectorMaxBackoff {
		delay = cloudConnectorMaxBackoff
	}
	st.nextRetryAt = now.Add(delay)
	s.setLocalBackoffLocked(id, st, now)
	s.backoffMu.Unlock()

	if s.redis != nil {
		bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cloudConnectorRedisOpTimeout)
		res, err := cloudConnectorBackoffScript.Run(
			bctx,
			s.redis,
			[]string{cloudConnectorBackoffKeyPrefix + id},
			now.UnixMilli(),
			cloudConnectorBaseBackoff.Milliseconds(),
			cloudConnectorMaxBackoff.Milliseconds(),
			cloudConnectorBackoffTTL.Milliseconds(),
		).Int64Slice()
		cancel()
		if err != nil {
			logger.Warnf(ctx, "[cloud-connector-scheduler] redis backoff write failed for %s: %v", id, err)
			return
		}
		if len(res) == 2 {
			s.backoffMu.Lock()
			s.setLocalBackoffLocked(id, cloudConnectorBackoffState{
				consecutiveFailures: int(res[0]),
				nextRetryAt:         time.UnixMilli(res[1]),
			}, now)
			s.backoffMu.Unlock()
		}
	}
}

func (s *CloudConnectorScheduler) clearFailureBackoff(ctx context.Context, id string) {
	s.backoffMu.Lock()
	delete(s.backoff, id)
	s.backoffMu.Unlock()

	if s.redis != nil {
		bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cloudConnectorRedisOpTimeout)
		err := s.redis.Del(bctx, cloudConnectorBackoffKeyPrefix+id).Err()
		cancel()
		if err != nil {
			logger.Warnf(ctx, "[cloud-connector-scheduler] redis backoff clear failed for %s: %v", id, err)
		}
	}
}

func (s *CloudConnectorScheduler) acquireConnectorLock(ctx context.Context, id string) (context.Context, func(), bool) {
	s.inFlightMu.Lock()
	if _, busy := s.inFlight[id]; busy {
		s.inFlightMu.Unlock()
		return nil, nil, false
	}
	s.inFlight[id] = struct{}{}
	s.inFlightMu.Unlock()

	releaseLocal := func() {
		s.inFlightMu.Lock()
		delete(s.inFlight, id)
		s.inFlightMu.Unlock()
	}

	if s.redis != nil {
		lockKey := cloudConnectorLockKeyPrefix + id
		lease, ok, err := jobs.AcquireLease(ctx, s.redis, lockKey, cloudConnectorSyncRunTimeout, jobs.LockOptions{
			JobName:        "cloud-connector:" + id,
			Policy:         jobs.LockFailClosed,
			AcquireTimeout: cloudConnectorRedisOpTimeout,
			ReleaseTimeout: cloudConnectorRedisOpTimeout,
			EnableRenewal:  true,
		})
		if err != nil || !ok {
			releaseLocal()
			return nil, nil, false
		}
		return lease.Context(), func() {
			lease.Release()
			releaseLocal()
		}, true
	}
	return ctx, releaseLocal, true
}
