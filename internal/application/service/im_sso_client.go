package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
)

// 任务188/A99（design D5 第 1 条）：飞书 / 企业微信 SSO 的外部身份交换。
//
// 三条纪律（与既有 dingtalk_sso.go 完全一致，这里是同构复制而非另起一套）：
//  1. **凭据只从环境变量读**：源码/示例/测试里不出现任何可用密钥字面量；
//     缺一个就构造失败，路由层据此不注册端点（fail-safe）。
//  2. **所有外呼经 `secutils.NewSSRFSafeHTTPClient`**：IM 的 token 端点
//     由配置决定，一旦被篡改成内网地址就是典型的 SSRF 出网口。
//  3. **归一成同一个 `IMSSOUserInfo`**：上层只认 `IMSSOUserInfo`，不关心
//     是钉钉的 unionid 还是飞书的 union_id，避免三套身份模型分裂。
//
// 端点常量按官方文档写死（不可由环境变量覆盖），凭据注入只影响请求参数：
// 允许覆盖 baseURL 的只有单测（httptest），生产路径没有这个开关。

// 飞书 / 企微的凭据环境变量名（只在错误信息里出现，不含值）。
const (
	FeishuAppIDEnv     = "FEISHU_APP_ID"
	FeishuAppSecretEnv = "FEISHU_APP_SECRET"
	WeComCorpIDEnv     = "WECOM_CORP_ID"
	WeComAgentIDEnv    = "WECOM_AGENT_ID"
	WeComAppSecretEnv  = "WECOM_APP_SECRET"
)

// IM 服务商标识（与 external_identities.source / external_org_nodes.source 同值）。
const (
	IMProviderDingTalk = "dingtalk"
	IMProviderFeishu   = "feishu"
	IMProviderWeCom    = "wecom"
)

// IMSSOUserInfo 是三端统一的登录身份（上层只依赖它）。
type IMSSOUserInfo struct {
	// Provider 是来源渠道（dingtalk / feishu / wecom）。
	Provider string
	// ExternalUserID 是渠道内稳定用户 ID（钉钉 userid / 飞书 user_id / 企微 userid）。
	ExternalUserID string
	// UnionID 是跨应用稳定 ID（钉钉 unionid / 飞书 union_id / 企微为空）。
	UnionID string
	// OpenID 是飞书 open_id（部分企业只返回它；可为空）。
	OpenID string
	// Name 是展示名。
	Name string
	// Email 可能为空；空时上层用占位邮箱建号。
	Email string
}

// IMSSOExchanger 是三端共用的"授权码换身份"端口。
//
// 只抽这两个方法：URL 构造与换码是唯一随渠道变化的部分，账号解析/建号/
// 签发 token 全部复用既有 DingTalkSSOService 的流程（见 im_sso_service.go）。
type IMSSOExchanger interface {
	// Provider 返回渠道标识。
	Provider() string
	// BuildAuthorizeURL 构造渠道授权页 URL。
	BuildAuthorizeURL(redirectURI, state string) (string, error)
	// ExchangeUser 用授权码换取统一身份。
	ExchangeUser(ctx context.Context, authCode string) (*IMSSOUserInfo, error)
}

// feishuSSOClient 是飞书自建应用的扫码登录实现：
// app_access_token → authen/v1/oidc/access_token → authen/v1/user_info。
type feishuSSOClient struct {
	appID     string
	appSecret string
	client    *http.Client
	// baseURL 仅单测可覆盖（httptest）；生产为空 → 官方域名。
	baseURL string
}

const feishuDefaultBaseURL = "https://open.feishu.cn"

// NewFeishuSSOClientFromEnv 从环境变量构造；凭据缺失返回 **nil 接口值**。
//
// 返回 `IMSSOExchanger` 而不是 `*feishuSSOClient`：后者在未配置时会返回
// 一个"带类型的 nil"，装进接口后 `exchanger != nil` 成立，调用到
// `BuildAuthorizeURL` 就 panic（实测踩过：/auth/feishu/url 500）。
func NewFeishuSSOClientFromEnv() IMSSOExchanger {
	appID := strings.TrimSpace(os.Getenv(FeishuAppIDEnv))
	appSecret := strings.TrimSpace(os.Getenv(FeishuAppSecretEnv))
	if appID == "" || appSecret == "" {
		return nil
	}
	return NewFeishuSSOClient(appID, appSecret, "", nil)
}

