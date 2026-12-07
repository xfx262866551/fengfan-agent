package service

import (
	"context"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// 提醒阈值默认值（tasks.md 任务5：24h 提醒 / 72h 升级）。
const (
	DefaultRemindAfter   = 24 * time.Hour
	DefaultEscalateAfter = 72 * time.Hour
)

// 提醒级别常量（与仓储 MarkReminder 的 level 对应）。
const (
	ReminderLevelRemind   = "remind_24h"
	ReminderLevelEscalate = "escalate_72h"
)

// reminderSweepInterval：两次 sweep 的间隔。审批是小时级时敏项，
// 30 分钟一轮足以保证 24h/72h 阈值误差在半小时内。
const reminderSweepInterval = 30 * time.Minute

// LogKBAccssNotifier 是通知端口的日志实现：M2 渠道推送（钉钉/飞书/企微）
// 尚未接入企业应用权限时，只记日志并视为已推送（防重标记照常写入）。
// 生产接入 IM 推送后替换此实现即可，runner 无需改动。
type LogKBAccssNotifier struct{}

// NotifyKBAccssReminder records the reminder at INFO level.
func (LogKBAccssNotifier) NotifyKBAccssReminder(
	ctx context.Context, req *types.KBAccessRequest, level string,
) error {
	logger.Infof(ctx,
		"[kb-access-reminder] request=%s kb=%s requester=%s level=%s (IM 推送待接线)",
		req.ID, req.KnowledgeBaseID, req.RequesterUserID, level)
	return nil
}

// KBAccssReminderRunner sweeps pending KB access requests and pushes the
// 24h reminder / 72h escalation via KBAccssNotifier (渠道推送在 M2 接线，
// 本 Runner 只负责判定与防重)。模式对齐 AuditLogRetentionRunner：
// 自包含 goroutine + Ticker，无 cron 依赖。
type KBAccssReminderRunner struct {
	store         interfaces.KBAccssReminderStore
	notifier      interfaces.KBAccssNotifier
	remindAfter   time.Duration
	escalateAfter time.Duration
	interval      time.Duration
	now           func() time.Time
	rdb           *redis.Client
	// deprecated reports whether the table this runner sweeps is retired.
	// PRD 8-47 停用 kb_access_requests 后，组织架构一旦开启，这里每 30 分钟
	// 扫的就是一张永远没有新行的废弃表——只剩 deliver=false 的空转日志。
	// nil（未注入）或返回 false 时保持原有扫描行为。
	deprecated func(context.Context) bool

	startOnce sync.Once
	stopOnce  sync.Once
	stopCh    chan struct{}
	doneCh    chan struct{}
	started   bool
}

// NewKBAccssReminderRunner constructs the runner with production defaults.
func NewKBAccssReminderRunner(store interfaces.KBAccssReminderStore, notifier interfaces.KBAccssNotifier) *KBAccssReminderRunner {
	return &KBAccssReminderRunner{
		store:         store,
		notifier:      notifier,
		remindAfter:   DefaultRemindAfter,
		escalateAfter: DefaultEscalateAfter,
		interval:      reminderSweepInterval,
		now:           time.Now,
		stopCh:        make(chan struct{}),
		doneCh:        make(chan struct{}),
	}
}

// WithThresholds overrides the 24h/72h thresholds (tests / config tuning).
func (r *KBAccssReminderRunner) WithThresholds(remindAfter, escalateAfter time.Duration) *KBAccssReminderRunner {
	r.remindAfter, r.escalateAfter = remindAfter, escalateAfter
	return r
}

// WithClock overrides the clock (tests).
func (r *KBAccssReminderRunner) WithClock(now func() time.Time) *KBAccssReminderRunner {
	r.now = now
	return r
}

// WithRedisClient injects an optional Redis client so multi-replica deployments
// coordinate via a SetNX sweep lock and never fire duplicate reminder alerts (PROD-P2-05).
func (r *KBAccssReminderRunner) WithRedisClient(rdb *redis.Client) *KBAccssReminderRunner {
	if r == nil {
		return r
	}
	r.rdb = rdb
	return r
}

// WithOrgStructureChecker marks the swept table as retired once the org
// structure switch is on (PRD 8-47：kb_access_requests 已停用，审批走
// kb_access_grants)。返回 true 时本轮直接跳过——不再每 30 分钟查一次
// 永远不会产生新行的废弃表、打 deliver=false 的空转日志。
//
// 未注入该 checker 时行为与改动前完全一致（老部署/单测不受影响）。
func (r *KBAccssReminderRunner) WithOrgStructureChecker(deprecated func(context.Context) bool) *KBAccssReminderRunner {
	r.deprecated = deprecated
	return r
}

// sweepsDeprecatedTable reports whether this round should be skipped because
// the underlying table is retired in the current deployment mode.
func (r *KBAccssReminderRunner) sweepsDeprecatedTable(ctx context.Context) bool {
	return r.deprecated != nil && r.deprecated(ctx)
}

// Start launches the sweep goroutine; Stop halts it and waits for exit.
func (r *KBAccssReminderRunner) Start() {
	r.startOnce.Do(func() {
		r.started = true
		go func() {
			defer close(r.doneCh)
			ticker := time.NewTicker(r.interval)
			defer ticker.Stop()
			for {
				select {
				case <-r.stopCh:
					return
				case <-ticker.C:
					r.safeSweep(context.Background())
				}
			}
		}()
	})
}

func (r *KBAccssReminderRunner) safeSweep(ctx context.Context) {
	defer func() {
		if p := recover(); p != nil {
			logger.Errorf(ctx, "[kb_access_reminder] sweep panic recovered: %v", p)
		}
	}()
	r.Sweep(ctx)
}

// Stop halts the sweep goroutine and blocks until it exits. Safe to call
// without Start (no-op) or multiple times.
func (r *KBAccssReminderRunner) Stop() {
	r.stopOnce.Do(func() {
		if r.started {
			close(r.stopCh)
			<-r.doneCh
		}
	})
}

// reminderDecision computes the action for one pending request.
// 返回 level（"" = 本轮不动它）与原因。
func reminderDecision(req *types.KBAccessRequest, now time.Time, remindAfter, escalateAfter time.Duration) string {
	if req.Status != string(types.KBAccessRequestPending) {
		return ""
	}
	age := now.Sub(req.CreatedAt)
	if age >= escalateAfter && req.Escalate72hSentAt == nil {
		return ReminderLevelEscalate
	}
	if age >= remindAfter && req.Remind24hSentAt == nil {
		return ReminderLevelRemind
	}
	return ""
}

// Sweep runs one pass: list candidates, push reminders, mark stages.
// 通知失败的行不标记（下一轮重试）；标记失败的行记日志（下轮被守卫拦住，不会重复发送）。
//
// 组织架构开启时该表已废弃（PRD 8-47），直接返回 0/0 且**不查询仓储**——
// 负对照单测据此断言查询次数为 0。
func (r *KBAccssReminderRunner) Sweep(ctx context.Context) (reminded, escalated int) {
	if r.sweepsDeprecatedTable(ctx) {
		return 0, 0
	}
	if r.rdb != nil {
		const lockKey = "weknora:kb_access_reminder:sweep_lock"
		token := uuid.NewString()
		lockCtx, lockCancel := context.WithTimeout(ctx, 2*time.Second)
		acquired, lockErr := r.rdb.SetNX(lockCtx, lockKey, token, 5*time.Minute).Result()
		lockCancel()
		if lockErr != nil {
			logger.Warnf(ctx, "kb access reminder sweep: redis lock error (continuing locally): %v", lockErr)
		} else if !acquired {
			logger.Infof(ctx, "kb access reminder sweep: skipped (another replica holds lock)")
			return 0, 0
		} else {
			defer func() {
				relCtx, relCancel := context.WithTimeout(context.Background(), 2*time.Second)
				_ = redisCASUnlockScript.Run(relCtx, r.rdb, []string{lockKey}, token).Err()
				relCancel()
			}()
		}
	}
	now := r.now()
	rows, err := r.store.ListPendingForReminder(ctx, now, r.remindAfter, r.escalateAfter)
	if err != nil {
		logger.Errorf(ctx, "kb access reminder sweep: list failed: %v", err)
		return 0, 0
	}
	for _, req := range rows {
		level := reminderDecision(req, now, r.remindAfter, r.escalateAfter)
		if level == "" {
			continue
		}
		if notifyErr := r.notifier.NotifyKBAccssReminder(ctx, req, level); notifyErr != nil {
			logger.Errorf(ctx, "kb access reminder push failed (will retry): request_id=%s level=%s err=%v",
				req.ID, level, notifyErr)
			continue
		}
		if markErr := r.store.MarkReminder(ctx, req.ID, level, now); markErr != nil {
			logger.Errorf(ctx, "kb access reminder mark failed: request_id=%s level=%s err=%v",
				req.ID, level, markErr)
			continue
		}
		if level == ReminderLevelEscalate {
			escalated++
		} else {
			reminded++
		}
	}
	return reminded, escalated
}
