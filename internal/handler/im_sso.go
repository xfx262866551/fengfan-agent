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

// 任务188/A99（design D5 第 1 条）：飞书 / 企业微信 SSO 的 HTTP 层。
//
// **与钉钉完全同构的安全模型**（有意复制而不是抽象成"通用中间件"）：
//   - state 由服务端 HMAC 签名（防篡改），载荷里带 mode 与站内回跳路径；
//   - nonce 绑到 per-provider HttpOnly Cookie（防授权码重放）；
//   - 反代 HTTPS 时自动加 Secure（复用 isHTTPSRequest）；
//   - 回调同时校验 Cookie 与签名载荷里的 mode，防止跨模式混用；
//   - 未配凭据时 config 返回 enabled:false，其余端点 404（fail-safe）。
//
// 为什么保留三份几乎一样的 handler 逻辑：钉钉那份的每个分支都被既有单测
// 与真机覆盖过，抽成"通用"后一旦语义漂移，两个渠道会一起坏。这里只把
// **常量与端口**参数化，流程本身照抄，风险最低。

// IMSSOServicePort 是 handler 需要的最小面（便于单测替换网络调用）。
type IMSSOServicePort interface {
	Provider() string
	GetAuthorizeURL(
		ctx context.Context, redirectURI, stateMode, redirectPath string,
	) (authorizeURL string, state string, nonce string, err error)
	LoginWithIM(
		ctx context.Context, authCode string, provisioning types.TenantProvisioningMode, redirectPath string,
	) (*service.IMSSOLoginResult, error)
	BindIMToUser(ctx context.Context, userID, authCode string) (*types.ExternalIdentity, error)
}

// IMSSOHandler 处理一个渠道的扫码登录与绑定。
type IMSSOHandler struct {
	provider string
	sso      IMSSOServicePort
}

// NewIMSSOHandler 构造 handler。sso 为 nil 表示未配置凭据（端点 404）。
//
// 显式判 nil：把 nil 具体指针装进接口后 != nil，会把"未配置"当成"已配置"。
func NewIMSSOHandler(provider string, sso IMSSOServicePort) *IMSSOHandler {
	if sso == nil {
		return &IMSSOHandler{provider: provider}
	}
	return &IMSSOHandler{provider: provider, sso: sso}
}

// Enabled 报告是否可用。
func (h *IMSSOHandler) Enabled() bool {
	return h != nil && h.sso != nil
}

// Provider 返回渠道标识。
func (h *IMSSOHandler) Provider() string {
	if h == nil {
		return ""
	}
	return h.provider
}

// imSSOCookieNames 返回该渠道的 per-provider Cookie 名。
//
// per-provider 是硬要求：同一浏览器同时开钉钉与飞书登录页时，若共用
// `sso_nonce`，后发起的那个会把前一个的 nonce 覆盖掉，回调必失败（用户
// 看到"登录会话已过期"却完全不知道为什么）。
func imSSOCookieNames(provider string) (nonceCookie, modeCookie string) {
	return provider + "_sso_nonce", provider + "_oauth_state_mode"
}

// Config godoc
// @Summary 某 IM 渠道扫码登录是否可用
// @Tags 认证
// @Router /auth/feishu/config [get]
func (h *IMSSOHandler) Config(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"success":  true,
		"enabled":  h.Enabled(),
		"provider": h.Provider(),
	})
}

