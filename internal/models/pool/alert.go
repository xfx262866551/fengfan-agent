package pool

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
)

// 任务148/A74 缺口②：渠道失效告警（设计 §4.3「401/402 长冷却 + 钉钉告警」）。
//
// 为什么只对 401/402/403 告警：429 与 5xx 是「等一会儿会自己好」，运维不需要
// 半夜被叫起来；而 Key 失效、账号欠费不会自愈——重试只会继续失败，必须有人换
// 凭据或充值。这正是需要把电话打醒的那一类。

// Alerter 是池告警的出口。实现方决定怎么发（钉钉 / 飞书 / 企微 / 只记日志）。
type Alerter interface {
	// AlertMemberUnusable 在成员进入长冷却（凭据类失败）时调用。
	// 实现必须是非阻塞或容忍阻塞：它跑在请求路径上。
	AlertMemberUnusable(ctx context.Context, poolID, poolName string, member Member, reason string)
}

// NoopAlerter 什么也不做（未配置告警时使用）。
type NoopAlerter struct{}

// AlertMemberUnusable implements Alerter.
func (NoopAlerter) AlertMemberUnusable(context.Context, string, string, Member, string) {}

// webhookAlerter 把告警转给已有的 IM 推送器。
//
// 复用 `AutomationPusher`（automation_push.go）：那里已经做好了域名白名单、
// https 强制、SSRF 安全 client 与响应码判定——不必为池再写一套。
type webhookAlerter struct {
	// push 是 IM 推送入口（可为 nil：只记日志）。
	push func(ctx context.Context, channel, target, title, body string) error
	// channel / target 来自环境变量（MODEL_POOL_ALERT_CHANNEL / MODEL_POOL_ALERT_WEBHOOK）。
	channel string
	target  string
	// dedupe 防止同一条渠道在冷却期内反复告警（默认 30 分钟一次）。
	dedupe time.Duration
	mu     sync.Mutex
	last   map[string]time.Time
	now    func() time.Time
}

// NewWebhookAlerter builds an alerter that forwards to an IM webhook.
//
// channel 支持 dingtalk / feishu / wecom（与 automation_push 同一套枚举）；
// target 是 webhook 地址。任一为空时返回 NoopAlerter。
func NewWebhookAlerter(
	push func(ctx context.Context, channel, target, title, body string) error,
	channel, target string,
) Alerter {
	channel = strings.ToLower(strings.TrimSpace(channel))
	target = strings.TrimSpace(target)
	if push == nil || channel == "" || target == "" {
		return NoopAlerter{}
	}
	return &webhookAlerter{
		push: push, channel: channel, target: target,
		dedupe: 30 * time.Minute, last: map[string]time.Time{}, now: time.Now,
	}
}

// AlertMemberUnusable 发送一条「渠道不可用」告警，同一渠道 30 分钟内只发一次。
func (a *webhookAlerter) AlertMemberUnusable(
	ctx context.Context, poolID, poolName string, member Member, reason string,
) {
	key := poolID + "/" + member.ID
	if !a.claim(key) {
		return
	}
	title := "模型渠道不可用：" + member.Name
	body := strings.Join([]string{
		"池：" + poolName + "（" + poolID + "）",
		"渠道：" + member.Name + "（" + member.ID + "）",
		"上游模型：" + member.UpstreamModel,
		"供应商：" + member.Provider,
		"原因：" + reason,
		"",
		"该渠道已进入长冷却，自动切备会绕开它；请检查 API Key 或账户余额后手动解除冷却。",
	}, "\n")
	if err := a.push(ctx, a.channel, a.target, title, body); err != nil {
		logger.Warnf(ctx, "model pool alert failed (pool=%s member=%s): %v", poolID, member.ID, err)
		return
	}
	logger.Infof(ctx, "model pool alert sent (pool=%s member=%s)", poolID, member.ID)
}

// claim 实现按 (pool, member) 的去重窗口。
func (a *webhookAlerter) claim(key string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	if last, ok := a.last[key]; ok && now.Sub(last) < a.dedupe {
		return false
	}
	a.last[key] = now
	return true
}
