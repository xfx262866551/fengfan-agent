package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/i18n"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/utils"
)

// IM 结果推送（阶段3 任务43 / A27）。
//
// 为什么用群机器人 webhook 而不是各家的应用内发消息接口：
// - 定时任务没有"入站消息"可回复，阶段1 的 IM sender 都绑定 IncomingMessage
//   （钉钉会话 webhook 还有 ~1.5 小时过期），不能用于每天定时推送；
// - 群机器人只需管理员在群里加一个机器人、拿到 webhook 地址，不要求企业自建
//   应用与用户 ID 映射，落地成本最低。
//
// 安全：
// - 域名白名单：只允许三家官方机器人域名（另可用 AUTOMATION_WEBHOOK_EXTRA_HOSTS
//   追加客户自建网关，支持 ".example.com" 后缀）。这挡住"把平台当 SSRF 代理"。
// - https 强制（额外主机允许 http，用于本地联调/内网网关）。
// - 不跟随重定向；超时 10s；响应只读前 8KB。
// - webhook 地址里带 token：错误信息与审计都不回显完整 URL。

// AutomationPushMessage 是一条推送内容。
type AutomationPushMessage struct {
	Title string
	Body  string
}

// AutomationPusher 把自动化结果推到 IM。
type AutomationPusher interface {
	Push(ctx context.Context, channel, target string, msg AutomationPushMessage) error
}

// 支持的推送渠道。
const (
	AutomationNotifyDingTalk = "dingtalk"
	AutomationNotifyFeishu   = "feishu"
	AutomationNotifyWeCom    = "wecom"
)

// ValidAutomationNotifyChannel 报告渠道是否受支持（空串表示不推送）。
func ValidAutomationNotifyChannel(channel string) bool {
	switch channel {
	case "", AutomationNotifyDingTalk, AutomationNotifyFeishu, AutomationNotifyWeCom:
		return true
	}
	return false
}

// AutomationWebhookPusher 通过群机器人 webhook 推送。
type AutomationWebhookPusher struct {
	client *http.Client
	// allowHost 可替换，便于单测用 httptest 服务器；生产用默认白名单。
	allowHost func(channel string, u *url.URL) error
}

// NewAutomationWebhookPusher constructs the pusher.
func NewAutomationWebhookPusher() *AutomationWebhookPusher {
	config := utils.DefaultSSRFSafeHTTPClientConfig()
	config.Timeout = 10 * time.Second
	// 不跟随重定向：webhook 正常不会 302，跟随只会给 SSRF 多一条路。
	config.MaxRedirects = 0
	return &AutomationWebhookPusher{
		client:    utils.NewSSRFSafeHTTPClient(config),
		allowHost: validateAutomationWebhookURL,
	}
}

// Push sends msg to target for channel.
func (p *AutomationWebhookPusher) Push(
	ctx context.Context, channel, target string, msg AutomationPushMessage,
) error {
	if !ValidAutomationNotifyChannel(channel) || channel == "" {
		return fmt.Errorf("unsupported notification channel %q", channel)
	}
	parsed, err := url.Parse(strings.TrimSpace(target))
	if err != nil || parsed.Host == "" {
		return errors.New("notification target is not a valid URL")
	}
	if p.allowHost != nil {
		if err := p.allowHost(channel, parsed); err != nil {
			return err
		}
	}
	payload, err := buildAutomationWebhookPayload(channel, msg)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, parsed.String(), bytes.NewReader(payload))
	if err != nil {
		return errors.New("cannot build the notification request")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		// 不把 err 原样外带：它可能含完整 URL（webhook token）。
		if ctx.Err() != nil {
			return errors.New("notification request timed out")
		}
		return errors.New("notification request failed")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("notification endpoint returned HTTP %d", resp.StatusCode)
	}
	var parsedResp struct {
		ErrCode       int    `json:"errcode"`
		Code          int    `json:"code"`
		StatusCode    int    `json:"StatusCode"`
		ErrMsg        string `json:"errmsg"`
		Msg           string `json:"msg"`
		StatusMessage string `json:"StatusMessage"`
	}
	if len(body) > 0 && json.Unmarshal(body, &parsedResp) == nil {
		code := parsedResp.ErrCode
		message := parsedResp.ErrMsg
		if code == 0 {
			code, message = parsedResp.Code, parsedResp.Msg
		}
		if code == 0 {
			code, message = parsedResp.StatusCode, parsedResp.StatusMessage
		}
		if code != 0 {
			return fmt.Errorf("notification rejected: code=%d %s", code, clipRunes(message, 200))
		}
	}
	return nil
}

