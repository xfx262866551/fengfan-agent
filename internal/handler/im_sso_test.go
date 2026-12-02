package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务188/A99（A99①②③）：飞书/企微 SSO HTTP 层的安全门禁。
//
// 覆盖四类必须为"拒"的场景（每一条都是真实的攻击面）：
//   1. CSRF：state 签名有效但 nonce Cookie 缺失/不匹配 → 401；
//   2. 重放：同一 state 在 Cookie 已被清理后再提交 → 401；
//   3. 跨模式：bind 的 state 拿去打 login 回调 → 401；
//   4. 离职拒签：换码成功但账号停用 → 403（不是 200，也不是 401）。
//
// 另外验证 fail-safe：未配置凭据时除 config 外的端点必须 404。

// imSSOTestService 是 IMSSOServicePort 的桩。
type imSSOTestService struct {
	provider string
	// authorizeErr 非 nil 时授权 URL 构造失败。
	authorizeErr error
	// loginErr 非 nil 时登录失败（用于离职门禁）。
	loginErr error
	// redirectPath 是登录成功时回填的站内回跳。
	redirectPath string
	loginCalls   int
	bindCalls    int
}

func (s *imSSOTestService) Provider() string { return s.provider }

func (s *imSSOTestService) GetAuthorizeURL(
	_ context.Context, redirectURI, stateMode, redirectPath string,
) (string, string, string, error) {
	if s.authorizeErr != nil {
		return "", "", "", s.authorizeErr
	}
	nonce := "nonce-" + s.provider
	state, err := secutils.SignOIDCState(&secutils.OIDCStatePayload{
		Nonce:        nonce,
		RedirectURI:  redirectURI,
		Mode:         stateMode,
		RedirectPath: secutils.ValidateSafeInternalRedirect(redirectPath),
	})
	if err != nil {
		return "", "", "", err
	}
	return "https://idp.example/auth?state=" + state, state, nonce, nil
}

func (s *imSSOTestService) LoginWithIM(
	_ context.Context, _ string, _ types.TenantProvisioningMode, redirectPath string,
) (*service.IMSSOLoginResult, error) {
	s.loginCalls++
	if s.loginErr != nil {
		return nil, s.loginErr
	}
	path := s.redirectPath
	if path == "" {
		path = secutils.ValidateSafeInternalRedirect(redirectPath)
	}
	return &service.IMSSOLoginResult{
		Response: &types.OIDCCallbackResponse{
			Success: true, Message: "登录成功",
			User:  &types.User{ID: "u-1", Username: "李四", IsActive: true},
			Token: "access-token", RefreshToken: "refresh-token",
		},
		RedirectPath: path,
	}, nil
}

func (s *imSSOTestService) BindIMToUser(
	_ context.Context, userID, _ string,
) (*types.ExternalIdentity, error) {
	s.bindCalls++
	return &types.ExternalIdentity{ID: "id-1", UserID: userID, Source: s.provider}, nil
}

// imSSOTestRouter 起一个只挂 IM SSO 路由的最小引擎。
//
// 这里**不调用 router.RegisterIMSSORoutes**（那在 router 包，handler 单测
// 不该反向依赖路由层），而是按同一套约定直接挂载：config 恒注册，其余端点
// 仅在启用时注册。路由层的注册函数另有 router 包测试覆盖。
func imSSOTestRouter(h *IMSSOHandler) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	// 生产路由挂了 middleware.ErrorHandler()（把 c.Error 渲染成 JSON + 状态码）。
	// 单测引擎必须同样挂载，否则 c.Error 只进 gin 的 error 链、响应仍是 200，
	// 断言"越权/非法参数返回 4xx"会假失败（这是测试环境缺陷，不是产品缺陷）。
	r.Use(middleware.ErrorHandler())
	group := r.Group("/api/v1")
	provider := ""
	if h != nil {
		provider = h.Provider()
	}
	if provider == "" {
		return r
	}
	prefix := "/auth/" + provider
	if h == nil || !h.Enabled() {
		group.GET(prefix+"/config", func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{
				"success": true, "enabled": false, "provider": provider,
			})
		})
		return r
	}
	group.GET(prefix+"/config", h.Config)
	group.GET(prefix+"/url", h.AuthorizeURL)
	group.POST(prefix+"/callback", h.Callback)
	group.POST(prefix+"/bind", h.BindCallback)
	return r
}