// AuthorizeURL godoc
// @Summary 取 IM 渠道扫码授权 URL（登录或绑定共用）
// @Tags 认证
// @Router /auth/feishu/url [get]
func (h *IMSSOHandler) AuthorizeURL(c *gin.Context) {
	if !h.Enabled() {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "im sso not configured"})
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
	// 缺省即 login：Cookie 与签名载荷必须拿到同一个非空 mode，否则回调侧
	// 的"Cookie 与载荷一致"校验会因为空串而退化成弱校验。
	if stateMode == "" {
		stateMode = "login"
	}
	// 站内回跳：接受 redirect_path（新）与 redirect（兼容旧链接）两个参数，
	// 一律过白名单；非法值归一为空（不报错——用户仍应能登录，只是不回跳）。
	redirectPath := strings.TrimSpace(c.Query("redirect_path"))
	if redirectPath == "" {
		redirectPath = strings.TrimSpace(c.Query("redirect"))
	}

	authorizeURL, state, nonce, err := h.sso.GetAuthorizeURL(
		c.Request.Context(), redirectURI, stateMode, redirectPath)
	if err != nil {
		logger.Errorf(c.Request.Context(), "im sso(%s): build authorize url: %s", h.Provider(), secutils.RedactSecrets(err.Error()))
		c.Error(apperrors.NewForbiddenError("IM login unavailable").WithDetails(secutils.RedactSecrets(err.Error())))
		return
	}
	nonceCookie, modeCookie := imSSOCookieNames(h.Provider())
	secure := isHTTPSRequest(c)
	c.SetCookie(nonceCookie, nonce, 600, "/", "", secure, true)
	c.SetCookie(modeCookie, stateMode, 600, "/", "", secure, true)
	c.JSON(http.StatusOK, gin.H{
		"success":       true,
		"provider":      h.Provider(),
		"authorize_url": authorizeURL,
		"state":         state,
		// 回显归一后的站内回跳：前端据此跳转，无需再信任 URL 参数。
		"redirect_path": secutils.ValidateSafeInternalRedirect(redirectPath),
	})
}