// NewFeishuSSOClient 构造客户端（baseURL/httpClient 可为空，单测注入）。
func NewFeishuSSOClient(appID, appSecret, baseURL string, httpClient *http.Client) *feishuSSOClient {
	if baseURL == "" {
		baseURL = feishuDefaultBaseURL
	}
	if httpClient == nil {
		httpClient = secutils.NewSSRFSafeHTTPClient(secutils.DefaultSSRFSafeHTTPClientConfig())
	}
	return &feishuSSOClient{
		appID: appID, appSecret: appSecret,
		client: httpClient, baseURL: strings.TrimRight(baseURL, "/"),
	}
}

func (c *feishuSSOClient) Provider() string { return IMProviderFeishu }

// BuildAuthorizeURL 构造飞书 OAuth 授权页。
func (c *feishuSSOClient) BuildAuthorizeURL(redirectURI, state string) (string, error) {
	if strings.TrimSpace(c.appID) == "" {
		return "", errors.New("feishu sso: app id is required")
	}
	if strings.TrimSpace(redirectURI) == "" {
		return "", errors.New("feishu sso: redirect uri is required")
	}
	q := url.Values{}
	q.Set("app_id", c.appID)
	q.Set("redirect_uri", redirectURI)
	q.Set("state", state)
	return c.baseURL + "/open-apis/authen/v1/index?" + q.Encode(), nil
}

// feishuEnvelope 是飞书开放平台的统一响应包（code==0 为成功）。
type feishuEnvelope struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
}

func (e feishuEnvelope) err(op string) error {
	if e.Code == 0 {
		return nil
	}
	return fmt.Errorf("feishu %s failed: code=%d msg=%s", op, e.Code, e.Msg)
}

// ExchangeUser 换取飞书用户身份。
func (c *feishuSSOClient) ExchangeUser(ctx context.Context, authCode string) (*IMSSOUserInfo, error) {
	authCode = strings.TrimSpace(authCode)
	if authCode == "" {
		return nil, errors.New("feishu sso: auth code is required")
	}
	appToken, err := c.appAccessToken(ctx)
	if err != nil {
		return nil, err
	}
	userToken, err := c.userAccessToken(ctx, appToken, authCode)
	if err != nil {
		return nil, err
	}
	return c.userInfo(ctx, userToken)
}