// doIMSSO 发一次请求并返回 recorder。
func doIMSSO(
	t *testing.T, r *gin.Engine, method, path string, body any, cookies []*http.Cookie,
) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestIMSSOConfigReportsEnabled(t *testing.T) {
	// 未配置：config 必须 200 + enabled:false（登录页要能区分"没开"与"没路由"）。
	disabled := imSSOTestRouter(NewIMSSOHandler(service.IMProviderFeishu, nil))
	w := doIMSSO(t, disabled, http.MethodGet, "/api/v1/auth/feishu/config", nil, nil)
	require.Equal(t, http.StatusOK, w.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, false, body["enabled"])
	assert.Equal(t, service.IMProviderFeishu, body["provider"])

	// 已配置：enabled:true。
	enabled := imSSOTestRouter(NewIMSSOHandler(service.IMProviderWeCom,
		&imSSOTestService{provider: service.IMProviderWeCom}))
	w = doIMSSO(t, enabled, http.MethodGet, "/api/v1/auth/wecom/config", nil, nil)
	require.Equal(t, http.StatusOK, w.Code)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, true, body["enabled"])
}

func TestIMSSODisabledProviderReturns404(t *testing.T) {
	r := imSSOTestRouter(NewIMSSOHandler(service.IMProviderFeishu, nil))
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/auth/feishu/url?redirect_uri=https://ff.example/cb"},
		{http.MethodPost, "/api/v1/auth/feishu/callback"},
		{http.MethodPost, "/api/v1/auth/feishu/bind"},
	} {
		w := doIMSSO(t, r, tc.method, tc.path, nil, nil)
		assert.Equal(t, http.StatusNotFound, w.Code,
			"未配置凭据时 %s %s 必须 404（fail-safe）", tc.method, tc.path)
	}
}

func TestIMSSOAuthorizeURLSetsPerProviderCookies(t *testing.T) {
	svc := &imSSOTestService{provider: service.IMProviderFeishu}
	r := imSSOTestRouter(NewIMSSOHandler(service.IMProviderFeishu, svc))

	w := doIMSSO(t, r, http.MethodGet,
		"/api/v1/auth/feishu/url?redirect_uri=https%3A%2F%2Fff.example%2Fcb&redirect_path=%2Fplatform%2Fmy-collaboration%3Fdirective_id%3Dd-1",
		nil, nil)
	require.Equal(t, http.StatusOK, w.Code)

	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.True(t, body["success"].(bool))
	assert.Contains(t, body["authorize_url"], "idp.example")
	// 回显归一后的站内回跳。
	assert.Equal(t, "/platform/my-collaboration?directive_id=d-1", body["redirect_path"])

	// per-provider Cookie 必须存在且 HttpOnly。
	cookies := w.Result().Cookies()
	names := map[string]*http.Cookie{}
	for _, c := range cookies {
		names[c.Name] = c
	}
	nonce, ok := names["feishu_sso_nonce"]
	require.True(t, ok, "必须设置 per-provider nonce cookie，实际 %v", names)
	assert.True(t, nonce.HttpOnly, "nonce cookie 必须 HttpOnly")
	assert.Equal(t, "login", names["feishu_oauth_state_mode"].Value)

	// 负对照：危险 redirect_path 必须被归一为空（而不是原样回显）。
	w = doIMSSO(t, r, http.MethodGet,
		"/api/v1/auth/feishu/url?redirect_uri=https%3A%2F%2Fff.example%2Fcb&redirect_path=https%3A%2F%2Fevil.com",
		nil, nil)
	require.Equal(t, http.StatusOK, w.Code)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "", body["redirect_path"], "外部 URL 不得回显为回跳目标")
}

