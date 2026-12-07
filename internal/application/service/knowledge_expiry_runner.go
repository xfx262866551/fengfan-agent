package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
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
type ExpiryNotifier interface {
	NotifyKnowledgeExpiry(
		ctx context.Context, tenantID uint64, level string, docs []*types.Knowledge,
	) error
}

// ExpiryNotificationWriter 抽象站内通知持久化，便于单测注入桩实现。
type ExpiryNotificationWriter interface {
	NotifyWithError(ctx context.Context, n *types.Notification) error
}

// ExpiryIMAlerter 抽象可选 IM Webhook 推送端口（与 FinOps BudgetIMAlerter 同构）。
type ExpiryIMAlerter interface {
	AlertKnowledgeExpiry(ctx context.Context, title, body string) error
}

type webhookExpiryAlerter struct {
	pusher  *AutomationWebhookPusher
	channel string
	target  string
}

// NewDefaultExpiryIMAlerter reads KNOWLEDGE_EXPIRY_ALERT_* (falling back to FINOPS_ALERT_* / MODEL_POOL_ALERT_*).
func NewDefaultExpiryIMAlerter() ExpiryIMAlerter {
	ch := strings.TrimSpace(os.Getenv("KNOWLEDGE_EXPIRY_ALERT_CHANNEL"))
	wh := strings.TrimSpace(os.Getenv("KNOWLEDGE_EXPIRY_ALERT_WEBHOOK"))
	if ch == "" || wh == "" {
		ch = strings.TrimSpace(os.Getenv("FINOPS_ALERT_CHANNEL"))
		wh = strings.TrimSpace(os.Getenv("FINOPS_ALERT_WEBHOOK"))
	}
	if ch == "" || wh == "" {
		ch = strings.TrimSpace(os.Getenv("MODEL_POOL_ALERT_CHANNEL"))
		wh = strings.TrimSpace(os.Getenv("MODEL_POOL_ALERT_WEBHOOK"))
	}
	if ch == "" || wh == "" {
		return nil
	}
	return &webhookExpiryAlerter{
		pusher:  NewAutomationWebhookPusher(),
		channel: ch,
		target:  wh,
	}
}

func (a *webhookExpiryAlerter) AlertKnowledgeExpiry(ctx context.Context, title, body string) error {
	if a == nil || a.pusher == nil {
		return nil
	}
	return a.pusher.Push(ctx, a.channel, a.target, AutomationPushMessage{
		Title: title,
		Body:  body,
	})
}

type expiryTenantLookup interface {
	GetTenantByID(ctx context.Context, id uint64) (*types.Tenant, error)
}

// NotificationExpiryNotifier 把有效期到期/临期提醒真实写入站内 notifications 表
// 并尽力异步/实时投递到已配置的 IM 告警通道。只有至少一路成功投递才返回 nil，
// 否则返回错误以免 runner 误标 expiry_notified_at 而吞掉未送达的提醒（任务156 审计 P1-2）。
type NotificationExpiryNotifier struct {
	notices ExpiryNotificationWriter
	members ReminderRecipientResolver
	tenants expiryTenantLookup
	im      ExpiryIMAlerter
}

// NewNotificationExpiryNotifier builds the real production ExpiryNotifier.
func NewNotificationExpiryNotifier(
	notices ExpiryNotificationWriter,
	members ReminderRecipientResolver,
	tenants expiryTenantLookup,
	im ExpiryIMAlerter,
) *NotificationExpiryNotifier {
	return &NotificationExpiryNotifier{
		notices: notices,
		members: members,
		tenants: tenants,
		im:      im,
	}
}