// appAccessToken 取应用级 token（内部自建应用）。
func (c *feishuSSOClient) appAccessToken(ctx context.Context) (string, error) {
	payload, err := json.Marshal(map[string]string{
		"app_id": c.appID, "app_secret": c.appSecret,
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/open-apis/auth/v3/app_access_token/internal", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("feishu sso: app token request: %w", secutils.RedactError(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("feishu sso: app token status %d", resp.StatusCode)
	}
	var out struct {
		feishuEnvelope
		AppAccessToken string `json:"app_access_token"`
	}
	if decodeErr := json.NewDecoder(resp.Body).Decode(&out); decodeErr != nil {
		return "", fmt.Errorf("feishu sso: decode app token: %w", decodeErr)
	}
	if envErr := out.err("app_access_token"); envErr != nil {
		return "", envErr
	}
	if out.AppAccessToken == "" {
		return "", errors.New("feishu sso: empty app_access_token")
	}
	return out.AppAccessToken, nil
}

// userAccessToken 用授权码换用户 token。
func (c *feishuSSOClient) userAccessToken(
	ctx context.Context, appToken, authCode string,
) (string, error) {
	payload, err := json.Marshal(map[string]string{
		"grant_type": "authorization_code", "code": authCode,
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/open-apis/authen/v1/oidc/access_token", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+appToken)
	resp, err := c.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("feishu sso: user token request: %w", secutils.RedactError(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("feishu sso: user token status %d", resp.StatusCode)
	}
	var out struct {
		feishuEnvelope
		Data struct {
			AccessToken string `json:"access_token"`
		} `json:"data"`
	}
	if decodeErr := json.NewDecoder(resp.Body).Decode(&out); decodeErr != nil {
		return "", fmt.Errorf("feishu sso: decode user token: %w", decodeErr)
	}
	if envErr := out.err("oidc/access_token"); envErr != nil {
		return "", envErr
	}
	if out.Data.AccessToken == "" {
		return "", errors.New("feishu sso: empty user access_token")
	}
	return out.Data.AccessToken, nil
}

// userInfo 取用户资料。
func (c *feishuSSOClient) userInfo(ctx context.Context, userToken string) (*IMSSOUserInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.baseURL+"/open-apis/authen/v1/user_info", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+userToken)
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("feishu sso: user info request: %w", secutils.RedactError(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("feishu sso: user info status %d", resp.StatusCode)
	}
	var out struct {
		feishuEnvelope
		Data struct {
			OpenID  string `json:"open_id"`
			UnionID string `json:"union_id"`
			UserID  string `json:"user_id"`
			Name    string `json:"name"`
			Email   string `json:"email"`
		} `json:"data"`
	}
	if decodeErr := json.NewDecoder(resp.Body).Decode(&out); decodeErr != nil {
		return nil, fmt.Errorf("feishu sso: decode user info: %w", decodeErr)
	}
	if envErr := out.err("user_info"); envErr != nil {
		return nil, envErr
	}
	externalID := strings.TrimSpace(out.Data.UserID)
	if externalID == "" {
		// 部分租户不开 user_id（未申请通讯录权限），退到 union_id，再退 open_id。
		externalID = strings.TrimSpace(out.Data.UnionID)
	}
	if externalID == "" {
		externalID = strings.TrimSpace(out.Data.OpenID)
	}
	if externalID == "" {
		return nil, errors.New("feishu sso: user info missing user_id/union_id/open_id")
	}
	return &IMSSOUserInfo{
		Provider:       IMProviderFeishu,
		ExternalUserID: externalID,
		UnionID:        strings.TrimSpace(out.Data.UnionID),
		OpenID:         strings.TrimSpace(out.Data.OpenID),
		Name:           out.Data.Name,
		Email:          out.Data.Email,
	}, nil
}

// wecomSSOClient 是企业微信扫码登录实现：
// gettoken（corpid/corpsecret）→ auth/getuserinfo（code）→ user/get（userid）。
type wecomSSOClient struct {
	corpID     string
	agentID    string
	appSecret  string
	client     *http.Client
	baseURL    string
	authorizeU string
}

const (
	weComDefaultBaseURL      = "https://qyapi.weixin.qq.com"
	weComDefaultAuthorizeURL = "https://login.work.weixin.qq.com/wwlogin/sso/login"
)

// NewWeComSSOClientFromEnv 从环境变量构造；凭据缺失返回 **nil 接口值**
// （理由同 NewFeishuSSOClientFromEnv：避免"带类型的 nil"骗过 nil 判断）。
func NewWeComSSOClientFromEnv() IMSSOExchanger {
	corpID := strings.TrimSpace(os.Getenv(WeComCorpIDEnv))
	agentID := strings.TrimSpace(os.Getenv(WeComAgentIDEnv))
	appSecret := strings.TrimSpace(os.Getenv(WeComAppSecretEnv))
	if corpID == "" || agentID == "" || appSecret == "" {
		return nil
	}
	return NewWeComSSOClient(corpID, agentID, appSecret, "", "", nil)
}

// NewWeComSSOClient 构造客户端（baseURL/authorizeURL/httpClient 可为空，单测注入）。
func NewWeComSSOClient(
	corpID, agentID, appSecret, baseURL, authorizeURL string, httpClient *http.Client,
) *wecomSSOClient {
	if baseURL == "" {
		baseURL = weComDefaultBaseURL
	}
	if authorizeURL == "" {
		authorizeURL = weComDefaultAuthorizeURL
	}
	if httpClient == nil {
		httpClient = secutils.NewSSRFSafeHTTPClient(secutils.DefaultSSRFSafeHTTPClientConfig())
	}
	return &wecomSSOClient{
		corpID: corpID, agentID: agentID, appSecret: appSecret,
		client:     httpClient,
		baseURL:    strings.TrimRight(baseURL, "/"),
		authorizeU: authorizeURL,
	}
}

func (c *wecomSSOClient) Provider() string { return IMProviderWeCom }

// BuildAuthorizeURL 构造企业微信扫码授权页（sso/login）。
func (c *wecomSSOClient) BuildAuthorizeURL(redirectURI, state string) (string, error) {
	if strings.TrimSpace(c.corpID) == "" || strings.TrimSpace(c.agentID) == "" {
		return "", errors.New("wecom sso: corp id / agent id are required")
	}
	if strings.TrimSpace(redirectURI) == "" {
		return "", errors.New("wecom sso: redirect uri is required")
	}
	q := url.Values{}
	q.Set("login_type", "CorpApp")
	q.Set("appid", c.corpID)
	q.Set("agentid", c.agentID)
	q.Set("redirect_uri", redirectURI)
	q.Set("state", state)
	return c.authorizeU + "?" + q.Encode(), nil
}

// weComEnvelope 是企微的统一响应包（errcode==0 为成功）。
type weComEnvelope struct {
	ErrCode int    `json:"errcode"`
	ErrMsg  string `json:"errmsg"`
}

func (e weComEnvelope) err(op string) error {
	if e.ErrCode == 0 {
		return nil
	}
	return fmt.Errorf("wecom %s failed: errcode=%d errmsg=%s", op, e.ErrCode, e.ErrMsg)
}

// ExchangeUser 换取企微用户身份。
//
// 注意：corp secret 只出现在请求 URL 里（企微 API 的既定形态），因此
// 错误信息里**只带 errcode/errmsg**，绝不回显 URL（否则 secret 会进日志）。
func (c *wecomSSOClient) ExchangeUser(ctx context.Context, authCode string) (*IMSSOUserInfo, error) {
	authCode = strings.TrimSpace(authCode)
	if authCode == "" {
		return nil, errors.New("wecom sso: auth code is required")
	}
	accessToken, err := c.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	userID, err := c.userIDByCode(ctx, accessToken, authCode)
	if err != nil {
		return nil, err
	}
	return c.userDetail(ctx, accessToken, userID)
}

func (c *wecomSSOClient) accessToken(ctx context.Context) (string, error) {
	q := url.Values{}
	q.Set("corpid", c.corpID)
	q.Set("corpsecret", c.appSecret)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.baseURL+"/cgi-bin/gettoken?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("wecom sso: token request: %w", secutils.RedactError(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("wecom sso: token status %d", resp.StatusCode)
	}
	var out struct {
		weComEnvelope
		AccessToken string `json:"access_token"`
	}
	if decodeErr := json.NewDecoder(resp.Body).Decode(&out); decodeErr != nil {
		return "", fmt.Errorf("wecom sso: decode token: %w", decodeErr)
	}
	if envErr := out.err("gettoken"); envErr != nil {
		return "", envErr
	}
	if out.AccessToken == "" {
		return "", errors.New("wecom sso: empty access_token")
	}
	return out.AccessToken, nil
}

func (c *wecomSSOClient) userIDByCode(
	ctx context.Context, accessToken, authCode string,
) (string, error) {
	q := url.Values{}
	q.Set("access_token", accessToken)
	q.Set("code", authCode)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.baseURL+"/cgi-bin/auth/getuserinfo?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("wecom sso: getuserinfo request: %w", secutils.RedactError(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("wecom sso: getuserinfo status %d", resp.StatusCode)
	}
	var out struct {
		weComEnvelope
		UserID     string `json:"userid"`
		OpenID     string `json:"openid"`
		ExternalID string `json:"external_userid"`
	}
	if decodeErr := json.NewDecoder(resp.Body).Decode(&out); decodeErr != nil {
		return "", fmt.Errorf("wecom sso: decode getuserinfo: %w", decodeErr)
	}
	if envErr := out.err("getuserinfo"); envErr != nil {
		return "", envErr
	}
	if strings.TrimSpace(out.UserID) == "" {
		return "", errors.New("wecom sso: getuserinfo missing userid (not an internal member?)")
	}
	return strings.TrimSpace(out.UserID), nil
}

func (c *wecomSSOClient) userDetail(
	ctx context.Context, accessToken, userID string,
) (*IMSSOUserInfo, error) {
	q := url.Values{}
	q.Set("access_token", accessToken)
	q.Set("userid", userID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.baseURL+"/cgi-bin/user/get?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("wecom sso: user/get request: %w", secutils.RedactError(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("wecom sso: user/get status %d", resp.StatusCode)
	}
	var out struct {
		weComEnvelope
		UserID   string `json:"userid"`
		Name     string `json:"name"`
		Email    string `json:"email"`
		Position string `json:"position"`
	}
	if decodeErr := json.NewDecoder(resp.Body).Decode(&out); decodeErr != nil {
		return nil, fmt.Errorf("wecom sso: decode user/get: %w", decodeErr)
	}
	if envErr := out.err("user/get"); envErr != nil {
		return nil, envErr
	}
	resolvedID := strings.TrimSpace(out.UserID)
	if resolvedID == "" {
		resolvedID = userID
	}
	return &IMSSOUserInfo{
		Provider:       IMProviderWeCom,
		ExternalUserID: resolvedID,
		Name:           out.Name,
		Email:          out.Email,
	}, nil
}

// imSSOCredentialReady 报告某渠道的凭据是否齐全（供状态查询；不返回任何值）。
func imSSOCredentialReady(provider string) bool {
	switch provider {
	case IMProviderDingTalk:
		return strings.TrimSpace(os.Getenv(DingTalkAppKeyEnv)) != "" &&
			strings.TrimSpace(os.Getenv(DingTalkAppSecretEnv)) != ""
	case IMProviderFeishu:
		return strings.TrimSpace(os.Getenv(FeishuAppIDEnv)) != "" &&
			strings.TrimSpace(os.Getenv(FeishuAppSecretEnv)) != ""
	case IMProviderWeCom:
		return strings.TrimSpace(os.Getenv(WeComCorpIDEnv)) != "" &&
			strings.TrimSpace(os.Getenv(WeComAgentIDEnv)) != "" &&
			strings.TrimSpace(os.Getenv(WeComAppSecretEnv)) != ""
	default:
		return false
	}
}

// imSSOHTTPTimeout 是单次外呼的兜底超时（SSRF 客户端已带 30s，这里再收一层）。
const imSSOHTTPTimeout = 20 * time.Second

// 任务188/A99：统一 SSO 服务在签发本地 token 前必须完成的**账号生命周期**校验。
//
// 为什么放在服务层而不是 handler：绑定、登录、以及将来可能新增的渠道入口
// 都要过同一道闸，写在 handler 里迟早会漏一处。这里的两个拒绝原因分开记，
// 是为了排障时能区分"人已离职"与"令牌被吊销但账号仍活跃"。
var (
	// ErrSSOAccountInactive 账号已停用（离职冻结）。
	ErrSSOAccountInactive = errors.New("sso: account is disabled")
	// ErrSSOAccountRevoked 账号令牌已被吊销（任务 157 离职/强制下线）。
	ErrSSOAccountRevoked = errors.New("sso: account tokens revoked")
)

// imSSOAccountGuard 是账号生命周期校验的窄面（nil 表示不校验，仅测试用）。
type imSSOAccountGuard interface {
	// CheckLoginAllowed 在签发 token 前校验账号可登录。
	CheckLoginAllowed(ctx context.Context, user *types.User) error
}

// ssoAccountGuard 用 users 表字段实现校验：IsActive + TokensRevokedAfter。
//
// 语义（与 middleware/auth.go 的吊销判定对齐）：
//   - `!IsActive` → 停用，拒签发；
//   - `TokensRevokedAfter != nil` → 曾经被吊销。此时**不代表永久禁止登录**：
//     管理员重新启用账号后应能再次登录（新签发的 token 的 iat 会大于水位）。
//     所以这里只在"账号仍处于停用"时拒绝；活跃账号有水位时放行，
//     由中间件按 iat 逐请求判定旧 token。
//
// 这样既不放过离职账号，也不会把"改密后重新登录"误判成离职。
type ssoAccountGuard struct{}

func (ssoAccountGuard) CheckLoginAllowed(_ context.Context, user *types.User) error {
	if user == nil {
		return ErrSSOAccountInactive
	}
	if !user.IsActive {
		return ErrSSOAccountInactive
	}
	return nil
}

var _ imSSOAccountGuard = ssoAccountGuard{}

// imSSOAuditSink 记录 SSO 拒绝签发（离职/冻结）与绑定结果。
type imSSOAuditSink interface {
	Log(ctx context.Context, entry *types.AuditLog) error
}

// logIMSSODenied 写一条 SSO 拒绝审计（失败不阻断拒绝）。
func logIMSSODenied(
	ctx context.Context, sink imSSOAuditSink, provider, userID, reason string, tenantID uint64,
) {
	if sink == nil {
		return
	}
	payload, err := json.Marshal(map[string]any{
		"provider": provider,
		"reason":   reason,
		"user_id":  userID,
	})
	if err != nil {
		return
	}
	logger.Warnf(ctx, "sso denied: provider=%s user=%s reason=%s", provider, userID, reason)
	_ = sink.Log(ctx, &types.AuditLog{
		TenantID:    tenantID,
		ActorUserID: userID,
		Action:      types.AuditActionSSODeniedInactive,
		TargetType:  "auth_sso",
		TargetID:    provider,
		Outcome:     types.AuditOutcomeDenied,
		Details:     types.JSON(payload),
	})
}
