package service

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/common/redislock"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/runtime"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	defaultCloudConnectorPollInterval = 1 * time.Minute
	cloudConnectorSyncRunTimeout      = 5 * time.Minute
	cloudConnectorLockKeyPrefix       = "weknora:cloud_connector:sync_lock:"
	cloudConnectorMaxConcurrency      = 4
	cloudConnectorBaseBackoff         = 2 * time.Minute
	cloudConnectorMaxBackoff          = 60 * time.Minute
)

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
	repo       *repository.CloudConnectorRepository
	syncer     CloudConnectorScheduledSyncer
	redis      *redis.Client
	interval   time.Duration
	nowFn      func() time.Time
	instanceID string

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
		instanceID:     uuid.NewString(),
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
		if s.isInBackoff(conn.ID, now) {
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
	for _, conn := range due {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			break
		}
		if ctx.Err() != nil {
			<-sem
			break
		}
		release, acquired := s.acquireConnectorLock(ctx, conn.ID)
		if !acquired {
			<-sem
			continue
		}
		wg.Add(1)
		go func(c *types.CloudKnowledgeConnector, rel func()) {
			defer wg.Done()
			defer func() { <-sem }()
			defer rel()
			runCtx, cancel := context.WithTimeout(ctx, cloudConnectorSyncRunTimeout)
			syncErr := s.syncer.SyncConnectorScheduled(runCtx, c)
			cancel()
			if syncErr != nil {
				s.recordFailureBackoff(c.ID, s.now())
				logger.Warnf(ctx, "[cloud-connector-scheduler] sync connector %s (%s) failed: %v",
					c.ID, c.Provider, syncErr)
				return
			}
			s.clearFailureBackoff(c.ID)
			ran.Add(1)
		}(conn, release)
	}
	wg.Wait()
	return int(ran.Load())
}

func (s *CloudConnectorScheduler) isInBackoff(id string, now time.Time) bool {
	s.backoffMu.Lock()
	defer s.backoffMu.Unlock()
	if st, ok := s.backoff[id]; ok && now.Before(st.nextRetryAt) {
		return true
	}
	return false
}

func (s *CloudConnectorScheduler) recordFailureBackoff(id string, now time.Time) {
	s.backoffMu.Lock()
	defer s.backoffMu.Unlock()
	if s.backoff == nil {
		s.backoff = make(map[string]cloudConnectorBackoffState)
	}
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
	s.backoff[id] = st
}

func (s *CloudConnectorScheduler) clearFailureBackoff(id string) {
	s.backoffMu.Lock()
	defer s.backoffMu.Unlock()
	delete(s.backoff, id)
}

func (s *CloudConnectorScheduler) acquireConnectorLock(ctx context.Context, id string) (func(), bool) {
	s.inFlightMu.Lock()
	if _, busy := s.inFlight[id]; busy {
		s.inFlightMu.Unlock()
		return nil, false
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
		token := s.instanceID + ":" + uuid.NewString()
		lctx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
		ok, err := redislock.TryAcquire(lctx, s.redis, lockKey, token, cloudConnectorSyncRunTimeout)
		cancel()
		if err != nil {
			logger.Warnf(ctx, "[cloud-connector-scheduler] redis lock error (fail-closed) for %s: %v", id, err)
			releaseLocal()
			return nil, false
		}
		if !ok {
			releaseLocal()
			return nil, false
		}
		return func() {
			rctx, rcancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
			_, _ = redislock.Release(rctx, s.redis, lockKey, token)
			rcancel()
			releaseLocal()
		}, true
	}
	return releaseLocal, true
}
