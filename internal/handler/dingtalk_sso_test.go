package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ssoStub 让 handler 层测试不触发真实钉钉网络调用。
// 只验证前置校验（nonce/state/auth_code）及错误映射。
type ssoStub struct {
	bindFn        func(ctx context.Context, userID, authCode string) (*types.ExternalIdentity, error)
	lastProvision types.TenantProvisioningMode
}

func (s *ssoStub) GetAuthorizeURL(
	ctx context.Context, redirectURI string,
) (string, string, string, error) {
	return "https://login.dingtalk.com/oauth2/auth?x=1", "state", "nonce", nil
}

func (s *ssoStub) LoginWithDingTalk(
	ctx context.Context, authCode string, provisioning types.TenantProvisioningMode,
) (*types.OIDCCallbackResponse, error) {
	s.lastProvision = provisioning
	return &types.OIDCCallbackResponse{Success: true, Message: "ok"}, nil
}

func (s *ssoStub) BindDingTalkToUser(
	ctx context.Context, userID, authCode string,
) (*types.ExternalIdentity, error) {
	if s.bindFn != nil {
		return s.bindFn(ctx, userID, authCode)
	}
	return &types.ExternalIdentity{
		ID:              "id-1",
		UserID:          userID,
		Source:          "dingtalk",
		ExternalUserID:  "dt-1",
		ExternalUnionID: "union-1",
	}, nil
}

func newSSORouter(h *DingTalkSSOHandler) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	// c.Error(AppError) 的状态码映射由 ErrorHandler 完成；缺了它
	// 一律返回 200，测试就变成"看起来没拒绝"。
	r.Use(gin.Recovery(), middleware.ErrorHandler())
	r.GET("/auth/dingtalk/config", h.Config)
	r.GET("/auth/dingtalk/url", h.AuthorizeURL)
	r.POST("/auth/dingtalk/callback", h.Callback)
	r.POST("/auth/dingtalk/bind", func(c *gin.Context) {
		if uid := c.GetHeader("X-Test-User-ID"); uid != "" {
			c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), types.UserIDContextKey, uid))
		}
		h.BindCallback(c)
	})
	return r
}

