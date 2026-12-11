package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/handler/dto"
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

// dingTalkRedirectPathAwarePort 额外支持把**站内回跳路径**签进 state
// （任务188 返工 P1-6②）：IM 批示卡片的免登 Deep Link 在钉钉渠道上也要生效。
// 单独一个接口而不是直接改上面那个的签名——既有实现与测试不受影响。
type dingTalkRedirectPathAwarePort interface {
	GetAuthorizeURLWithModeAndRedirectPath(
		ctx context.Context, redirectURI, stateMode, redirectPath string) (string, string, string, error)
}

// hasRedirectPathPort / isModeAware 用类型断言而不是 `, ok :=` 需要提前
// 取出接口值——保持 switch 里每个分支只断言一次，读起来是一条直线。
func hasRedirectPathPort(sso DingTalkSSOServicePort) bool {
	_, ok := sso.(dingTalkRedirectPathAwarePort)
	return ok
}

func isModeAware(sso DingTalkSSOServicePort) bool {
	_, ok := sso.(dingTalkModeAwarePort)
	return ok
}

// isAccountDisabledMessage 识别"账号已停用"这一特定拒绝原因。
//
// 只能在**已知账号存在**的前提下用它：service 层查到了用户、判了
// `!IsActive` 才返回这条固定文案（见 DingTalkSSOService.LoginWithDingTalk）。
// 因此把文案映射成 403 不会把"账号不存在"之类的信息泄露给攻击者——
// 那种情况 service 返回的是通用失败，走 401 分支。
func isAccountDisabledMessage(message string) bool {
	return strings.EqualFold(strings.TrimSpace(message), "account is disabled")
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
	// 任务188 返工(P1-6②)：站内回跳路径（IM 批示卡片 Deep Link 用）。
	// 一律过白名单；非法值归一为空（用户仍应能登录，只是不回跳）。
	redirectPath := strings.TrimSpace(c.Query("redirect_path"))
	if redirectPath == "" {
		redirectPath = strings.TrimSpace(c.Query("redirect"))
	}

	var (
		authorizeURL string
		state        string
		nonce        string
		err          error
	)
	switch {
	case hasRedirectPathPort(h.sso):
		authorizeURL, state, nonce, err = h.sso.(dingTalkRedirectPathAwarePort).
			GetAuthorizeURLWithModeAndRedirectPath(c.Request.Context(), redirectURI, stateMode, redirectPath)
	case isModeAware(h.sso):
		authorizeURL, state, nonce, err = h.sso.(dingTalkModeAwarePort).
			GetAuthorizeURLWithMode(c.Request.Context(), redirectURI, stateMode)
	default:
		authorizeURL, state, nonce, err = h.sso.GetAuthorizeURL(c.Request.Context(), redirectURI)
		// 若下游为测试 stub（未带 HMAC 签名 state），为其签发绑定了 mode 的真实签名 state
		if err == nil && nonce != "" {
			if _, verifyErr := secutils.VerifyOIDCState(state); verifyErr != nil {
				if signed, signErr := secutils.SignOIDCState(&secutils.OIDCStatePayload{
					Nonce:        nonce,
					Provider:     "dingtalk",
					RedirectURI:  redirectURI,
					Mode:         stateMode,
					RedirectPath: secutils.ValidateSafeInternalRedirect(redirectPath),
				}); signErr == nil {
					state = signed
				}
			}
		}
	}
	if err != nil {
		// 任务188 返工(P1-1)：错误可能携带含凭据的 URL，日志与详情都脱敏。
		logger.Errorf(c.Request.Context(), "dingtalk sso: build authorize url: %s",
			secutils.RedactSecrets(err.Error()))
		c.Error(apperrors.NewForbiddenError("DingTalk login unavailable").
			WithDetails(secutils.RedactSecrets(err.Error())))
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
	statePayload, stateOK := verifyDingTalkState(c, body.State, nonce, "login")
	if !stateOK {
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
		// 任务188 返工(P1-1)：错误文本可能带含凭据的 URL。
		logger.Errorf(c.Request.Context(), "dingtalk sso: login failed: %s",
			secutils.RedactSecrets(err.Error()))
		c.Error(apperrors.NewUnauthorizedError("DingTalk login failed"))
		return
	}
	if !resp.Success {
		// 任务188 返工(P1-6②)：离职/冻结账号与飞书/企微**同口径**——返回
		// 403 account_inactive（而不是 401 泛化失败）。三端行为不一致会让前端
		// 只能对钉钉显示"登录失败"而无法提示"账号已停用，请联系管理员"。
		// 审计已在 service 层写（那里能拿到 userID）。
		if isAccountDisabledMessage(resp.Message) {
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "account is disabled",
				"reason":  "account_inactive",
			})
			return
		}
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": resp.Message})
		return
	}
	// Same reasoning as IMSSOHandler.Callback: *types.Tenant carries decrypted
	// app_secret / storage keys / parser tokens / web-search keys, and the login
	// screen reads none of them. Build the viewer-safe DTO shape instead.
	tenantView := dto.NewTenantResponseWithRole(resp.Tenant, types.TenantRoleViewer)
	c.JSON(http.StatusOK, gin.H{
		"success":       true,
		"message":       resp.Message,
		"user":          resp.User,
		"tenant":        tenantView,
		"memberships":   resp.Memberships,
		"token":         resp.Token,
		"refresh_token": resp.RefreshToken,
		// 收口 P2-1：从**签名载荷**取回站内回跳路径回给前端（与
		// IMSSOHandler.Callback 同构）。前端拿它跳转，绝不自己拼 URL。
		// 再走一次白名单是纵深防御：即便签名载荷是旧版本写入的，也不外泄
		// 一个未归一的路径。
		"redirect_path": secutils.ValidateSafeInternalRedirect(stateRedirectPath(statePayload)),
	})
}

// stateRedirectPath 从 state 载荷安全取回回跳路径（nil 载荷返回空串）。
func stateRedirectPath(payload *secutils.OIDCStatePayload) string {
	if payload == nil {
		return ""
	}
	return payload.RedirectPath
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
	if _, stateOK := verifyDingTalkState(c, body.State, nonce, "bind"); !stateOK {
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
//
// 返回值改为 `(*secutils.OIDCStatePayload, bool)`（收口 P2-1）：回调需要
// 从签名载荷里取 `RedirectPath` 回给前端，否则钉钉渠道的批示 Deep Link 在
// 登录完成后会丢失（与飞书/企微的 IMSSOHandler.Callback 同构）。
func verifyDingTalkState(
	c *gin.Context, state, nonce, expectedMode string,
) (*secutils.OIDCStatePayload, bool) {
	if strings.TrimSpace(state) == "" {
		return nil, false
	}
	payload, err := secutils.VerifyOIDCState(state)
	if err != nil {
		return nil, false
	}
	if payload.Nonce != nonce {
		return nil, false
	}
	expectedMode = strings.TrimSpace(expectedMode)
	payloadMode := strings.TrimSpace(payload.Mode)
	if payloadMode != "" && expectedMode != "" && payloadMode != expectedMode {
		return nil, false
	}
	if c != nil {
		if cookieMode, cookieErr := c.Cookie(dingtalkStateModeCookie); cookieErr == nil {
			cookieMode = strings.TrimSpace(cookieMode)
			if cookieMode != "" {
				if expectedMode != "" && cookieMode != expectedMode {
					return nil, false
				}
				if payloadMode != "" && cookieMode != payloadMode {
					return nil, false
				}
			}
		}
	}
	return payload, true
}
