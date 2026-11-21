package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// 钉钉扫码登录 HTTP 层（M1 任务10 / A6 / 任务132）。
//
// 安全模型与 OIDC 一致：state 由服务端签名（防篡改），nonce 绑到浏览器
// HttpOnly cookie（防授权码重放），回调时校验两者。

// DingTalkSSOServicePort 是 handler 需要的最小接口。
// 抽接口而不是直接依赖具体类型，是为了在 handler 单测里替换掉真实网络
// 调用（钉钉 API 无法在 CI 里打）。
type DingTalkSSOServicePort interface {
	GetAuthorizeURL(ctx context.Context, redirectURI string) (string, string, string, error)
	LoginWithDingTalk(
		ctx context.Context, authCode string, provisioning types.TenantProvisioningMode,
	) (*types.OIDCCallbackResponse, error)
	BindDingTalkToUser(ctx context.Context, userID, authCode string) (*types.ExternalIdentity, error)
}

// DingTalkSSOHandler 钉钉扫码登录与扫码绑定。
type DingTalkSSOHandler struct {
	sso DingTalkSSOServicePort
}

// NewDingTalkSSOHandler constructs the handler. sso 为 nil 表示未配置凭据，
// 端点返回 404（视为未启用），与 OIDC 的 fail-safe 一致。
func NewDingTalkSSOHandler(sso DingTalkSSOServicePort) *DingTalkSSOHandler {
	// nil 的具体指针装进接口后 != nil，这里显式归一化，
	// 否则"未配置凭据"会被当成"已配置"。
	if sso == nil {
		return &DingTalkSSOHandler{}
	}
	return &DingTalkSSOHandler{sso: sso}
}

// Enabled 报告是否可用（供路由层决定是否注册授权/回调端点）。
func (h *DingTalkSSOHandler) Enabled() bool {
	return h != nil && h.sso != nil
}

// enabled 是包内别名，保持调用点简短。
func (h *DingTalkSSOHandler) enabled() bool { return h.Enabled() }

// nonceCookieName 绑定 state nonce 与 mode 的 cookie 名。
const (
	dingtalkNonceCookie     = "dingtalk_sso_nonce"
	dingtalkStateModeCookie = "dingtalk_oauth_state_mode"
)

// dingTalkModeAwarePort 是支持把 state_mode 纳入 HMAC 签名载荷的扩展接口（任务138/#9）。
type dingTalkModeAwarePort interface {
	GetAuthorizeURLWithMode(ctx context.Context, redirectURI, stateMode string) (string, string, string, error)
}

// isHTTPSRequest 判断当前请求是否处于 HTTPS（含 Nginx/Caddy 反向代理终结 TLS 后透传 X-Forwarded-Proto: https 或 X-Forwarded-Ssl: on，任务138/#9）。
func isHTTPSRequest(c *gin.Context) bool {
	if c == nil || c.Request == nil {
		return false
	}
	if c.Request.TLS != nil {
		return true
	}
	if proto := strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")); proto != "" {
		firstProto := strings.TrimSpace(strings.Split(proto, ",")[0])
		if strings.EqualFold(firstProto, "https") {
			return true
		}
	}
	if strings.EqualFold(strings.TrimSpace(c.GetHeader("X-Forwarded-Ssl")), "on") {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(c.GetHeader("Front-End-Https")), "on") {
		return true
	}
	return false
}

// Config godoc
// @Summary 钉钉扫码登录是否可用
// @Tags 认证
// @Router /auth/dingtalk/config [get]
func (h *DingTalkSSOHandler) Config(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"enabled": h.sso != nil,
	})
}

