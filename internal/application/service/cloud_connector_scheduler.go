package service

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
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
)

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

	inFlightMu sync.Mutex
	inFlight   map[string]struct{}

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
		repo:       repo,
		syncer:     syncer,
		redis:      redisClient,
		interval:   defaultCloudConnectorPollInterval,
		nowFn:      time.Now,
		instanceID: uuid.NewString(),
		inFlight:   make(map[string]struct{}),
		stopCh:     make(chan struct{}),
		doneCh:     make(chan struct{}),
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

// RunOnce scans enabled connectors once and executes incremental sync for every due connector.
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
	ran := 0
	for _, conn := range connectors {
		if ctx.Err() != nil {
			break
		}
		if !IsConnectorDue(conn, now) {
			continue
		}
		release, acquired := s.acquireConnectorLock(ctx, conn.ID)
		if !acquired {
			continue
		}
		runCtx, cancel := context.WithTimeout(ctx, cloudConnectorSyncRunTimeout)
		syncErr := s.syncer.SyncConnectorScheduled(runCtx, conn)
		cancel()
		release()
		if syncErr != nil {
			logger.Warnf(ctx, "[cloud-connector-scheduler] sync connector %s (%s) failed: %v",
				conn.ID, conn.Provider, syncErr)
			continue
		}
		ran++
	}
	return ran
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
		lctx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
		ok, err := s.redis.SetNX(lctx, lockKey, s.instanceID, cloudConnectorSyncRunTimeout).Result()
		cancel()
		if err == nil && !ok {
			releaseLocal()
			return nil, false
		}
		return func() {
			rctx, rcancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
			val, gErr := s.redis.Get(rctx, lockKey).Result()
			if gErr == nil && val == s.instanceID {
				_ = s.redis.Del(rctx, lockKey).Err()
			}
			rcancel()
			releaseLocal()
		}, true
	}
	return releaseLocal, true
}