// NotifyKnowledgeExpiry delivers in-app notifications (falling back to root company admins)
// and optional IM webhook alerts.
func (n *NotificationExpiryNotifier) NotifyKnowledgeExpiry(
	ctx context.Context, tenantID uint64, level string, docs []*types.Knowledge,
) error {
	if n == nil {
		return errors.New("expiry notifier is nil")
	}
	valid := make([]*types.Knowledge, 0, len(docs))
	for _, doc := range docs {
		if doc != nil {
			valid = append(valid, doc)
		}
	}
	if len(valid) == 0 {
		return nil
	}

	title, body := buildExpiryNotificationContent(level, valid)
	firstDocID := valid[0].ID

	delivered := false
	var lastErr error

	if n.notices != nil {
		recipients, notifyTenantID := n.resolveRecipients(ctx, tenantID)
		for _, uid := range recipients {
			if err := n.notices.NotifyWithError(ctx, &types.Notification{
				TenantID:   notifyTenantID,
				UserID:     uid,
				Kind:       types.NotificationKnowledgeExpiry,
				Title:      title,
				Body:       body,
				Link:       "/platform/knowledge-quality",
				SourceType: "knowledge",
				SourceID:   firstDocID,
			}); err != nil {
				lastErr = err
				continue
			}
			delivered = true
		}
		if len(recipients) == 0 {
			lastErr = fmt.Errorf("no admin recipients resolved for tenant %d", tenantID)
		}
	}

	if n.im != nil {
		if err := n.im.AlertKnowledgeExpiry(ctx, title, body); err != nil {
			logger.Warnf(ctx, "knowledge expiry IM push failed (tenant=%d level=%s): %v", tenantID, level, err)
			lastErr = err
		} else {
			delivered = true
		}
	}

	if !delivered {
		if lastErr == nil {
			lastErr = fmt.Errorf("no expiry notification channel delivered for tenant %d", tenantID)
		}
		return lastErr
	}
	return nil
}

func (n *NotificationExpiryNotifier) resolveRecipients(ctx context.Context, tenantID uint64) ([]string, uint64) {
	if n.members == nil || tenantID == 0 {
		return nil, tenantID
	}
	if users, err := n.members.ApproverUserIDs(ctx, tenantID); err == nil && len(users) > 0 {
		return users, tenantID
	}
	// 子部门未单独设管理员时回退到公司根租户的管理员（与 FinOps 告警同源）。
	if n.tenants == nil {
		return nil, tenantID
	}
	curID := tenantID
	for depth := 0; depth < 16; depth++ {
		t, err := n.tenants.GetTenantByID(ctx, curID)
		if err != nil || t == nil || t.ParentID == nil || *t.ParentID == 0 {
			break
		}
		curID = *t.ParentID
	}
	if curID != tenantID {
		if users, err := n.members.ApproverUserIDs(ctx, curID); err == nil && len(users) > 0 {
			return users, curID
		}
	}
	return nil, tenantID
}

func buildExpiryNotificationContent(level string, docs []*types.Knowledge) (string, string) {
	var title string
	if level == ExpiryLevelExpired {
		title = fmt.Sprintf("文档已过期提醒（%d 篇文档）", len(docs))
	} else {
		title = fmt.Sprintf("文档即将到期提醒（%d 篇文档）", len(docs))
	}
	var b strings.Builder
	if level == ExpiryLevelExpired {
		b.WriteString("以下知识文档已超过有效期：")
	} else {
		b.WriteString("以下知识文档将在 7 天内到期：")
	}
	maxShow := 5
	if len(docs) < maxShow {
		maxShow = len(docs)
	}
	for i := 0; i < maxShow; i++ {
		doc := docs[i]
		name := strings.TrimSpace(doc.Title)
		if name == "" {
			name = strings.TrimSpace(doc.FileName)
		}
		if name == "" {
			name = doc.ID
		}
		if i > 0 {
			b.WriteString("；")
		} else {
			b.WriteString(" ")
		}
		fmt.Fprintf(&b, "《%s》（到期：%s）", name, formatExpiry(doc.ExpiresAt))
	}
	if len(docs) > maxShow {
		fmt.Fprintf(&b, " 等共 %d 篇。", len(docs))
	} else {
		b.WriteString("。")
	}
	b.WriteString("仅作到期提醒，系统不会自动删除原文。")
	return title, b.String()
}

