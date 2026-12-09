package service

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Tencent/WeKnora/internal/jobs"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/runtime"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/redis/go-redis/v9"
)

// GrantExpirySettler 是借调/分享授权到期结算的窄接口（任务165/A56 / 任务174）。
// 独立成窄接口：既避免改动 KBBorrowService 公共接口导致全仓测试 stub 编译失败，
// 也让容器装配期走强类型直接调用而不是匿名断言。
type GrantExpirySettler interface {
	SettleExpiredGrants(ctx context.Context) (int, error)
}

type grantExpirySettler = GrantExpirySettler

// AuthTokenExpiryCleaner 是认证令牌定期清理的窄接口（#29）。
type AuthTokenExpiryCleaner interface {
	CleanupExpiredAuthTokens(ctx context.Context) (int64, error)
}

// EnterpriseRetentionRunner 企业平台后台定期清理（runbook 定期任务）：
//  1. 会话消息超 180 天清理（A15；审计表不受影响——业务与审计分离）；
//  2. 会话级临时文件 TTL 到期清理（A20；ephemeral 为 nil 时跳过）；
//  3. 审批授权过期翻转（A3；approved 且 expires_at 已过 → expired）；
//  4. 借调/分享授权到期主动结算 + 站内通知（A56/A58；settler 为 nil 时跳过）。
//
// 结构与 AuditLogRetentionRunner 对齐：bare time.Ticker，无 cron/asynq；
// 首轮延迟到启动后 10 分钟，避免与迁移/首批流量竞争。
type EnterpriseRetentionRunner struct {
	sessions  *SessionHistoryService
	ephemeral *EphemeralFileService
	requests  interfaces.KBAccessRequestRepository
	interval  time.Duration
	// grants 是任务165 新增的可选装配项：不改 NewEnterpriseRetentionRunner
	// 签名（既有单测不受影响），由 container 通过 SetGrantExpirySettler 注入。
	grants grantExpirySettler
	// authTokens 是工单 #29 新增的过期/吊销令牌清理可选装配项。
	authTokens AuthTokenExpiryCleaner
	// logPartitions 是 P2-05 的月度日志归档分区预建与过期清理器。
	logPartitions *LogPartitionManager
	rdb           *redis.Client

	startOnce sync.Once
	stopOnce  sync.Once
	stopCh    chan struct{}
	doneCh    chan struct{}
	started   atomic.Bool
}

// SessionHistoryRetentionDays 会话消息保留天数（design.md：≥180 天）。
const SessionHistoryRetentionDays = 180

const (
	enterpriseRetentionInterval     = 24 * time.Hour
	enterpriseRetentionStartupDelay = 10 * time.Minute
	enterpriseRetentionRunTimeout   = 30 * time.Second
)

// NewEnterpriseRetentionRunner constructs the runner. sessions is required;
// ephemeral and requests may be nil (features disabled).
func NewEnterpriseRetentionRunner(
	sessions *SessionHistoryService,
	ephemeral *EphemeralFileService,
	requests interfaces.KBAccessRequestRepository,
) *EnterpriseRetentionRunner {
	return &EnterpriseRetentionRunner{
		sessions:  sessions,
		ephemeral: ephemeral,
		requests:  requests,
		interval:  enterpriseRetentionInterval,
		stopCh:    make(chan struct{}),
		doneCh:    make(chan struct{}),
	}
}

// SetGrantExpirySettler wires the borrow/share grant expiry sweep (任务165/A56).
// Nil is a no-op, so callers can pass a bare interface assertion result.
func (r *EnterpriseRetentionRunner) SetGrantExpirySettler(s grantExpirySettler) {
	if r == nil {
		return
	}
	r.grants = s
}

// SetAuthTokenCleaner wires the daily auth_tokens cleanup (#29).
func (r *EnterpriseRetentionRunner) SetAuthTokenCleaner(c AuthTokenExpiryCleaner) {
	if r == nil {
		return
	}
	r.authTokens = c
}

// SetLogPartitionManager wires monthly log partition pre-creation and expiry drops (P2-05).
func (r *EnterpriseRetentionRunner) SetLogPartitionManager(m *LogPartitionManager) {
	if r == nil {
		return
	}
	r.logPartitions = m
}

// WithRedisClient injects an optional Redis client to serialize sweeps across replicas.
func (r *EnterpriseRetentionRunner) WithRedisClient(rdb *redis.Client) *EnterpriseRetentionRunner {
	if r == nil {
		return r
	}
	r.rdb = rdb
	return r
}

// Start spins up the background goroutine; multiple calls are a no-op.
func (r *EnterpriseRetentionRunner) Start(ctx context.Context) {
	if r == nil || r.sessions == nil {
		return
	}
	r.startOnce.Do(func() {
		r.started.Store(true)
		logger.Infof(ctx,
			"[enterprise-retention] starting daily sweep: session_days=%d interval=%s",
			SessionHistoryRetentionDays, r.interval)
		go r.loop()
	})
}

