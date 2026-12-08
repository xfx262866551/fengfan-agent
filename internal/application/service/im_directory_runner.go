package service

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/runtime"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/redis/go-redis/v9"
)

// 任务189/A100（design D6 第 3 条）：泛化的三端 IM 通讯录定时同步。
//
// 与既有 `DingTalkDirectorySyncRunner` 的关系：后者保持不动（钉钉部署继续用它）；
// 本 runner 是"按渠道集合"的泛化版，只在启用多个渠道时使用。两者共用
// `IMOffboardAwareSyncer` 这一同步面，行为一致。
//
// 调度纪律（沿用钉钉 runner 的取舍）：
//   - 首批延迟 10 分钟避开启动潮；
//   - 单次运行 5 分钟超时；
//   - 失败只 WARN，下一个周期重试（同步是幂等的）。
type IMDirectorySyncRunner struct {
	syncers  map[string]IMOffboardAwareSyncer
	interval time.Duration
	// singleflight 与手动 trigger 共用同一把渠道级互斥（返工 P1-5①）。
	//
	// 没有它时，定时对账与管理员点"立即同步"可能同时跑同一渠道：
	// 两笔事务写同一批 tenant_members（SQLite/Postgres 都要抢锁），
	// 而且会把 org_changed 广播两次。共用 singleflight 后，后来者直接
	// 跳过（定时侧）或返回 409（手动侧）。
	singleflight *IMDirectorySyncSingleflight
	rdb          *redis.Client

	startOnce sync.Once
	stopOnce  sync.Once
	stopCh    chan struct{}
	doneCh    chan struct{}
	started   atomic.Bool
}

const (
	imDirectorySyncInterval     = 24 * time.Hour
	imDirectorySyncStartupDelay = 10 * time.Minute
	imDirectorySyncRunTimeout   = 5 * time.Minute
)

// NewIMDirectorySyncRunner 构造 runner（syncers 为空时休眠）。
func NewIMDirectorySyncRunner(syncers map[string]IMOffboardAwareSyncer) *IMDirectorySyncRunner {
	return &IMDirectorySyncRunner{
		syncers:  syncers,
		interval: imDirectorySyncInterval,
		stopCh:   make(chan struct{}),
		doneCh:   make(chan struct{}),
	}
}

// WithSingleflight 注入与手动 trigger 共用的渠道级互斥（返工 P1-5①）。
//
// nil 安全：未注入时行为与之前一致（仅定时侧串行）；容器总是注入，
// 因此生产路径上"定时 vs 手动"永不并发。
func (r *IMDirectorySyncRunner) WithSingleflight(
	sf *IMDirectorySyncSingleflight,
) *IMDirectorySyncRunner {
	if r == nil {
		return r
	}
	r.singleflight = sf
	return r
}

// WithRedisClient 注入可选 Redis 客户端用于跨副本同步状态快照持久化（PROD-P2-04）。
func (r *IMDirectorySyncRunner) WithRedisClient(rdb *redis.Client) *IMDirectorySyncRunner {
	if r == nil {
		return r
	}
	r.rdb = rdb
	return r
}

// Start 启动周期循环（多次调用是 no-op）。
func (r *IMDirectorySyncRunner) Start(ctx context.Context) {
	if r == nil || len(r.syncers) == 0 {
		return
	}
	r.startOnce.Do(func() {
		r.started.Store(true)
		logger.Infof(ctx, "[im-directory] starting reconciliation for %d provider(s): interval=%s",
			len(r.syncers), r.interval)
		go r.loop()
	})
}

// Stop 停止循环。
func (r *IMDirectorySyncRunner) Stop() { r.StopWithin(0) }

// StopWithin 带超时等待。
func (r *IMDirectorySyncRunner) StopWithin(timeout time.Duration) {
	if r == nil || !r.started.Load() {
		return
	}
	r.stopOnce.Do(func() { close(r.stopCh) })
	if runtime.WaitFor(r.doneCh, timeout) {
		return
	}
	logger.Warnf(context.Background(),
		"[im-directory] sync still running after %s; continuing shutdown", timeout)
}