// Callback godoc
// @Summary IM 渠道扫码登录回调
// @Description 用授权码换取身份并签发本地 token；离职/冻结账号一律拒签发
// @Tags 认证
// @Router /auth/feishu/callback [post]
func (h *IMSSOHandler) Callback(c *gin.Context) {
	if !h.Enabled() {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "im sso not configured"})
		return
	}
	var body struct {
		AuthCode     string `json:"auth_code"`
		State        string `json:"state"`
		Provisioning string `json:"provisioning"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.Error(apperrors.NewValidationError("Invalid request").WithDetails(secutils.RedactSecrets(err.Error())))
		return
	}
	if strings.TrimSpace(body.AuthCode) == "" {
		c.Error(apperrors.NewValidationError("auth_code is required"))
		return
	}

	nonceCookie, modeCookie := imSSOCookieNames(h.Provider())
	nonce, err := c.Cookie(nonceCookie)
	if err != nil || strings.TrimSpace(nonce) == "" {
		c.Error(apperrors.NewUnauthorizedError("login session expired; please retry"))
		return
	}
	payload, ok := verifyIMSSOState(c, body.State, nonce, modeCookie, "login", h.Provider())
	if !ok {
		c.Error(apperrors.NewUnauthorizedError("invalid login state"))
		return
	}
	secure := isHTTPSRequest(c)
	c.SetCookie(nonceCookie, "", -1, "/", "", secure, true)
	c.SetCookie(modeCookie, "", -1, "/", "", secure, true)

	provisioning := types.TenantProvisioningMode(strings.TrimSpace(body.Provisioning))
	if provisioning == "" {
		provisioning = types.TenantProvisioningTenantless
	}
	result, err := h.sso.LoginWithIM(c.Request.Context(), body.AuthCode, provisioning, payload.RedirectPath)
	if err != nil {
		// 离职/冻结：明确 403（不是 401），便于前端提示"账号已停用，请联系管理员"，
		// 也让安全审计能一眼区分"密码错"与"人已离职还想进"。
		if errors.Is(err, service.ErrSSOAccountInactive) || errors.Is(err, service.ErrSSOAccountRevoked) {
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "account is disabled",
				"reason":  "account_inactive",
			})
			return
		}
		logger.Errorf(c.Request.Context(), "im sso(%s): login failed: %s", h.Provider(), secutils.RedactSecrets(err.Error()))
		c.Error(apperrors.NewUnauthorizedError("IM login failed"))
		return
	}
	if result == nil || result.Response == nil || !result.Response.Success {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "login rejected"})
		return
	}
	resp := result.Response
	// The tenant record carries decrypted infrastructure secrets (cloud
	// app_secret, object-storage keys, MinerU/PaddleOCR tokens, web-search API
	// keys). Returning *types.Tenant here handed all of them to anyone who could
	// scan a QR code, Viewers included. The login screen only reads
	// id/name/created_at/updated_at, so build the viewer-safe DTO shape.
	//
	// The role is pinned to Viewer: the response is assembled before the client
	// can act on any role, and an Admin does not need the secrets to render the
	// post-login screen either.
	tenantView := dto.NewTenantResponseWithRole(resp.Tenant, types.TenantRoleViewer)
	c.JSON(http.StatusOK, gin.H{
		"success":       true,
		"provider":      h.Provider(),
		"message":       resp.Message,
		"user":          resp.User,
		"tenant":        tenantView,
		"memberships":   resp.Memberships,
		"token":         resp.Token,
		"refresh_token": resp.RefreshToken,
		"redirect_path": result.RedirectPath,
	})
}

// BindCallback godoc
// @Summary 已登录用户扫码绑定 IM 渠道账号
// @Tags 认证
// @Router /auth/feishu/bind [post]
func (h *IMSSOHandler) BindCallback(c *gin.Context) {
	if !h.Enabled() {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "im sso not configured"})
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
		c.Error(apperrors.NewValidationError("Invalid request").WithDetails(secutils.RedactSecrets(err.Error())))
		return
	}
	if strings.TrimSpace(body.AuthCode) == "" {
		c.Error(apperrors.NewValidationError("auth_code is required"))
		return
	}
	nonceCookie, modeCookie := imSSOCookieNames(h.Provider())
	nonce, err := c.Cookie(nonceCookie)
	if err != nil || strings.TrimSpace(nonce) == "" {
		c.Error(apperrors.NewBadRequestError("bind session expired; please retry"))
		return
	}
	if _, ok := verifyIMSSOState(c, body.State, nonce, modeCookie, "bind", h.Provider()); !ok {
		c.Error(apperrors.NewBadRequestError("invalid bind state"))
		return
	}
	secure := isHTTPSRequest(c)
	c.SetCookie(nonceCookie, "", -1, "/", "", secure, true)
	c.SetCookie(modeCookie, "", -1, "/", "", secure, true)

	identity, err := h.sso.BindIMToUser(c.Request.Context(), userID, body.AuthCode)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrIdentityAlreadyBound),
			errors.Is(err, service.ErrUserAlreadyBound):
			c.Error(apperrors.NewConflictError(secutils.RedactSecrets(err.Error())))
		case errors.Is(err, service.ErrInvalidIdentity):
			c.Error(apperrors.NewBadRequestError(secutils.RedactSecrets(err.Error())))
		case errors.Is(err, gorm.ErrRecordNotFound):
			c.Error(apperrors.NewNotFoundError("user not found"))
		default:
			logger.Errorf(c.Request.Context(), "im sso(%s): bind failed: %s", h.Provider(), secutils.RedactSecrets(err.Error()))
			c.Error(apperrors.NewBadRequestError("IM bind failed"))
		}
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "identity": identity})
}

// verifyIMSSOState 校验签名、nonce 与 mode（与钉钉版同构）。
//
// 返回**验签后的载荷**而不是 bool：回调要用载荷里的 RedirectPath（站内回跳），
// 这个值只有在 HMAC 通过后才可信。
func verifyIMSSOState(
	c *gin.Context, state, nonce, modeCookieName, expectedMode, expectedProvider string,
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
	// 收口 P2-2：载荷里若带渠道名，必须与当前 handler 一致。
	//
	// 为什么需要：三端 redirect_uri 都回到同一个登录页，state 是唯一
	// 可跨渠道携带的信息。允许"飞书签发的 state 投到企微端点"虽然会因
	// 换码失败而自然失败，但那依赖 IdP 侧拒绝——脆弱假设。显式比对让
	// 跨渠道混用在入口就 401，日志里也一眼能看出是攻击而非配置错。
	// 空值时跳过（兼容更早签发、不含 provider 的 state）。
	if strings.TrimSpace(payload.Provider) != "" {
		if !strings.EqualFold(strings.TrimSpace(payload.Provider), expectedProvider) {
			return nil, false
		}
	}
	expectedMode = strings.TrimSpace(expectedMode)
	payloadMode := strings.TrimSpace(payload.Mode)
	if payloadMode != "" && expectedMode != "" && payloadMode != expectedMode {
		return nil, false
	}
	if c != nil {
		if cookieMode, cookieErr := c.Cookie(modeCookieName); cookieErr == nil {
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