// Stop signals the loop to exit and waits up to timeout (0 = wait forever).
func (r *EnterpriseRetentionRunner) Stop() { r.StopWithin(0) }

// StopWithin is Stop with a bound; a running sweep may outlive the timeout.
func (r *EnterpriseRetentionRunner) StopWithin(timeout time.Duration) {
	if r == nil || !r.started.Load() {
		return
	}
	r.stopOnce.Do(func() { close(r.stopCh) })
	if runtime.WaitFor(r.doneCh, timeout) {
		return
	}
	logger.Warnf(context.Background(),
		"[enterprise-retention] sweep still running after %s; continuing shutdown", timeout)
}

// loop runs the sweep cadence with a fresh background context per iteration.
func (r *EnterpriseRetentionRunner) loop() {
	defer close(r.doneCh)
	startupTimer := time.NewTimer(enterpriseRetentionStartupDelay)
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

const enterpriseRetentionLockKey = "weknora:enterprise_retention:sweep_lock"

// runOnce performs one sweep of all retention stores. Errors are WARN, not ERROR:
// the rows simply wait one more day.
func (r *EnterpriseRetentionRunner) runOnce() {
	_, _ = jobs.TryRunLocked(
		context.Background(),
		r.rdb,
		enterpriseRetentionLockKey,
		10*time.Minute,
		jobs.LockOptions{
			JobName:       "enterprise-retention",
			Policy:        jobs.LockFailClosed,
			EnableRenewal: true,
		},
		func(lockCtx context.Context) error {
			runPhase := func(fn func(ctx context.Context)) {
				ctx, cancel := context.WithTimeout(lockCtx, enterpriseRetentionRunTimeout)
				defer cancel()
				fn(ctx)
			}

			runPhase(func(ctx context.Context) {
				if deleted, err := r.sessions.RetentionSweep(ctx, SessionHistoryRetentionDays); err != nil {
					logger.Warnf(ctx,
						"[enterprise-retention] session history sweep failed: days=%d err=%v",
						SessionHistoryRetentionDays, err)
				} else {
					logger.Infof(ctx,
						"[enterprise-retention] session history sweep done: days=%d deleted=%d",
						SessionHistoryRetentionDays, deleted)
				}
			})

			if r.ephemeral != nil {
				runPhase(func(ctx context.Context) {
					if deleted, err := r.ephemeral.SweepExpired(ctx); err != nil {
						logger.Warnf(ctx, "[enterprise-retention] ephemeral files sweep failed: err=%v", err)
					} else if deleted > 0 {
						logger.Infof(ctx, "[enterprise-retention] ephemeral files sweep done: deleted=%d", deleted)
					}
				})
			}

			if r.requests != nil {
				runPhase(func(ctx context.Context) {
					if expired, err := r.requests.ExpireSweep(ctx, time.Now()); err != nil {
						logger.Warnf(ctx, "[enterprise-retention] access grant expiry sweep failed: err=%v", err)
					} else if expired > 0 {
						logger.Infof(ctx, "[enterprise-retention] access grant expiry sweep done: expired=%d", expired)
					}
				})
			}

			// 借调/分享授权到期主动结算（任务165/A56）。
			if r.grants != nil {
				runPhase(func(ctx context.Context) {
					if expired, err := r.grants.SettleExpiredGrants(ctx); err != nil {
						logger.Warnf(ctx, "[enterprise-retention] borrow grant expiry sweep failed: err=%v", err)
					} else if expired > 0 {
						logger.Infof(ctx, "[enterprise-retention] borrow grant expiry sweep done: expired=%d", expired)
					}
				})
			}

			// 工单 #29：每日清理已吊销或已过期超过 7 天的认证令牌。
			if r.authTokens != nil {
				runPhase(func(ctx context.Context) {
					if deleted, err := r.authTokens.CleanupExpiredAuthTokens(ctx); err != nil {
						logger.Warnf(ctx, "[enterprise-retention] auth token cleanup failed: err=%v", err)
					} else if deleted > 0 {
						logger.Infof(ctx, "[enterprise-retention] auth token cleanup done: deleted=%d", deleted)
					}
				})
			}

			// P2-05：每日预建当月/下月日志归档分区并按保留月数 O(1) 清理过期分区。
			if r.logPartitions != nil {
				runPhase(func(ctx context.Context) {
					if ensured, err := r.logPartitions.EnsureUpcomingPartitions(ctx); err != nil {
						logger.Warnf(ctx, "[enterprise-retention] log partition maintenance failed: err=%v", err)
					} else if len(ensured) > 0 {
						logger.Infof(ctx, "[enterprise-retention] log partitions ensured: count=%d", len(ensured))
					}
				})
			}
			return nil
		},
	)
}
