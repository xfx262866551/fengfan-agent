package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func TestBuildAutomationWebhookPayload(t *testing.T) {
	msg := AutomationPushMessage{Title: "日报", Body: "今天有 3 条待审批"}
	for _, channel := range []string{"dingtalk", "feishu", "wecom"} {
		raw, err := buildAutomationWebhookPayload(channel, msg)
		if err != nil {
			t.Fatalf("%s: %v", channel, err)
		}
		if !json.Valid(raw) {
			t.Fatalf("%s: payload is not JSON: %s", channel, raw)
		}
		text := string(raw)
		for _, want := range []string{"日报", "3 条待审批"} {
			if !strings.Contains(text, want) {
				t.Fatalf("%s payload missing %q: %s", channel, want, text)
			}
		}
	}
	if _, err := buildAutomationWebhookPayload("email", msg); err == nil {
		t.Fatal("unsupported channel must fail")
	}
}

func TestValidateAutomationWebhookURL(t *testing.T) {
	cases := []struct {
		name    string
		channel string
		target  string
		wantErr bool
	}{
		{"dingtalk official", "dingtalk", "https://oapi.dingtalk.com/robot/send?access_token=x", false},
		{"dingtalk subdomain", "dingtalk", "https://api.dingtalk.com/v1/x", false},
		{"feishu official", "feishu", "https://open.feishu.cn/open-apis/bot/v2/hook/x", false},
		{"lark official", "feishu", "https://open.larksuite.com/open-apis/bot/v2/hook/x", false},
		{"wecom official", "wecom", "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=x", false},
		{"wrong channel host", "wecom", "https://oapi.dingtalk.com/robot/send?x=1", true},
		{"plain http", "dingtalk", "http://oapi.dingtalk.com/robot/send?x=1", true},
		{"lookalike suffix", "dingtalk", "https://oapi.dingtalk.com.evil.test/x", true},
		{"internal address", "feishu", "https://127.0.0.1/hook", true},
		{"metadata address", "wecom", "https://169.254.169.254/latest/meta-data", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u, err := url.Parse(tc.target)
			if err != nil {
				t.Fatal(err)
			}
			err = validateAutomationWebhookURL(tc.channel, u)
			if tc.wantErr && err == nil {
				t.Fatal("expected rejection")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected rejection: %v", err)
			}
		})
	}
}

func TestAutomationWebhookExtraHostsAllowHTTP(t *testing.T) {
	t.Setenv("AUTOMATION_WEBHOOK_EXTRA_HOSTS", "127.0.0.1, .corp.example.com")
	for _, target := range []string{
		"http://127.0.0.1:18082/hook",
		"http://robot.corp.example.com/hook",
	} {
		u, err := url.Parse(target)
		if err != nil {
			t.Fatal(err)
		}
		if err := validateAutomationWebhookURL("wecom", u); err != nil {
			t.Fatalf("%s should be allowed by extra hosts: %v", target, err)
		}
	}
}

func TestAutomationWebhookPusher(t *testing.T) {
	var gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	defer server.Close()

	pusher := NewAutomationWebhookPusher()
	// 单测用 httptest 地址；生产白名单由 validateAutomationWebhookURL 单独覆盖。
	// 同时换掉 SSRF 传输层（它会拦 127.0.0.1，生产行为由宿主校验保证）。
	pusher.allowHost = func(string, *url.URL) error { return nil }
	pusher.client = server.Client()
	if err := pusher.Push(context.Background(), "dingtalk", server.URL+"/robot/send?access_token=SECRET-TOKEN",
		AutomationPushMessage{Title: "t", Body: "b"}); err != nil {
		t.Fatalf("push failed: %v", err)
	}
	if !strings.Contains(gotBody, `"msgtype":"markdown"`) {
		t.Fatalf("unexpected payload: %s", gotBody)
	}
}

func TestAutomationWebhookPusherErrorsDoNotLeakToken(t *testing.T) {
	// 上游返回错误码：错误文本可带 code/msg，但不能带 webhook token。
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":310000,"errmsg":"keywords not in content"}`))
	}))
	defer server.Close()

	pusher := NewAutomationWebhookPusher()
	pusher.allowHost = func(string, *url.URL) error { return nil }
	pusher.client = server.Client()
	target := server.URL + "/robot/send?access_token=SECRET-TOKEN"
	err := pusher.Push(context.Background(), "dingtalk", target,
		AutomationPushMessage{Title: "t", Body: "b"})
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "SECRET-TOKEN") {
		t.Fatalf("error leaked the webhook token: %v", err)
	}
	if !strings.Contains(err.Error(), "310000") {
		t.Fatalf("error should carry the upstream code: %v", err)
	}
}

func TestPushRunResultSkipsWhenThresholdNotMet(t *testing.T) {
	db, err := gorm.Open(
		sqlite.Open(filepath.Join(t.TempDir(), "push.db")+"?_busy_timeout=5000"),
		&gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)},
	)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	// Windows 下不关连接会阻塞 TempDir 清理。
	t.Cleanup(func() { _ = raw.Close() })
	if err := db.AutoMigrate(&types.Automation{}, &types.AutomationRun{}); err != nil {
		t.Fatal(err)
	}
	a := &types.Automation{
		ID: "a", TenantID: 1, Name: "daily", NotifyChannel: "dingtalk", NotifyTarget: "https://x",
		Threshold: &types.AutomationThreshold{Operator: "gt", Value: 5},
	}
	run := &types.AutomationRun{
		ID: "r", AutomationID: "a", TenantID: 1, Status: types.AutomationRunSucceeded,
		Metrics: &types.AutomationRunMetrics{MetricValue: 1, ThresholdMet: false},
	}
	if err := db.Create(a).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(run).Error; err != nil {
		t.Fatal(err)
	}
	pusher := &recordingPusher{}
	s := &AutomationService{db: db, pusher: pusher, now: func() time.Time { return time.Unix(0, 0) }}
	s.pushRunResult(context.Background(), a, run)
	if pusher.calls != 0 {
		t.Fatalf("threshold not met must not push, got %d calls", pusher.calls)
	}
	if run.Metrics.PushStatus != "skipped" {
		t.Fatalf("push status = %q, want skipped", run.Metrics.PushStatus)
	}
	var reloaded types.Automation
	if err := db.First(&reloaded, "id = ?", "a").Error; err != nil {
		t.Fatal(err)
	}
	if reloaded.LastNotifyStatus != "skipped" {
		t.Fatalf("last_notify_status = %q, want skipped", reloaded.LastNotifyStatus)
	}
}

// recordingPusher 只记录调用次数。
type recordingPusher struct{ calls int }

func (p *recordingPusher) Push(context.Context, string, string, AutomationPushMessage) error {
	p.calls++
	return nil
}