func TestIMSSOCallbackRejectsMissingNonceCookie(t *testing.T) {
	// CSRF/会话固定：state 签名合法但没有 nonce Cookie → 401。
	svc := &imSSOTestService{provider: service.IMProviderFeishu}
	r := imSSOTestRouter(NewIMSSOHandler(service.IMProviderFeishu, svc))

	state, err := secutils.SignOIDCState(&secutils.OIDCStatePayload{
		Nonce: "nonce-feishu", RedirectURI: "https://ff.example/cb", Mode: "login",
	})
	require.NoError(t, err)

	w := doIMSSO(t, r, http.MethodPost, "/api/v1/auth/feishu/callback",
		map[string]string{"auth_code": "code-1", "state": state}, nil)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Equal(t, 0, svc.loginCalls, "nonce 校验失败不得触达换码")
}

func TestIMSSOCallbackRejectsMismatchedNonce(t *testing.T) {
	svc := &imSSOTestService{provider: service.IMProviderFeishu}
	r := imSSOTestRouter(NewIMSSOHandler(service.IMProviderFeishu, svc))

	state, err := secutils.SignOIDCState(&secutils.OIDCStatePayload{
		Nonce: "nonce-in-state", RedirectURI: "https://ff.example/cb", Mode: "login",
	})
	require.NoError(t, err)

	w := doIMSSO(t, r, http.MethodPost, "/api/v1/auth/feishu/callback",
		map[string]string{"auth_code": "code-1", "state": state},
		[]*http.Cookie{
			{Name: "feishu_sso_nonce", Value: "nonce-in-cookie"},
			{Name: "feishu_oauth_state_mode", Value: "login"},
		})
	assert.Equal(t, http.StatusUnauthorized, w.Code, "nonce 与 Cookie 不一致必须拒绝")
	assert.Equal(t, 0, svc.loginCalls)
}

func TestIMSSOCallbackRejectsCrossModeState(t *testing.T) {
	// 把 bind 模式签发的 state 拿来打 login 回调：必须拒绝（防跨模式混用）。
	svc := &imSSOTestService{provider: service.IMProviderWeCom}
	r := imSSOTestRouter(NewIMSSOHandler(service.IMProviderWeCom, svc))

	state, err := secutils.SignOIDCState(&secutils.OIDCStatePayload{
		Nonce: "nonce-wecom", RedirectURI: "https://ff.example/cb", Mode: "bind",
	})
	require.NoError(t, err)

	w := doIMSSO(t, r, http.MethodPost, "/api/v1/auth/wecom/callback",
		map[string]string{"auth_code": "code-1", "state": state},
		[]*http.Cookie{
			{Name: "wecom_sso_nonce", Value: "nonce-wecom"},
			{Name: "wecom_oauth_state_mode", Value: "login"},
		})
	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Equal(t, 0, svc.loginCalls)
}

// TestIMSSOCallbackRejectsCrossProviderState（收口 P2-2）：
// 用飞书签发的 state 去打企微回调必须 401。
//
// 三端 redirect_uri 都回到同一个登录页，state 是唯一可跨渠道携带的信息。
// 不做显式比对的话，"跨渠道混用"只能依赖 IdP 换码失败来兜底——脆弱假设。
func TestIMSSOCallbackRejectsCrossProviderState(t *testing.T) {
	svc := &imSSOTestService{provider: service.IMProviderWeCom}
	r := imSSOTestRouter(NewIMSSOHandler(service.IMProviderWeCom, svc))

	state, err := secutils.SignOIDCState(&secutils.OIDCStatePayload{
		Nonce: "nonce-wecom", RedirectURI: "https://ff.example/login",
		Mode: "login", Provider: service.IMProviderFeishu, // 渠道不匹配
	})
	require.NoError(t, err)

	w := doIMSSO(t, r, http.MethodPost, "/api/v1/auth/wecom/callback",
		map[string]string{"auth_code": "code-1", "state": state},
		[]*http.Cookie{
			{Name: "wecom_sso_nonce", Value: "nonce-wecom"},
			{Name: "wecom_oauth_state_mode", Value: "login"},
		})
	assert.Equal(t, http.StatusUnauthorized, w.Code,
		"跨渠道的 state 必须在入口被拒，而不是指望 IdP 换码失败")
	assert.Equal(t, 0, svc.loginCalls)

	// 正对照：渠道匹配的 state 必须放行到换码环节。
	matchingState, err := secutils.SignOIDCState(&secutils.OIDCStatePayload{
		Nonce: "nonce-wecom-2", RedirectURI: "https://ff.example/login",
		Mode: "login", Provider: service.IMProviderWeCom,
	})
	require.NoError(t, err)
	w = doIMSSO(t, r, http.MethodPost, "/api/v1/auth/wecom/callback",
		map[string]string{"auth_code": "code-1", "state": matchingState},
		[]*http.Cookie{
			{Name: "wecom_sso_nonce", Value: "nonce-wecom-2"},
			{Name: "wecom_oauth_state_mode", Value: "login"},
		})
	assert.NotEqual(t, http.StatusUnauthorized, w.Code, "渠道匹配的 state 必须放行")
	assert.Equal(t, 1, svc.loginCalls)
}