// LogExpiryNotifier 是 ExpiryNotifier 的日志实现（供未接站内通知的测试/诊断使用）。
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
	rdb      *redis.Client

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

// WithRedisClient injects an optional Redis client so multi-replica deployments
// coordinate via a SetNX sweep lock and never fire duplicate expiry alerts (PROD-P2-05).
func (r *KnowledgeExpiryRunner) WithRedisClient(rdb *redis.Client) *KnowledgeExpiryRunner {
	if r == nil {
		return r
	}
	r.rdb = rdb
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
					r.safeSweep(context.Background())
				}
			}
		}()
	})
}

func (r *KnowledgeExpiryRunner) safeSweep(ctx context.Context) {
	defer func() {
		if p := recover(); p != nil {
			logger.Errorf(ctx, "[knowledge-expiry] sweep panic recovered: %v", p)
		}
	}()
	r.Sweep(ctx)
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

// Sweep runs one global pass across all tenants (used by the daily background ticker).
//
// 投递失败的文档不写标记（下一轮重试）；标记失败的记日志（下一轮可能重复
// 提醒一次，但这比"漏提醒"风险低）。
func (r *KnowledgeExpiryRunner) Sweep(ctx context.Context) ExpirySweepResult {
	return r.sweep(ctx, nil)
}

// SweepTenants runs one scoped pass restricted to `scopeTenantIDs` (used by manual
// company-admin triggers so Company A never scans, counts, or marks Company B docs).
func (r *KnowledgeExpiryRunner) SweepTenants(
	ctx context.Context, scopeTenantIDs []uint64,
) ExpirySweepResult {
	if len(scopeTenantIDs) == 0 {
		return ExpirySweepResult{}
	}
	return r.sweep(ctx, scopeTenantIDs)
}

func (r *KnowledgeExpiryRunner) sweep(
	ctx context.Context, scopeTenantIDs []uint64,
) ExpirySweepResult {
	var result ExpirySweepResult
	if r.repo == nil || r.notifier == nil {
		return result
	}
	if r.rdb != nil {
		lockKey := "weknora:knowledge_expiry:sweep_lock"
		if len(scopeTenantIDs) > 0 {
			lockKey = fmt.Sprintf("weknora:knowledge_expiry:sweep_lock:%v", scopeTenantIDs)
		}
		token := uuid.NewString()
		lockCtx, lockCancel := context.WithTimeout(ctx, 2*time.Second)
		acquired, lockErr := r.rdb.SetNX(lockCtx, lockKey, token, 10*time.Minute).Result()
		lockCancel()
		if lockErr != nil {
			logger.Warnf(ctx, "knowledge expiry sweep: redis lock error (continuing locally): %v", lockErr)
		} else if !acquired {
			logger.Infof(ctx, "knowledge expiry sweep: skipped (another replica holds lock %s)", lockKey)
			return result
		} else {
			defer func() {
				relCtx, relCancel := context.WithTimeout(context.Background(), 2*time.Second)
				_ = redisCASUnlockScript.Run(relCtx, r.rdb, []string{lockKey}, token).Err()
				relCancel()
			}()
		}
	}
	now := r.now()
	docs, err := r.repo.ListDueExpiry(ctx, scopeTenantIDs, now, r.upcoming, false, 500)
	if err != nil {
		logger.Errorf(ctx, "knowledge expiry sweep: list failed: %v", err)
		return result
	}

	var allowedTenants map[uint64]bool
	if len(scopeTenantIDs) > 0 {
		allowedTenants = make(map[uint64]bool, len(scopeTenantIDs))
		for _, id := range scopeTenantIDs {
			allowedTenants[id] = true
		}
	}

	byTenant := map[uint64]map[string][]*types.Knowledge{}
	for _, doc := range docs {
		if doc == nil {
			continue
		}
		if allowedTenants != nil && !allowedTenants[doc.TenantID] {
			continue
		}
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