// buildAutomationWebhookPayload 按渠道生成请求体。
func buildAutomationWebhookPayload(channel string, msg AutomationPushMessage) ([]byte, error) {
	title := strings.TrimSpace(msg.Title)
	body := strings.TrimSpace(msg.Body)
	switch channel {
	case AutomationNotifyDingTalk:
		return json.Marshal(map[string]any{
			"msgtype": "markdown",
			"markdown": map[string]string{
				"title": title,
				"text":  "### " + title + "\n\n" + body,
			},
		})
	case AutomationNotifyFeishu:
		text := title
		if body != "" {
			text += "\n" + body
		}
		return json.Marshal(map[string]any{
			"msg_type": "text",
			"content":  map[string]string{"text": text},
		})
	case AutomationNotifyWeCom:
		return json.Marshal(map[string]any{
			"msgtype":  "markdown",
			"markdown": map[string]string{"content": "**" + title + "**\n" + body},
		})
	}
	return nil, fmt.Errorf("unsupported notification channel %q", channel)
}

// 官方群机器人域名。后缀项要求 host == 去点后的值或以该后缀结尾。
var automationWebhookHosts = map[string][]string{
	AutomationNotifyDingTalk: {".dingtalk.com"},
	AutomationNotifyFeishu:   {".feishu.cn", ".larksuite.com"},
	AutomationNotifyWeCom:    {"qyapi.weixin.qq.com"},
}

// validateAutomationWebhookURL 校验渠道、scheme 与主机白名单。
func validateAutomationWebhookURL(channel string, u *url.URL) error {
	host := strings.ToLower(u.Hostname())
	extra := automationWebhookExtraHosts()
	allowedPrivate := false
	for _, entry := range extra {
		if matchWebhookHost(host, entry) {
			allowedPrivate = true
			break
		}
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "https":
	case "http":
		// 只有显式登记过的额外主机（客户自建网关/本地联调）才允许明文。
		if !allowedPrivate {
			return errors.New("notification target must use https")
		}
	default:
		return errors.New("notification target must be an http(s) URL")
	}
	if allowedPrivate {
		return nil
	}
	for _, entry := range automationWebhookHosts[channel] {
		if matchWebhookHost(host, entry) {
			return nil
		}
	}
	return fmt.Errorf("notification target host %q is not an official %s webhook host", host, channel)
}

// matchWebhookHost 支持精确匹配与 ".suffix" 后缀匹配。
func matchWebhookHost(host, entry string) bool {
	entry = strings.ToLower(strings.TrimSpace(entry))
	if entry == "" {
		return false
	}
	if strings.HasPrefix(entry, ".") {
		return host == entry[1:] || strings.HasSuffix(host, entry)
	}
	return host == entry
}

// clipPushBody 按 UTF-8 字节截断，且不切断字符。
// 各渠道的 markdown 长度上限按字节算（企微群机器人 4096 字节），
// 中文一个字 3 字节，按 rune 截会超。
func clipPushBody(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		size := utf8.RuneLen(r)
		if size < 0 {
			size = 1
		}
		if b.Len()+size > maxBytes {
			break
		}
		b.WriteRune(r)
	}
	return b.String() + "…"
}

// automationWebhookExtraHosts 读取 AUTOMATION_WEBHOOK_EXTRA_HOSTS。
// 逗号分隔；".example.com" 表示后缀匹配，其余精确匹配。
func automationWebhookExtraHosts() []string {
	raw := strings.TrimSpace(os.Getenv("AUTOMATION_WEBHOOK_EXTRA_HOSTS"))
	if raw == "" {
		return nil
	}
	var hosts []string
	for _, part := range strings.Split(raw, ",") {
		if part = strings.TrimSpace(part); part != "" {
			hosts = append(hosts, part)
		}
	}
	return hosts
}