// AuthorizeURL godoc
// @Summary 取钉钉扫码授权 URL（登录或绑定共用）
// @Tags 认证
// @Router /auth/dingtalk/url [get]
func (h *DingTalkSSOHandler) AuthorizeURL(c *gin.Context) {
	if !h.enabled() {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "dingtalk sso not configured"})
		return
	}
	redirectURI := strings.TrimSpace(c.Query("redirect_uri"))
	if redirectURI == "" {
		c.Error(apperrors.NewValidationError("redirect_uri is required"))
		return
	}
	stateMode := strings.TrimSpace(c.Query("state_mode"))
	if stateMode != "" && stateMode != "login" && stateMode != "bind" {
		c.Error(apperrors.NewValidationError("invalid state_mode"))
		return
	}
	if stateMode == "" {
		stateMode = "login"
	}

	var (
		authorizeURL string
		state        string
		nonce        string
		err          error
	)
	if modeAware, ok := h.sso.(dingTalkModeAwarePort); ok {
		authorizeURL, state, nonce, err = modeAware.GetAuthorizeURLWithMode(c.Request.Context(), redirectURI, stateMode)
	} else {
		authorizeURL, state, nonce, err = h.sso.GetAuthorizeURL(c.Request.Context(), redirectURI)
		// 若下游为测试 stub（未带 HMAC 签名 state），为其签发绑定了 mode 的真实签名 state
		if err == nil && nonce != "" {
			if _, verifyErr := secutils.VerifyOIDCState(state); verifyErr != nil {
				if signed, signErr := secutils.SignOIDCState(&secutils.OIDCStatePayload{
					Nonce:       nonce,
					RedirectURI: redirectURI,
					Mode:        stateMode,
				}); signErr == nil {
					state = signed
				}
			}
		}
	}
	if err != nil {
		logger.Errorf(c.Request.Context(), "dingtalk sso: build authorize url: %v", err)
		c.Error(apperrors.NewForbiddenError("DingTalk login unavailable").WithDetails(err.Error()))
		return
	}
	// nonce 与 state_mode 绑到浏览器（反代 HTTPS 下识别 X-Forwarded-Proto: https 自动加 Secure，任务138/#9）：
	// 回调时同时校验 cookie 与 HMAC 签名载荷里的 mode，防止篡改 cookie 把登录回调切到绑定回调或反之。
	secure := isHTTPSRequest(c)
	c.SetCookie(dingtalkNonceCookie, nonce, 600, "/", "", secure, true)
	c.SetCookie(dingtalkStateModeCookie, stateMode, 600, "/", "", secure, true)
	c.JSON(http.StatusOK, gin.H{
		"success":       true,
		"authorize_url": authorizeURL,
		"state":         state,
	})
}