func (r *IMDirectorySyncRunner) loop() {
	defer close(r.doneCh)
	startupTimer := time.NewTimer(imDirectorySyncStartupDelay)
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

// runOnce 依次跑所有已配置渠道（一个失败不影响其它渠道）。
func (r *IMDirectorySyncRunner) runOnce() {
	for provider, syncer := range r.syncers {
		if syncer == nil {
			continue
		}
		// 与手动 trigger 共用互斥：抢不到说明这一渠道正在同步，本轮跳过
		// （定时侧跳过比排队更好——下一个周期会再来，且此刻数据正在被写）。
		var release func()
		if r.singleflight != nil {
			release = r.singleflight.TryAcquire(provider)
			if release == nil {
				logger.Infof(context.Background(),
					"[im-directory] %s reconciliation skipped: another sync is running", provider)
				continue
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), imDirectorySyncRunTimeout)
		result, err := syncer.Sync(ctx)
		cancel()
		if release != nil {
			release()
		}
		if err != nil {
			// 任务189 返工(P1-1)：错误可能带含凭据的 URL，日志同样脱敏。
			redacted := secutils.RedactSecrets(err.Error())
			if r.rdb != nil {
				persistIMDirectorySyncStatus(r.rdb, provider, time.Now().UTC(), nil, redacted)
			}
			logger.Warnf(context.Background(),
				"[im-directory] %s reconciliation failed: %s", provider, redacted)
			continue
		}
		if r.rdb != nil {
			persistIMDirectorySyncStatus(r.rdb, provider, time.Now().UTC(), result, "")
		}
		logger.Infof(context.Background(),
			"[im-directory] %s reconciliation done: members(+%d/-%d) profiles=%d renamed=%d offboarded=%d",
			provider, result.MembershipsAdded, result.MembershipsRemoved,
			result.ProfilesUpdated, result.RenamedTenants, result.Offboarded)
	}
}

// ---------------------------------------------------------------------------
// trigger 服务（手动一键同步）
// ---------------------------------------------------------------------------

// IMDirectorySyncTriggerService 处理公司管理员的手动触发。
//
// 三件事按顺序做，缺一不可（requirements R6.3）：
//  1. 渠道白名单校验（防 `:provider` 路径注入到 SQL/逻辑）；
//  2. 单飞互斥（并发返回 `ErrIMSyncAlreadyRunning` → handler 映射 409）；
//  3. 写审计（谁在什么时候触发了哪个渠道）。
type IMDirectorySyncTriggerService struct {
	syncers      map[string]IMOffboardAwareSyncer
	singleflight *IMDirectorySyncSingleflight
	audit        imSSOAuditSink
	rdb          *redis.Client
}

// ErrIMSyncAlreadyRunning 表示同渠道已有同步在跑（handler 映射 409）。
var ErrIMSyncAlreadyRunning = errIMSyncAlreadyRunning{}

type errIMSyncAlreadyRunning struct{}

func (errIMSyncAlreadyRunning) Error() string { return "im sync already running for this provider" }

// NewIMDirectorySyncTriggerService 构造触发服务。
func NewIMDirectorySyncTriggerService(
	syncers map[string]IMOffboardAwareSyncer,
	singleflight *IMDirectorySyncSingleflight,
	audit imSSOAuditSink,
) *IMDirectorySyncTriggerService {
	return &IMDirectorySyncTriggerService{
		syncers: syncers, singleflight: singleflight, audit: audit,
	}
}

// WithRedisClient 注入可选 Redis 客户端用于跨副本同步状态快照持久化（PROD-P2-04）。
func (s *IMDirectorySyncTriggerService) WithRedisClient(rdb *redis.Client) *IMDirectorySyncTriggerService {
	if s == nil {
		return s
	}
	s.rdb = rdb
	return s
}

// Trigger 执行一次同步。provider 非法返回 `ErrOfficeInvalid`（handler 映射 400），
// 渠道未配置同样返回 `ErrOfficeInvalid`（对外不区分"参数错"与"未配置"，
// 避免暴露哪个渠道配了凭据）。
func (s *IMDirectorySyncTriggerService) Trigger(
	ctx context.Context, provider string, actorUserID string, tenantID uint64,
) (*IMDirectorySyncResultView, error) {
	provider = strings.TrimSpace(strings.ToLower(provider))
	if !IsValidIMDirectorySource(provider) {
		return nil, ErrOfficeInvalid
	}
	if s == nil {
		return nil, ErrOfficeInvalid
	}
	syncer, ok := s.syncers[provider]
	if !ok || syncer == nil {
		return nil, ErrOfficeInvalid
	}
	release := s.singleflight.TryAcquire(provider)
	if release == nil {
		return nil, ErrIMSyncAlreadyRunning
	}
	defer release()

	s.logTriggered(ctx, provider, actorUserID, tenantID)
	result, err := syncer.Sync(ctx)
	if err != nil {
		if s.rdb != nil {
			persistIMDirectorySyncStatus(s.rdb, provider, time.Now().UTC(), nil, secutils.RedactSecrets(err.Error()))
		}
		return nil, err
	}
	if s.rdb != nil {
		persistIMDirectorySyncStatus(s.rdb, provider, time.Now().UTC(), result, "")
	}
	return NewIMDirectorySyncResultView(provider, result), nil
}

// logTriggered 写一条触发审计（失败不阻断同步）。
//
// 只记"谁在什么时候触发了哪个渠道"，**不记凭据、不记同步内容**。
func (s *IMDirectorySyncTriggerService) logTriggered(
	ctx context.Context, provider, actorUserID string, tenantID uint64,
) {
	if s == nil || s.audit == nil {
		return
	}
	payload, err := json.Marshal(map[string]any{
		"provider": provider,
		"trigger":  "manual",
	})
	if err != nil {
		return
	}
	if err := s.audit.Log(ctx, &types.AuditLog{
		TenantID:    tenantID,
		ActorUserID: actorUserID,
		Action:      types.AuditActionIMSyncTriggered,
		TargetType:  "im_sync",
		TargetID:    provider,
		Outcome:     types.AuditOutcomeSuccess,
		Details:     types.JSON(payload),
	}); err != nil {
		logger.Warnf(ctx, "im sync trigger audit failed provider=%s: %v", provider, err)
	}
}