func postCallback(t *testing.T, r *gin.Engine, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/auth/dingtalk/callback", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// 未配置凭据时 config 报 enabled=false，授权与回调返回 404（视为未启用）。
func TestDingTalkSSOUnconfigured(t *testing.T) {
	r := newSSORouter(NewDingTalkSSOHandler(nil))

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/auth/dingtalk/config", nil))
	assert.Equal(t, http.StatusOK, w.Code)
	var res struct {
		Enabled bool `json:"enabled"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
	assert.False(t, res.Enabled, "未配置时前端应隐藏入口")

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/auth/dingtalk/url?redirect_uri=http://x/cb", nil))
	assert.Equal(t, http.StatusNotFound, w.Code, "未启用时不得暴露端点")

	w = postCallback(t, r, `{"auth_code":"x"}`, nil)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

// 缺少 nonce cookie → 回调被拒（防授权码重放）。
// 这是本 handler 最关键的安全断言：没有它，攻击者可以把自己的
// authCode 塞给受害者，完成登录绑定。
func TestDingTalkCallbackRequiresNonceCookie(t *testing.T) {
	h := NewDingTalkSSOHandler(&ssoStub{}) // 不走真实网络：非空即可，测的是前置校验
	r := newSSORouter(h)

	w := postCallback(t, r, `{"auth_code":"code-1"}`, nil)
	assert.Equal(t, http.StatusUnauthorized, w.Code,
		"没有 nonce cookie 必须拒绝（防重放）")

	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	assert.NotContains(t, w.Body.String(), "code-1", "错误响应不应回显授权码")
}

// state 与 cookie 中的 nonce 不匹配 → 拒绝。
func TestDingTalkCallbackRejectsMismatchedNonce(t *testing.T) {
	h := NewDingTalkSSOHandler(&ssoStub{})
	r := newSSORouter(h)

	// 用一个"别处签发"的 state（nonce 不同）
	state, err := secutils.SignOIDCState(&secutils.OIDCStatePayload{
		Nonce: "attacker-nonce", RedirectURI: "http://x/cb",
	})
	require.NoError(t, err)

	cookie := &http.Cookie{Name: "dingtalk_sso_nonce", Value: "victim-nonce"}
	w := postCallback(t, r, `{"auth_code":"c","state":"`+state+`"}`, cookie)
	assert.Equal(t, http.StatusUnauthorized, w.Code, "state 与 cookie 不一致必须拒绝")
}

// 伪造/篡改的 state（签名无效）→ 拒绝。
func TestDingTalkCallbackRejectsForgedState(t *testing.T) {
	h := NewDingTalkSSOHandler(&ssoStub{})
	r := newSSORouter(h)
	cookie := &http.Cookie{Name: "dingtalk_sso_nonce", Value: "n1"}
	w := postCallback(t, r, `{"auth_code":"c","state":"forged.state.value"}`, cookie)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

// 缺 auth_code → 400。
func TestDingTalkCallbackRequiresAuthCode(t *testing.T) {
	h := NewDingTalkSSOHandler(&ssoStub{})
	r := newSSORouter(h)
	state, err := secutils.SignOIDCState(&secutils.OIDCStatePayload{
		Nonce: "n1", RedirectURI: "http://x/cb",
	})
	require.NoError(t, err)
	cookie := &http.Cookie{Name: "dingtalk_sso_nonce", Value: "n1"}
	w := postCallback(t, r, `{"state":"`+state+`"}`, cookie)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

// TestDingTalkCallbackReturnsRedirectPath（收口 P2-1）：
// 登录成功响应必须回带 state 签名载荷里的站内回跳路径。
//
// 这是钉钉渠道的批示免登 Deep Link 能否生效的关键：没有 redirect_path，
// 前端只能回首页，IM 卡片里的 `/platform/my-collaboration?directive_id=x`
// 在钉钉用户身上就失效了（飞书/企微早已支持）。
func TestDingTalkCallbackReturnsRedirectPath(t *testing.T) {
	h := NewDingTalkSSOHandler(&ssoStub{})
	r := newSSORouter(h)

	const wantPath = "/platform/my-collaboration?directive_id=d-42"
	state, err := secutils.SignOIDCState(&secutils.OIDCStatePayload{
		Nonce: "n-login", RedirectURI: "http://x/login",
		Provider: "dingtalk", Mode: "login", RedirectPath: wantPath,
	})
	require.NoError(t, err)
	cookie := &http.Cookie{Name: "dingtalk_sso_nonce", Value: "n-login"}

	w := postCallback(t, r, `{"auth_code":"c","state":"`+state+`"}`, cookie)
	require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())

	var resp map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, wantPath, resp["redirect_path"],
		"回调响应必须回带签名载荷里的站内回跳路径")
}

// TestDingTalkCallbackSanitizesUnsafeRedirectPath（收口 P2-1 负对照）：
// 即便载荷里混入了危险路径，响应也必须是白名单归一后的结果（空串）。
func TestDingTalkCallbackSanitizesUnsafeRedirectPath(t *testing.T) {
	h := NewDingTalkSSOHandler(&ssoStub{})
	r := newSSORouter(h)

	// 直接构造载荷（跳过 AuthorizeURL 的归一），模拟旧版本写入的危险值。
	state, err := secutils.SignOIDCState(&secutils.OIDCStatePayload{
		Nonce: "n-evil", RedirectURI: "http://x/login",
		Provider: "dingtalk", Mode: "login", RedirectPath: "//evil.com/steal",
	})
	require.NoError(t, err)
	cookie := &http.Cookie{Name: "dingtalk_sso_nonce", Value: "n-evil"}

	w := postCallback(t, r, `{"auth_code":"c","state":"`+state+`"}`, cookie)
	require.Equal(t, http.StatusOK, w.Code)
	var resp map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, "", resp["redirect_path"], "危险路径必须归一为空串，绝不外泄")
}

func postBind(
	t *testing.T, r *gin.Engine, userID, body string, cookie *http.Cookie,
) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/auth/dingtalk/bind", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	if userID != "" {
		req.Header.Set("X-Test-User-ID", userID)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestDingTalkBindCallback_GuardsAndResponses(t *testing.T) {
	state, err := secutils.SignOIDCState(&secutils.OIDCStatePayload{
		Nonce: "bind-n1", RedirectURI: "http://x/platform/settings?section=userprofile",
	})
	require.NoError(t, err)
	cookie := &http.Cookie{Name: "dingtalk_sso_nonce", Value: "bind-n1"}

	// 1. 未启用 → 404
	w := postBind(t, newSSORouter(NewDingTalkSSOHandler(nil)), "user-1", `{"auth_code":"c","state":"`+state+`"}`, cookie)
	assert.Equal(t, http.StatusNotFound, w.Code)

	// 2. 未登录 → 401
	r := newSSORouter(NewDingTalkSSOHandler(&ssoStub{}))
	w = postBind(t, r, "", `{"auth_code":"c","state":"`+state+`"}`, cookie)
	assert.Equal(t, http.StatusUnauthorized, w.Code)

	// 3. 缺 nonce cookie → 400（不返回 401 避免前端拦截器误触发刷新 token）
	w = postBind(t, r, "user-1", `{"auth_code":"c","state":"`+state+`"}`, nil)
	assert.Equal(t, http.StatusBadRequest, w.Code)

	// 4. 冲突 → 409
	conflictRouter := newSSORouter(NewDingTalkSSOHandler(&ssoStub{
		bindFn: func(ctx context.Context, userID, authCode string) (*types.ExternalIdentity, error) {
			return nil, service.ErrIdentityAlreadyBound
		},
	}))
	w = postBind(t, conflictRouter, "user-1", `{"auth_code":"c","state":"`+state+`"}`, cookie)
	assert.Equal(t, http.StatusConflict, w.Code)

	// 5. 成功 → 200 返回绑定记录
	w = postBind(t, r, "user-1", `{"auth_code":"c","state":"`+state+`"}`, cookie)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"dt-1"`)
}

func TestDingTalkAuthorizeURLStateMode(t *testing.T) {
	r := newSSORouter(NewDingTalkSSOHandler(&ssoStub{}))

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/auth/dingtalk/url?redirect_uri=http://x/cb&state_mode=bind", nil))
	assert.Equal(t, http.StatusOK, w.Code)

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/auth/dingtalk/url?redirect_uri=http://x/cb&state_mode=evil", nil))
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

// 任务138/#9：② Nginx/Caddy 反代 HTTPS（X-Forwarded-Proto: https 或 X-Forwarded-Ssl: on）下，
// OAuth 状态 Cookie 必须正确标记 Secure=true 与 HttpOnly=true。
func TestDingTalkAuthorizeURL_ProxiedHTTPSSetsSecureCookies(t *testing.T) {
	r := newSSORouter(NewDingTalkSSOHandler(&ssoStub{}))

	// 1. 普通 HTTP 请求 -> Secure=false, HttpOnly=true
	wHTTP := httptest.NewRecorder()
	reqHTTP := httptest.NewRequest(http.MethodGet, "/auth/dingtalk/url?redirect_uri=http://x/cb&state_mode=login", nil)
	r.ServeHTTP(wHTTP, reqHTTP)
	require.Equal(t, http.StatusOK, wHTTP.Code)
	cookiesHTTP := wHTTP.Result().Cookies()
	require.NotEmpty(t, cookiesHTTP)
	for _, ck := range cookiesHTTP {
		assert.False(t, ck.Secure, "plain HTTP cookie %s should not set Secure", ck.Name)
		assert.True(t, ck.HttpOnly, "cookie %s must be HttpOnly", ck.Name)
	}

	// 2. X-Forwarded-Proto: https -> Secure=true, HttpOnly=true
	wHTTPS := httptest.NewRecorder()
	reqHTTPS := httptest.NewRequest(http.MethodGet, "/auth/dingtalk/url?redirect_uri=https://x/cb&state_mode=bind", nil)
	reqHTTPS.Header.Set("X-Forwarded-Proto", "https")
	r.ServeHTTP(wHTTPS, reqHTTPS)
	require.Equal(t, http.StatusOK, wHTTPS.Code)
	cookiesHTTPS := wHTTPS.Result().Cookies()
	var foundNonce, foundMode bool
	for _, ck := range cookiesHTTPS {
		if ck.Name == dingtalkNonceCookie {
			foundNonce = true
			assert.True(t, ck.Secure, "X-Forwarded-Proto: https must set Secure=true on nonce cookie")
			assert.True(t, ck.HttpOnly)
		}
		if ck.Name == dingtalkStateModeCookie {
			foundMode = true
			assert.Equal(t, "bind", ck.Value)
			assert.True(t, ck.Secure, "X-Forwarded-Proto: https must set Secure=true on state_mode cookie")
			assert.True(t, ck.HttpOnly)
		}
	}
	assert.True(t, foundNonce, "must set dingtalk_sso_nonce cookie")
	assert.True(t, foundMode, "must set dingtalk_oauth_state_mode cookie")

	// 3. X-Forwarded-Ssl: on -> Secure=true
	wSSL := httptest.NewRecorder()
	reqSSL := httptest.NewRequest(http.MethodGet, "/auth/dingtalk/url?redirect_uri=https://x/cb", nil)
	reqSSL.Header.Set("X-Forwarded-Ssl", "on")
	r.ServeHTTP(wSSL, reqSSL)
	require.Equal(t, http.StatusOK, wSSL.Code)
	for _, ck := range wSSL.Result().Cookies() {
		assert.True(t, ck.Secure, "X-Forwarded-Ssl: on must set Secure=true on %s", ck.Name)
	}
}

// 任务138/#9：③ 篡改 dingtalk_oauth_state_mode Cookie 或跨模式混用签名 state 时验签失败拒绝。
func TestDingTalkCallback_RejectsTamperedStateModeCookieAndCrossModeState(t *testing.T) {
	stub := &ssoStub{}
	r := newSSORouter(NewDingTalkSSOHandler(stub))

	loginState, err := secutils.SignOIDCState(&secutils.OIDCStatePayload{
		Nonce:       "n-login",
		RedirectURI: "https://x/cb",
		Mode:        "login",
	})
	require.NoError(t, err)

	bindState, err := secutils.SignOIDCState(&secutils.OIDCStatePayload{
		Nonce:       "n-bind",
		RedirectURI: "https://x/cb",
		Mode:        "bind",
	})
	require.NoError(t, err)

	// 1. 篡改 dingtalk_oauth_state_mode Cookie 为 "bind" 后调用登录 Callback -> 401 拒绝
	req1 := httptest.NewRequest(
		http.MethodPost,
		"/auth/dingtalk/callback",
		bytes.NewReader([]byte(`{"auth_code":"c1","state":"`+loginState+`"}`)),
	)
	req1.Header.Set("Content-Type", "application/json")
	req1.AddCookie(&http.Cookie{Name: dingtalkNonceCookie, Value: "n-login"})
	req1.AddCookie(&http.Cookie{Name: dingtalkStateModeCookie, Value: "bind"}) // 篡改!
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, req1)
	assert.Equal(t, http.StatusUnauthorized, w1.Code, "篡改 state_mode cookie 必须被登录回调拒绝")

	// 2. 用 bind 模式签发的 state 去调登录 Callback（即使把 cookie 改成 login）-> 401 拒绝
	req2 := httptest.NewRequest(
		http.MethodPost,
		"/auth/dingtalk/callback",
		bytes.NewReader([]byte(`{"auth_code":"c2","state":"`+bindState+`"}`)),
	)
	req2.Header.Set("Content-Type", "application/json")
	req2.AddCookie(&http.Cookie{Name: dingtalkNonceCookie, Value: "n-bind"})
	req2.AddCookie(&http.Cookie{Name: dingtalkStateModeCookie, Value: "login"})
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	assert.Equal(t, http.StatusUnauthorized, w2.Code, "bind 签名 state 不得用于 login 回调")

	// 3. 用 login 模式签发的 state 去调绑定 BindCallback（即使篡改 cookie 为 bind）-> 400 拒绝
	req3 := httptest.NewRequest(
		http.MethodPost,
		"/auth/dingtalk/bind",
		bytes.NewReader([]byte(`{"auth_code":"c3","state":"`+loginState+`"}`)),
	)
	req3.Header.Set("Content-Type", "application/json")
	req3.Header.Set("X-Test-User-ID", "user-1")
	req3.AddCookie(&http.Cookie{Name: dingtalkNonceCookie, Value: "n-login"})
	req3.AddCookie(&http.Cookie{Name: dingtalkStateModeCookie, Value: "bind"})
	w3 := httptest.NewRecorder()
	r.ServeHTTP(w3, req3)
	assert.Equal(t, http.StatusBadRequest, w3.Code, "login 签名 state 不得用于 bind 回调")

	// 4. 正对照：login 签名 state + 正确的 state_mode=login Cookie + provisioning 透传 -> 200
	req4 := httptest.NewRequest(
		http.MethodPost,
		"/auth/dingtalk/callback",
		bytes.NewReader([]byte(`{"auth_code":"c4","state":"`+loginState+`"}`)),
	)
	req4.Header.Set("Content-Type", "application/json")
	req4.AddCookie(&http.Cookie{Name: dingtalkNonceCookie, Value: "n-login"})
	req4.AddCookie(&http.Cookie{Name: dingtalkStateModeCookie, Value: "login"})
	w4 := httptest.NewRecorder()
	r.ServeHTTP(w4, req4)
	assert.Equal(t, http.StatusOK, w4.Code)
	assert.Equal(t, types.TenantProvisioningTenantless, stub.lastProvision, "默认 provisioning 应为 tenantless")
}
