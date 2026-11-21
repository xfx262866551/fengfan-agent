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
	bindFn func(ctx context.Context, userID, authCode string) (*types.ExternalIdentity, error)
}

func (s *ssoStub) GetAuthorizeURL(
	ctx context.Context, redirectURI string,
) (string, string, string, error) {
	return "https://login.dingtalk.com/oauth2/auth?x=1", "state", "nonce", nil
}

func (s *ssoStub) LoginWithDingTalk(
	ctx context.Context, authCode string, provisioning types.TenantProvisioningMode,
) (*types.OIDCCallbackResponse, error) {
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