// pushRunResult 在运行结束后推送结果：失败必推，成功按阈值决定。
// 由 settle 调用（此时 run.Status / run.Metrics 已定稿）。
func (s *AutomationService) pushRunResult(ctx context.Context, a *types.Automation, run *types.AutomationRun) {
	if a.NotifyChannel == "" || a.NotifyTarget == "" {
		return
	}
	var (
		msg AutomationPushMessage
	)
	switch run.Status {
	case types.AutomationRunFailed, types.AutomationRunNeedsAttention:
		msg = AutomationPushMessage{
			Title: i18n.LocalizeDefault(ctx, "自动化失败：") + a.Name,
			Body:  i18n.LocalizeDefault(ctx, "原因：") + clipRunes(run.Error, 500),
		}
	case types.AutomationRunSucceeded:
		if a.Threshold != nil {
			// 未配指标（普通助理自动化）或未满足阈值时不推，避免每天刷屏。
			if run.Metrics == nil || !run.Metrics.ThresholdMet {
				s.finishPush(ctx, a, run, "skipped", errors.New("threshold not met"))
				return
			}
		}
		msg = AutomationPushMessage{
			Title: i18n.LocalizeDefault(ctx, "自动化结果：") + a.Name,
			// 企业微信群机器人 markdown 有 4KB 上限；中文按字节算，
			// 按 rune 截断可能超限，这里按 UTF-8 字节截。
			Body: clipPushBody(strings.TrimSpace(run.Answer), 3500),
		}
	default:
		return
	}
	if s.pusher == nil {
		s.finishPush(ctx, a, run, "failed", errors.New("no notification sender is configured"))
		return
	}
	if err := s.pusher.Push(ctx, a.NotifyChannel, a.NotifyTarget, msg); err != nil {
		s.finishPush(ctx, a, run, "failed", err)
		return
	}
	s.finishPush(ctx, a, run, "sent", nil)
}

// finishPush 记录推送结果：运行指标、自动化状态位、审计与日志。
func (s *AutomationService) finishPush(
	ctx context.Context, a *types.Automation, run *types.AutomationRun, status string, pushErr error,
) {
	ctx = context.WithoutCancel(ctx)
	if run.Metrics != nil {
		run.Metrics.PushStatus = status
		if data, err := json.Marshal(run.Metrics); err == nil {
			_ = s.db.WithContext(ctx).Model(&types.AutomationRun{}).Where("id = ?", run.ID).
				Update("metrics", types.JSON(data)).Error
		}
	}
	updates := map[string]any{"last_notify_status": status}
	if status == "sent" {
		updates["last_notify_at"] = s.now()
	}
	if err := s.db.WithContext(ctx).Model(&types.Automation{}).Where("id = ?", a.ID).
		Updates(updates).Error; err != nil {
		logger.Warnf(ctx, "Record automation push state %s: %v", a.ID, err)
	}
	outcome := types.AuditOutcomeSuccess
	details := map[string]any{
		"channel":     a.NotifyChannel,
		"push_status": status,
		"run_id":      run.ID,
	}
	if pushErr != nil {
		details["error"] = clipRunes(pushErr.Error(), 300)
		if status == "failed" {
			outcome = types.AuditOutcomeFailed
			logger.Warnf(ctx, "Automation %s push failed: channel=%s err=%v",
				a.ID, a.NotifyChannel, pushErr)
		}
	}
	s.logAudit(ctx, a.TenantID, a.ID, types.AuditActionAutomationPush, outcome, details)
}

// logAutomationRun 记录一次执行的元数据（不记结果行内容与 webhook 地址）。
func (s *AutomationService) logAutomationRun(
	ctx context.Context, a *types.Automation, run *types.AutomationRun,
) {
	details := map[string]any{
		"status":        run.Status,
		"trigger_kind":  run.TriggerKind,
		"datasource_id": a.DatasourceID,
	}
	outcome := types.AuditOutcomeSuccess
	switch run.Status {
	case types.AutomationRunFailed, types.AutomationRunNeedsAttention:
		outcome = types.AuditOutcomeFailed
		details["error"] = clipRunes(run.Error, 300)
	case types.AutomationRunCancelled:
		outcome = types.AuditOutcomeCanceled
	}
	if run.Metrics != nil {
		details["tables"] = run.Metrics.Tables
		details["row_count"] = run.Metrics.RowCount
		details["duration_ms"] = run.Metrics.DurationMS
		details["sql_digest"] = run.Metrics.SQLDigest
		details["threshold_met"] = run.Metrics.ThresholdMet
		details["push_status"] = run.Metrics.PushStatus
	}
	s.logAudit(ctx, a.TenantID, a.ID, types.AuditActionAutomationRun, outcome, details)
}

// logAudit 写一条自动化审计（best-effort）。
func (s *AutomationService) logAudit(
	ctx context.Context, tenantID uint64, automationID string,
	action types.AuditAction, outcome types.AuditOutcome, details map[string]any,
) {
	if s.audit == nil {
		return
	}
	var payload []byte
	if details != nil {
		payload, _ = json.Marshal(details)
	}
	entry := &types.AuditLog{
		TenantID: tenantID, Action: action,
		ScopeType: "automation", ScopeID: automationID,
		Outcome: outcome, Details: types.JSON(payload),
	}
	if err := s.audit.Log(ctx, entry); err != nil {
		logger.Warnf(ctx, "automation audit failed: action=%s err=%v", action, err)
	}
}
