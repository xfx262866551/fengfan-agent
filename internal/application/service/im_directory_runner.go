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
		ctx, cancel := context.WithTimeout(context.Background(), imDirectorySyncRunTimeout)
		result, err := syncer.Sync(ctx)
		cancel()
		if err != nil {
			logger.Warnf(context.Background(),
				"[im-directory] %s reconciliation failed: %v", provider, err)
			continue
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
		return nil, err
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