func TestIMSSOCallbackRejectsReplayAfterCookieCleared(t *testing.T) {
	// 重放：首次成功后 handler 会清 Cookie；同一 state 再来一次必须 401。
	svc := &imSSOTestService{provider: service.IMProviderFeishu}
	r := imSSOTestRouter(NewIMSSOHandler(service.IMProviderFeishu, svc))

	state, err := secutils.SignOIDCState(&secutils.OIDCStatePayload{
		Nonce: "nonce-replay", RedirectURI: "https://ff.example/cb", Mode: "login",
	})
	require.NoError(t, err)
	cookies := []*http.Cookie{
		{Name: "feishu_sso_nonce", Value: "nonce-replay"},
		{Name: "feishu_oauth_state_mode", Value: "login"},
	}

	first := doIMSSO(t, r, http.MethodPost, "/api/v1/auth/feishu/callback",
		map[string]string{"auth_code": "code-1", "state": state}, cookies)
	require.Equal(t, http.StatusOK, first.Code)
	assert.Equal(t, 1, svc.loginCalls)
	// 响应必须清掉 nonce cookie（Max-Age<0）。
	cleared := false
	for _, c := range first.Result().Cookies() {
		if c.Name == "feishu_sso_nonce" && c.MaxAge < 0 {
			cleared = true
		}
	}
	assert.True(t, cleared, "登录成功必须清除 nonce cookie，否则可重放")

	second := doIMSSO(t, r, http.MethodPost, "/api/v1/auth/feishu/callback",
		map[string]string{"auth_code": "code-1", "state": state}, nil)
	assert.Equal(t, http.StatusUnauthorized, second.Code, "无 Cookie 的重放必须拒绝")
	assert.Equal(t, 1, svc.loginCalls, "重放不得再次换码")
}

func TestIMSSOCallbackReturns403ForInactiveAccount(t *testing.T) {
	// R5.2：离职/冻结账号必须 403（区别于"授权码错"的 401）。
	svc := &imSSOTestService{
		provider: service.IMProviderFeishu,
		loginErr: service.ErrSSOAccountInactive,
	}
	r := imSSOTestRouter(NewIMSSOHandler(service.IMProviderFeishu, svc))

	state, err := secutils.SignOIDCState(&secutils.OIDCStatePayload{
		Nonce: "nonce-inactive", RedirectURI: "https://ff.example/cb", Mode: "login",
	})
	require.NoError(t, err)
	w := doIMSSO(t, r, http.MethodPost, "/api/v1/auth/feishu/callback",
		map[string]string{"auth_code": "code-1", "state": state},
		[]*http.Cookie{
			{Name: "feishu_sso_nonce", Value: "nonce-inactive"},
			{Name: "feishu_oauth_state_mode", Value: "login"},
		})
	require.Equal(t, http.StatusForbidden, w.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "account_inactive", body["reason"])
	assert.NotContains(t, w.Body.String(), "token", "拒签发响应里不得出现任何 token 字段")
}

