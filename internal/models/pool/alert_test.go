package pool

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务148/A74 缺口②：401/402/403 长冷却 + 告警。
//
// 判据：429 与 5xx 不告警（会自愈），401/402/403 必须告警（Key 失效/欠费
// 不会自愈）。同时同一渠道要有去重窗口，避免每 30 秒刷一条。

type recordingAlerter struct {
	mu    sync.Mutex
	calls []string
}

func (a *recordingAlerter) AlertMemberUnusable(
	_ context.Context, poolID, poolName string, member Member, reason string,
) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls = append(a.calls, poolID+"/"+member.ID+"/"+reason)
}

func (a *recordingAlerter) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.calls)
}

func newAlertScheduler(alerter Alerter) *Scheduler {
	return NewScheduler(Config{
		PoolID: "pool-1", PoolName: "企业对话池", Members: twoMembers(),
		FailureThreshold: 1, CooldownSeconds: 60, Alerter: alerter,
	})
}

func TestAlertOnlyForCredentialFailures(t *testing.T) {
	for _, tc := range []struct {
		name    string
		outcome Outcome
		want    int
	}{
		{"401 未授权", OutcomeUnauthorized, 1},
		{"429 限流不告警", OutcomeRateLimited, 0},
		{"5xx 不告警", OutcomeUnavailable, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &recordingAlerter{}
			s := newAlertScheduler(a)
			s.RecordFailure(context.Background(), "m-primary", tc.outcome, "boom")
			assert.Equal(t, tc.want, a.count(),
				"只有凭据类失败需要告警（会自愈的失败不应该报警）")
		})
	}
}

// TestSchedulerAlertsEveryCredentialFailure 说明职责边界：
// Scheduler 每次都把「凭据失效」转给 Alerter，去重是 Alerter 的职责
// （webhookAlerter 有 30 分钟窗口，见 TestWebhookAlerterSendsAndDedupes）。
// 这样换一种告警出口（例如邮件）时，去重策略可以各自决定。
func TestSchedulerAlertsEveryCredentialFailure(t *testing.T) {
	a := &recordingAlerter{}
	s := newAlertScheduler(a)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		s.RecordFailure(ctx, "m-primary", OutcomeUnauthorized, "401 bad key")
	}
	assert.Equal(t, 3, a.count(), "Scheduler 每次都上报，去重由 Alerter 实现")

	// 另一渠道是独立事件
	s.RecordFailure(ctx, "m-backup", OutcomeUnauthorized, "402 unpaid")
	assert.Equal(t, 4, a.count())
}

func TestWebhookAlerterSendsAndDedupes(t *testing.T) {
	var sent int
	var lastTitle, lastBody string
	clock := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	a := NewWebhookAlerter(func(_ context.Context, channel, target, title, body string) error {
		sent++
		lastTitle, lastBody = title, body
		assert.Equal(t, "dingtalk", channel)
		assert.Equal(t, "https://oapi.dingtalk.com/robot/send?access_token=x", target)
		return nil
	}, "DingTalk", "https://oapi.dingtalk.com/robot/send?access_token=x")

	w := a.(*webhookAlerter)
	w.now = func() time.Time { return clock }

	member := Member{ID: "m-1", Name: "火山-DS", Provider: "openai", UpstreamModel: "deepseek-chat"}
	a.AlertMemberUnusable(context.Background(), "pool-1", "企业对话池", member, "HTTP 401 invalid key")

	assert.Equal(t, 1, sent)
	assert.Contains(t, lastTitle, "火山-DS")
	assert.Contains(t, lastBody, "企业对话池")
	assert.Contains(t, lastBody, "deepseek-chat")
	assert.Contains(t, lastBody, "401")

	// 去重窗口内重复告警被吞掉
	a.AlertMemberUnusable(context.Background(), "pool-1", "企业对话池", member, "HTTP 401 invalid key")
	assert.Equal(t, 1, sent, "30 分钟去重窗口内不应重复发送")

	// 窗口过后可以再发
	clock = clock.Add(31 * time.Minute)
	w.now = func() time.Time { return clock }
	a.AlertMemberUnusable(context.Background(), "pool-1", "企业对话池", member, "HTTP 401 invalid key")
	assert.Equal(t, 2, sent)
}

func TestWebhookAlerterSwallowsPushErrors(t *testing.T) {
	a := NewWebhookAlerter(func(context.Context, string, string, string, string) error {
		return errors.New("webhook unreachable")
	}, "dingtalk", "https://oapi.dingtalk.com/robot/send?access_token=x")

	// 告警失败不能影响调用方（它跑在请求路径上）。
	require.NotPanics(t, func() {
		a.AlertMemberUnusable(context.Background(), "p", "池",
			Member{ID: "m"}, "401")
	})
}

func TestNewWebhookAlerterFallsBackToNoop(t *testing.T) {
	push := func(context.Context, string, string, string, string) error { return nil }
	assert.IsType(t, NoopAlerter{}, NewWebhookAlerter(nil, "dingtalk", "https://x"))
	assert.IsType(t, NoopAlerter{}, NewWebhookAlerter(push, "", "https://x"))
	assert.IsType(t, NoopAlerter{}, NewWebhookAlerter(push, "dingtalk", ""))
}
