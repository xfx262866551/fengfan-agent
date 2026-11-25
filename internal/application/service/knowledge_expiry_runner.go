package service

import (
	"context"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// 任务156/A82：文档有效期生命周期治理。
//
// 硬约束（防坑 #2）：本文件**不删任何文档**。到期只产生提醒，
// 是否下架/续期/删除由管理员人工决定。想加自动删除时先回来读这段注释。

// 提醒分级常量（与前端展示、日志对齐）。
const (
	ExpiryLevelExpired  = "expired"
	ExpiryLevelUpcoming = "upcoming"
)

const (
	// DefaultExpiryUpcomingWindow 是「即将到期」的提前量（指令要求 7 天）。
	DefaultExpiryUpcomingWindow = 7 * 24 * time.Hour
	// expirySweepInterval 是两轮扫描的间隔。有效期是天级粒度，每日一轮足够，
	// 且与「同一文档只提醒一次」配合不会刷屏。
	expirySweepInterval = 24 * time.Hour
)

// ExpiryNotifier 是有效期提醒的投递端口。
// 与 KB 审批提醒一致：未接入 IM 渠道时用日志实现，明确标注 deliver=false，
// 不假装已送达。
type ExpiryNotifier interface {
	NotifyKnowledgeExpiry(
		ctx context.Context, tenantID uint64, level string, docs []*types.Knowledge,
	) error
}

// LogExpiryNotifier 是 ExpiryNotifier 的日志实现。
type LogExpiryNotifier struct{}

// NotifyKnowledgeExpiry logs the batch instead of pushing it.
func (LogExpiryNotifier) NotifyKnowledgeExpiry(
	ctx context.Context, tenantID uint64, level string, docs []*types.Knowledge,
) error {
	for _, doc := range docs {
		if doc == nil {
			continue
		}
		logger.Infof(ctx,
			"[knowledge-expiry] tenant=%d knowledge=%s title=%q expires_at=%s level=%s deliver=false (IM 渠道未接入)",
			tenantID, doc.ID, doc.Title, formatExpiry(doc.ExpiresAt), level)
	}
	return nil
}

func formatExpiry(ts *time.Time) string {
	if ts == nil {
		return "never"
	}
	return ts.UTC().Format(time.RFC3339)
}

// KnowledgeExpiryRunner 每日扫出「已过期」与「7 天内到期」两类文档并提醒管理员。
// 模式对齐 KBAccssReminderRunner：自包含 goroutine + Ticker，无 cron 依赖。
type KnowledgeExpiryRunner struct {
	repo     interfaces.KnowledgeExpiryRepository
	notifier ExpiryNotifier
	// members 用于解析每个租户的管理员收件人（与审批提醒同一端口）。
	members  ReminderRecipientResolver
	upcoming time.Duration
	interval time.Duration
	now      func() time.Time

	startOnce sync.Once
	stopOnce  sync.Once
	stopCh    chan struct{}
	doneCh    chan struct{}
	started   bool
}

// NewKnowledgeExpiryRunner constructs the runner with production defaults.
func NewKnowledgeExpiryRunner(
	repo interfaces.KnowledgeExpiryRepository,
	notifier ExpiryNotifier,
	members ReminderRecipientResolver,
) *KnowledgeExpiryRunner {
	return &KnowledgeExpiryRunner{
		repo:     repo,
		notifier: notifier,
		members:  members,
		upcoming: DefaultExpiryUpcomingWindow,
		interval: expirySweepInterval,
		now:      time.Now,
		stopCh:   make(chan struct{}),
		doneCh:   make(chan struct{}),
	}
}

// WithUpcomingWindow overrides the "about to expire" lead time (tests/config).
func (r *KnowledgeExpiryRunner) WithUpcomingWindow(window time.Duration) *KnowledgeExpiryRunner {
	r.upcoming = window
	return r
}

// WithInterval overrides the sweep interval (tests).
func (r *KnowledgeExpiryRunner) WithInterval(interval time.Duration) *KnowledgeExpiryRunner {
	r.interval = interval
	return r
}

// WithClock overrides the clock (tests).
func (r *KnowledgeExpiryRunner) WithClock(now func() time.Time) *KnowledgeExpiryRunner {
	r.now = now
	return r
}

// Start launches the sweep goroutine; Stop halts it and waits for exit.
func (r *KnowledgeExpiryRunner) Start() {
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
					r.Sweep(context.Background())
				}
			}
		}()
	})
}

