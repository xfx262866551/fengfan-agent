package service

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/runtime"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// DingTalkDirectorySyncRunner 每日执行一次通讯录全量对账（任务6）：
// 部门→子租户、用户→账号+身份+成员、快照消失→回收事件与租户停用。
// 结构与 AuditLogRetentionRunner 对齐：bare Ticker；首批延迟 10 分钟避开启动潮。
type DingTalkDirectorySyncRunner struct {
	sync     DirectorySyncer
	interval time.Duration
	redis    *redis.Client

	startOnce sync.Once
	stopOnce  sync.Once
	stopCh    chan struct{}
	doneCh    chan struct{}
	started   atomic.Bool
}

const (
	directorySyncInterval     = 24 * time.Hour
	directorySyncStartupDelay = 10 * time.Minute
	directorySyncRunTimeout   = 5 * time.Minute
	directorySyncLockKey      = "weknora:dingtalk_directory:sync_lock"
	directorySyncLockTTL      = directorySyncRunTimeout + time.Minute
)

// WithRedisClient attaches an optional Redis client for multi-replica distributed locking.
func (r *DingTalkDirectorySyncRunner) WithRedisClient(rdb *redis.Client) *DingTalkDirectorySyncRunner {
	if r != nil {
		r.redis = rdb
	}
	return r
}

// NewDingTalkDirectorySyncRunner constructs the runner. A nil syncer keeps the
// runner dormant (credentials not configured).
func NewDingTalkDirectorySyncRunner(syncer DirectorySyncer) *DingTalkDirectorySyncRunner {
	return &DingTalkDirectorySyncRunner{
		sync:     syncer,
		interval: directorySyncInterval,
		stopCh:   make(chan struct{}),
		doneCh:   make(chan struct{}),
	}
}

// Start spins up the daily loop; multiple calls are a no-op.
func (r *DingTalkDirectorySyncRunner) Start(ctx context.Context) {
	if r == nil || r.sync == nil {
		return
	}
	r.startOnce.Do(func() {
		r.started.Store(true)
		logger.Infof(ctx, "[dingtalk-directory] starting daily reconciliation: interval=%s", r.interval)
		go r.loop()
	})
}

// Stop signals the loop to exit; StopWithin bounds the wait.
func (r *DingTalkDirectorySyncRunner) Stop() { r.StopWithin(0) }

// StopWithin is Stop with a timeout (0 = wait forever).
func (r *DingTalkDirectorySyncRunner) StopWithin(timeout time.Duration) {
	if r == nil || !r.started.Load() {
		return
	}
	r.stopOnce.Do(func() { close(r.stopCh) })
	if runtime.WaitFor(r.doneCh, timeout) {
		return
	}
	logger.Warnf(context.Background(),
		"[dingtalk-directory] sync still running after %s; continuing shutdown", timeout)
}

func (r *DingTalkDirectorySyncRunner) loop() {
	defer close(r.doneCh)
	startupTimer := time.NewTimer(directorySyncStartupDelay)
	defer startupTimer.Stop()
	select {
	case <-startupTimer.C:
	case <-r.stopCh:
		return
	}
	r.runOnce()
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			r.runOnce()
		case <-r.stopCh:
			return
		}
	}
}

// runOnce runs one full reconciliation. Failures log WARN and retry next day.
func (r *DingTalkDirectorySyncRunner) runOnce() {
	ctx, cancel := context.WithTimeout(context.Background(), directorySyncRunTimeout)
	defer cancel()

	if r.redis != nil {
		token := uuid.NewString()
		acquired, lockErr := r.redis.SetNX(ctx, directorySyncLockKey, token, directorySyncLockTTL).Result()
		if lockErr != nil {
			logger.Warnf(ctx, "[dingtalk-directory] acquire redis lock failed (skipping cycle): %v", lockErr)
			return
		}
		if !acquired {
			logger.Infof(ctx, "[dingtalk-directory] reconciliation skipped: lock held by peer replica")
			return
		}
		defer func() {
			relCtx, relCancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer relCancel()
			_ = releaseRedisLockScript.Run(relCtx, r.redis, []string{directorySyncLockKey}, token).Err()
		}()
	}

	res, err := r.sync.Sync(ctx)
	if err != nil {
		logger.Warnf(ctx, "[dingtalk-directory] reconciliation failed: %v", err)
		return
	}
	logger.Infof(ctx,
		"[dingtalk-directory] reconciliation done: tenants(+%d/~%d/-%d) users(+%d) identities(%d) members(+%d/-%d) warnings=%d",
		res.TenantsCreated, res.TenantsUpdated, res.TenantsDeactivated,
		res.UsersCreated, res.IdentitiesUpserted,
		res.MembershipsAdded, res.MembershipsRemoved, len(res.Warnings))
}