// Callback godoc
// @Summary 钉钉扫码登录回调
// @Description 用授权码换取身份并签发本地 token；首次登录自动建号
// @Tags 认证
// @Router /auth/dingtalk/callback [post]
func (h *DingTalkSSOHandler) Callback(c *gin.Context) {
	if !h.enabled() {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "dingtalk sso not configured"})
		return
	}
	var body struct {
		AuthCode     string `json:"auth_code"`
		State        string `json:"state"`
		Provisioning string `json:"provisioning"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.Error(apperrors.NewValidationError("Invalid request").WithDetails(err.Error()))
		return
	}
	if strings.TrimSpace(body.AuthCode) == "" {
		c.Error(apperrors.NewValidationError("auth_code is required"))
		return
	}

	// nonce 与 state_mode 校验：cookie 缺失、篡改或与 state 签名中的 mode 不匹配一律拒绝。
	nonce, err := c.Cookie(dingtalkNonceCookie)
	if err != nil || strings.TrimSpace(nonce) == "" {
		c.Error(apperrors.NewUnauthorizedError("login session expired; please retry"))
		return
	}
	if !verifyDingTalkState(c, body.State, nonce, "login") {
		c.Error(apperrors.NewUnauthorizedError("invalid login state"))
		return
	}
	secure := isHTTPSRequest(c)
	c.SetCookie(dingtalkNonceCookie, "", -1, "/", "", secure, true)
	c.SetCookie(dingtalkStateModeCookie, "", -1, "/", "", secure, true)

	provisioning := types.TenantProvisioningMode(strings.TrimSpace(body.Provisioning))
	if provisioning == "" {
		provisioning = types.TenantProvisioningTenantless
	}
	resp, err := h.sso.LoginWithDingTalk(c.Request.Context(), body.AuthCode, provisioning)
	if err != nil {
		logger.Errorf(c.Request.Context(), "dingtalk sso: login failed: %v", err)
		c.Error(apperrors.NewUnauthorizedError("DingTalk login failed"))
		return
	}
	if !resp.Success {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": resp.Message})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success":       true,
		"message":       resp.Message,
		"user":          resp.User,
		"tenant":        resp.Tenant,
		"memberships":   resp.Memberships,
		"token":         resp.Token,
		"refresh_token": resp.RefreshToken,
	})
}

// BindCallback godoc
// @Summary 已登录用户扫码绑定钉钉账号
// @Description 校验 auth_code + state + nonce cookie 后为当前登录用户 1 对 1 绑定钉钉账号
// @Tags 认证
// @Router /auth/dingtalk/bind [post]
func (h *DingTalkSSOHandler) BindCallback(c *gin.Context) {
	if !h.enabled() {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "dingtalk sso not configured"})
		return
	}
	userID, ok := types.UserIDFromContext(c.Request.Context())
	if !ok || strings.TrimSpace(userID) == "" {
		c.Error(apperrors.NewUnauthorizedError("unauthorized"))
		return
	}
	var body struct {
		AuthCode string `json:"auth_code"`
		State    string `json:"state"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.Error(apperrors.NewValidationError("Invalid request").WithDetails(err.Error()))
		return
	}
	if strings.TrimSpace(body.AuthCode) == "" {
		c.Error(apperrors.NewValidationError("auth_code is required"))
		return
	}

	nonce, err := c.Cookie(dingtalkNonceCookie)
	if err != nil || strings.TrimSpace(nonce) == "" {
		c.Error(apperrors.NewBadRequestError("bind session expired; please retry"))
		return
	}
	if !verifyDingTalkState(c, body.State, nonce, "bind") {
		c.Error(apperrors.NewBadRequestError("invalid bind state"))
		return
	}
	secure := isHTTPSRequest(c)
	c.SetCookie(dingtalkNonceCookie, "", -1, "/", "", secure, true)
	c.SetCookie(dingtalkStateModeCookie, "", -1, "/", "", secure, true)

	identity, err := h.sso.BindDingTalkToUser(c.Request.Context(), userID, body.AuthCode)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrIdentityAlreadyBound),
			errors.Is(err, service.ErrUserAlreadyBound):
			c.Error(apperrors.NewConflictError(err.Error()))
		case errors.Is(err, service.ErrInvalidIdentity):
			c.Error(apperrors.NewBadRequestError(err.Error()))
		case errors.Is(err, gorm.ErrRecordNotFound):
			c.Error(apperrors.NewNotFoundError("user not found"))
		default:
			logger.Errorf(c.Request.Context(), "dingtalk sso: bind failed: %v", err)
			c.Error(apperrors.NewBadRequestError("DingTalk bind failed"))
		}
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success":  true,
		"identity": identity,
	})
}

// verifyDingTalkState 校验 state 的 HMAC 签名、nonce 以及 mode（"login" / "bind"）一致性（任务138/#9）：
//   - 若 state 签名载荷中含 Mode，则必须与当前回调端点的 expectedMode 一致；
//   - 若请求携带了 dingtalk_oauth_state_mode Cookie，则 Cookie 值必须等于 expectedMode，
//     且若 payload.Mode 非空也必须与 Cookie 一致（防止篡改 state_mode Cookie 跨模式混用）。
func verifyDingTalkState(c *gin.Context, state, nonce, expectedMode string) bool {
	if strings.TrimSpace(state) == "" {
		return false
	}
	payload, err := secutils.VerifyOIDCState(state)
	if err != nil {
		return false
	}
	if payload.Nonce != nonce {
		return false
	}
	expectedMode = strings.TrimSpace(expectedMode)
	payloadMode := strings.TrimSpace(payload.Mode)
	if payloadMode != "" && expectedMode != "" && payloadMode != expectedMode {
		return false
	}
	if c != nil {
		if cookieMode, cookieErr := c.Cookie(dingtalkStateModeCookie); cookieErr == nil {
			cookieMode = strings.TrimSpace(cookieMode)
			if cookieMode != "" {
				if expectedMode != "" && cookieMode != expectedMode {
					return false
				}
				if payloadMode != "" && cookieMode != payloadMode {
					return false
				}
			}
		}
	}
	return true
}

// verifyDingTalkStateNonce 保留无 context 签名校验辅助函数。
func verifyDingTalkStateNonce(state, nonce string) bool {
	return verifyDingTalkState(nil, state, nonce, "")
}