// Stop halts the sweep goroutine and blocks until it exits. Safe to call
// without Start (no-op) or multiple times.
func (r *KnowledgeExpiryRunner) Stop() {
	r.stopOnce.Do(func() {
		if r.started {
			close(r.stopCh)
			<-r.doneCh
		}
	})
}

// ExpirySweepResult 是一轮扫描的统计（便于测试与日志）。
type ExpirySweepResult struct {
	Expired   int
	Upcoming  int
	Notified  int
	Tenants   int
	Truncated bool
}

// ExpiryClassification 把文档分成「已过期」与「即将到期」两类。
// 已过期优先：一篇 3 天前过期的文档只算过期，不重复算即将到期。
func ExpiryClassification(doc *types.Knowledge, now time.Time, upcoming time.Duration) string {
	if doc == nil || doc.ExpiresAt == nil {
		return ""
	}
	if !doc.ExpiresAt.After(now) {
		return ExpiryLevelExpired
	}
	if !doc.ExpiresAt.After(now.Add(upcoming)) {
		return ExpiryLevelUpcoming
	}
	return ""
}

// Sweep runs one pass: classify due documents, group by tenant, notify, mark.
//
// 投递失败的文档不写标记（下一轮重试）；标记失败的记日志（下一轮可能重复
// 提醒一次，但这比"漏提醒"风险低）。
func (r *KnowledgeExpiryRunner) Sweep(ctx context.Context) ExpirySweepResult {
	var result ExpirySweepResult
	if r.repo == nil || r.notifier == nil {
		return result
	}
	now := r.now()
	docs, err := r.repo.ListDueExpiry(ctx, now, r.upcoming, false, 500)
	if err != nil {
		logger.Errorf(ctx, "knowledge expiry sweep: list failed: %v", err)
		return result
	}

	type bucket struct {
		level string
		docs  []*types.Knowledge
	}
	byTenant := map[uint64]map[string][]*types.Knowledge{}
	for _, doc := range docs {
		level := ExpiryClassification(doc, now, r.upcoming)
		if level == "" {
			continue
		}
		if level == ExpiryLevelExpired {
			result.Expired++
		} else {
			result.Upcoming++
		}
		if byTenant[doc.TenantID] == nil {
			byTenant[doc.TenantID] = map[string][]*types.Knowledge{}
		}
		byTenant[doc.TenantID][level] = append(byTenant[doc.TenantID][level], doc)
	}

	for tenantID, levels := range byTenant {
		result.Tenants++
		// levels 里已按 Expired/Upcoming 分好，逐个 level 投递。
		for _, level := range []string{ExpiryLevelExpired, ExpiryLevelUpcoming} {
			items := levels[level]
			if len(items) == 0 {
				continue
			}
			if err := r.notifier.NotifyKnowledgeExpiry(ctx, tenantID, level, items); err != nil {
				logger.Errorf(ctx,
					"knowledge expiry notify failed (will retry): tenant=%d level=%s count=%d err=%v",
					tenantID, level, len(items), err)
				continue
			}
			for _, doc := range items {
				if markErr := r.repo.MarkExpiryNotified(ctx, doc.ID, now); markErr != nil {
					logger.Errorf(ctx,
						"knowledge expiry mark failed: knowledge=%s tenant=%d err=%v",
						doc.ID, tenantID, markErr)
					continue
				}
				result.Notified++
			}
		}
	}
	if len(docs) >= 500 {
		result.Truncated = true
		logger.Warnf(ctx, "knowledge expiry sweep hit the 500-document cap; remaining documents roll to the next round")
	}
	return result
}