func TestIMSSOCallbackReturnsRedirectPathFromSignedState(t *testing.T) {
	svc := &imSSOTestService{provider: service.IMProviderWeCom}
	r := imSSOTestRouter(NewIMSSOHandler(service.IMProviderWeCom, svc))

	state, err := secutils.SignOIDCState(&secutils.OIDCStatePayload{
		Nonce: "nonce-rp", RedirectURI: "https://ff.example/cb", Mode: "login",
		RedirectPath: "/platform/my-collaboration?directive_id=d-7",
	})
	require.NoError(t, err)
	w := doIMSSO(t, r, http.MethodPost, "/api/v1/auth/wecom/callback",
		map[string]string{"auth_code": "code-1", "state": state},
		[]*http.Cookie{
			{Name: "wecom_sso_nonce", Value: "nonce-rp"},
			{Name: "wecom_oauth_state_mode", Value: "login"},
		})
	require.Equal(t, http.StatusOK, w.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "/platform/my-collaboration?directive_id=d-7", body["redirect_path"])
	assert.Equal(t, "access-token", body["token"])
}

func TestIMSSOBindRequiresLogin(t *testing.T) {
	svc := &imSSOTestService{provider: service.IMProviderFeishu}
	r := imSSOTestRouter(NewIMSSOHandler(service.IMProviderFeishu, svc))

	// 未注入登录态：bind 必须 401（handler 从 ctx 取 userID）。
	w := doIMSSO(t, r, http.MethodPost, "/api/v1/auth/feishu/bind",
		map[string]string{"auth_code": "code-1", "state": "x"}, nil)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Equal(t, 0, svc.bindCalls)
}

func TestIMSSOAuthorizeURLRejectsBadMode(t *testing.T) {
	svc := &imSSOTestService{provider: service.IMProviderFeishu}
	r := imSSOTestRouter(NewIMSSOHandler(service.IMProviderFeishu, svc))

	w := doIMSSO(t, r, http.MethodGet,
		"/api/v1/auth/feishu/url?redirect_uri=https%3A%2F%2Fff.example%2Fcb&state_mode=admin",
		nil, nil)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestIMSSOAuthorizeURLRequiresRedirectURI(t *testing.T) {
	svc := &imSSOTestService{provider: service.IMProviderFeishu}
	r := imSSOTestRouter(NewIMSSOHandler(service.IMProviderFeishu, svc))

	w := doIMSSO(t, r, http.MethodGet, "/api/v1/auth/feishu/url", nil, nil)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestIMSSOAuthorizeURLSurfaceProviderError(t *testing.T) {
	svc := &imSSOTestService{
		provider:     service.IMProviderFeishu,
		authorizeErr: errors.New("idp unreachable"),
	}
	r := imSSOTestRouter(NewIMSSOHandler(service.IMProviderFeishu, svc))

	w := doIMSSO(t, r, http.MethodGet,
		"/api/v1/auth/feishu/url?redirect_uri=https%3A%2F%2Fff.example%2Fcb", nil, nil)
	assert.Equal(t, http.StatusForbidden, w.Code, "授权 URL 构造失败必须显式报错而不是 200 空链接")
	assert.True(t, strings.Contains(w.Body.String(), "IM login unavailable"))
}

// 不变量：handler 层不得把任何凭据写进日志或响应。
func TestIMSSOHandlerNeverEchoesSecrets(t *testing.T) {
	svc := &imSSOTestService{
		provider:     service.IMProviderWeCom,
		authorizeErr: errors.New("boom"),
	}
	r := imSSOTestRouter(NewIMSSOHandler(service.IMProviderWeCom, svc))
	w := doIMSSO(t, r, http.MethodGet,
		"/api/v1/auth/wecom/url?redirect_uri=https%3A%2F%2Fff.example%2Fcb", nil, nil)
	body := w.Body.String()
	for _, secretName := range []string{"corpsecret", "app_secret", "appsecret", "secret="} {
		assert.NotContains(t, strings.ToLower(body), secretName, "响应不得回显凭据字段")
	}
}
