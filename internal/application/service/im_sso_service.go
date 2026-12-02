package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// 任务188/A99（design D5 第 1 条）：三端统一 IM SSO 服务。
//
// **复用纪律**：账号解析（identity 查表 → 自动建号 → 1 对 1 冲突检测）、
// token 签发、租户解析全部走既有 `DingTalkUserGateway` 与
// `DingTalkIdentityStore`——这两个窄接口本来就没有钉钉语义（方法签名全是
// source/userID 形态），只是名字带 DingTalk。因此这里**不新建账号体系**，
// 只是把"换码"这一步按渠道替换掉（`IMSSOExchanger`）。
//
// 与既有 `DingTalkSSOService` 的关系：
//   - 钉钉继续走 `DingTalkSSOService`（`/auth/dingtalk/*` 100% 兼容，不动它）；
//   - 飞书/企微走本服务（`/auth/feishu/*`、`/auth/wecom/*`）；
//   - 两者共享同一张 `external_identities` 表、同一套 1 对 1 约束。
//
// 安全门禁（R5.2）在**签发 token 之前**执行：`!IsActive` 一律拒签发并写审计。
type IMSSOService struct {
	exchanger  IMSSOExchanger
	gateway    DingTalkUserGateway
	identities DingTalkIdentityStore
	identitySv *ExternalIdentityService
	guard      imSSOAccountGuard
	audit      imSSOAuditSink
}

// NewIMSSOService 构造统一 SSO 服务。
func NewIMSSOService(
	exchanger IMSSOExchanger,
	gateway DingTalkUserGateway,
	identities DingTalkIdentityStore,
) *IMSSOService {
	return &IMSSOService{
		exchanger: exchanger, gateway: gateway, identities: identities,
		guard: ssoAccountGuard{},
	}
}

// WithExternalIdentityService 注入严格 1 对 1 绑定服务（与钉钉一致）。
func (s *IMSSOService) WithExternalIdentityService(svc *ExternalIdentityService) *IMSSOService {
	s.identitySv = svc
	return s
}

// WithAuditSink 注入审计落库面（离职拒签发必须留痕）。
func (s *IMSSOService) WithAuditSink(sink imSSOAuditSink) *IMSSOService {
	s.audit = sink
	return s
}

// Provider 返回渠道标识（handler 用它做 cookie 前缀与审计字段）。
func (s *IMSSOService) Provider() string {
	if s == nil || s.exchanger == nil {
		return ""
	}
	return s.exchanger.Provider()
}

// GetAuthorizeURL 构造授权 URL，并把 state 签名载荷绑定到
// redirectURI / mode / redirectPath（站内回跳白名单在此归一）。
func (s *IMSSOService) GetAuthorizeURL(
	ctx context.Context, redirectURI, stateMode, redirectPath string,
) (authorizeURL string, state string, nonce string, err error) {
	if s == nil || s.exchanger == nil {
		return "", "", "", errors.New("im sso: exchanger not configured")
	}
	stateMode = strings.TrimSpace(stateMode)
	if stateMode == "" {
		stateMode = "login"
	}
	if stateMode != "login" && stateMode != "bind" {
		return "", "", "", fmt.Errorf("im sso: invalid state mode %q", stateMode)
	}
	nonce, err = generateRandomString(24)
	if err != nil {
		return "", "", "", err
	}
	// 回跳路径进 HMAC 载荷：客户端改不动，回调时直接取用，不必信任请求体。
	safePath := secutils.ValidateSafeInternalRedirect(redirectPath)
	state, err = secutils.SignOIDCState(&secutils.OIDCStatePayload{
		Nonce:        nonce,
		RedirectURI:  redirectURI,
		Mode:         stateMode,
		RedirectPath: safePath,
		// 任务188 返工(P1-2)：渠道名随 HMAC 一起签发。飞书/企微的 IdP 在
		// 浏览器里 GET 回跳时只带 code/state，不自带渠道；登录页要从 state
		// 载荷里认出"这是哪个渠道的回调"才能调对端点。签进签名后客户端
		// 无法把一个渠道的 code 投到另一个渠道。
		Provider: s.exchanger.Provider(),
	})
	if err != nil {
		return "", "", "", err
	}
	authorizeURL, err = s.exchanger.BuildAuthorizeURL(redirectURI, state)
	if err != nil {
		return "", "", "", err
	}
	return authorizeURL, state, nonce, nil
}

// IMSSOLoginResult 是登录回调的结果（含安全回跳路径）。
type IMSSOLoginResult struct {
	// Response 是既有 OIDC 回调响应结构（user/tenant/memberships/token）。
	Response *types.OIDCCallbackResponse
	// RedirectPath 是签名载荷里携带的站内回跳路径（已白名单校验，可空）。
	RedirectPath string
}

// LoginWithIM 用授权码完成登录。
//
// 流程与 `DingTalkSSOService.LoginWithDingTalk` 同构，唯一区别是 exchanger
// 由渠道注入；另外在签发 token 之前插入了账号生命周期校验。
func (s *IMSSOService) LoginWithIM(
	ctx context.Context, authCode string, provisioning types.TenantProvisioningMode, redirectPath string,
) (*IMSSOLoginResult, error) {
	if s == nil || s.exchanger == nil {
		return nil, errors.New("im sso: exchanger not configured")
	}
	authCode = strings.TrimSpace(authCode)
	if authCode == "" {
		return nil, errors.New("im sso: auth code is required")
	}
	if strings.TrimSpace(string(provisioning)) == "" {
		provisioning = types.TenantProvisioningTenantless
	}
	info, err := s.exchanger.ExchangeUser(ctx, authCode)
	if err != nil {
		return nil, err
	}
	if info == nil || strings.TrimSpace(info.ExternalUserID) == "" {
		return nil, errors.New("im sso: user info missing external user id")
	}

	user, err := s.resolveUser(ctx, info, provisioning)
	if err != nil {
		return nil, err
	}

	// ---- 安全门禁（R5.2）：签发 token 之前必须通过 ----
	if s.guard != nil {
		if guardErr := s.guard.CheckLoginAllowed(ctx, user); guardErr != nil {
			logIMSSODenied(ctx, s.audit, s.Provider(), user.ID, guardErr.Error(), user.TenantID)
			return nil, guardErr
		}
	}

	resolvedTenantID := s.gateway.ResolveLoginTenantID(ctx, user)
	accessToken, refreshToken, err := s.gateway.GenerateTokensForTenant(ctx, user, resolvedTenantID)
	if err != nil {
		return nil, fmt.Errorf("failed to generate local tokens: %w", err)
	}
	var tenant *types.Tenant
	if resolvedTenantID > 0 {
		if t, terr := s.gateway.GetTenantByID(ctx, resolvedTenantID); terr == nil {
			tenant = t
		} else {
			logger.Warnf(ctx, "im sso login: failed to load tenant %d for user %s: %v",
				resolvedTenantID, user.ID, terr)
		}
	}
	memberships := s.gateway.BuildMembershipsForUser(ctx, user, tenant)

	return &IMSSOLoginResult{
		Response: &types.OIDCCallbackResponse{
			Success:      true,
			Message:      "登录成功",
			User:         user,
			Tenant:       tenant,
			Memberships:  memberships,
			Token:        accessToken,
			RefreshToken: refreshToken,
		},
		// 二次校验：即使签名载荷里的值已被 Sign 阶段归一，这里再走一遍
		// 白名单，避免"某天有人把 Sign 阶段的重写删掉"导致静默失效。
		RedirectPath: secutils.ValidateSafeInternalRedirect(redirectPath),
	}, nil
}

// BindIMToUser 为已登录平台账号绑定渠道身份（严格 1 对 1）。
func (s *IMSSOService) BindIMToUser(
	ctx context.Context, userID, authCode string,
) (*types.ExternalIdentity, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, ErrInvalidIdentity
	}
	authCode = strings.TrimSpace(authCode)
	if authCode == "" {
		return nil, errors.New("im sso: auth code is required")
	}
	if s == nil || s.exchanger == nil {
		return nil, errors.New("im sso: exchanger not configured")
	}
	info, err := s.exchanger.ExchangeUser(ctx, authCode)
	if err != nil {
		return nil, err
	}
	if info == nil || strings.TrimSpace(info.ExternalUserID) == "" {
		return nil, errors.New("im sso: user info missing external user id")
	}
	source := s.exchanger.Provider()
	externalUserID := strings.TrimSpace(info.ExternalUserID)
	unionID := strings.TrimSpace(info.UnionID)
	if unionID == "" {
		// 企微没有 unionid 概念：用 userid 兜底，保证 FindByUnionID 也能命中。
		unionID = externalUserID
	}

	if s.identitySv != nil {
		return s.identitySv.BindForUser(ctx, userID, source, externalUserID, unionID, "")
	}

	// 无完整仓储时走窄接口（与钉钉同构的 1 对 1 校验）。
	if unionID != "" {
		existing, findErr := s.identities.FindByUnionID(ctx, source, unionID)
		if findErr != nil && !errors.Is(findErr, gorm.ErrRecordNotFound) {
			return nil, findErr
		}
		if existing != nil {
			if existing.UserID != userID {
				return nil, ErrIdentityAlreadyBound
			}
			if existing.ExternalUserID != externalUserID {
				return nil, ErrUserAlreadyBound
			}
			return existing, nil
		}
	}
	existingExt, findErr := s.identities.FindByExternalUserID(ctx, source, externalUserID)
	if findErr != nil && !errors.Is(findErr, gorm.ErrRecordNotFound) {
		return nil, findErr
	}
	if existingExt != nil {
		if existingExt.UserID != userID {
			return nil, ErrIdentityAlreadyBound
		}
		if unionID != "" && existingExt.ExternalUnionID != "" && existingExt.ExternalUnionID != unionID {
			return nil, ErrUserAlreadyBound
		}
		return existingExt, nil
	}

	identity := &types.ExternalIdentity{
		ID:              uuid.NewString(),
		UserID:          userID,
		Source:          source,
		ExternalUserID:  externalUserID,
		ExternalUnionID: unionID,
		SyncedAt:        timeNowPtr(),
	}
	if err := s.identities.Create(ctx, identity); err != nil {
		return nil, err
	}
	return identity, nil
}

// imSSOAuditSinkAdapter 把 interfaces.AuditLogService 适配成 imSSOAuditSink。
//
// 命名类型而不是在容器里写匿名接口：任务 174 契约要求 container.go 零匿名
// 断言，同时命名类型也让"这个 sink 只做一件事"在类型层面可见。
type imSSOAuditSinkAdapter struct {
	audit auditLogWriter
}

// auditLogWriter 是审计服务的最小面（interfaces.AuditLogService 满足它）。
type auditLogWriter interface {
	Log(ctx context.Context, entry *types.AuditLog) error
}

// NewIMSSOAuditSink 构造审计 sink（nil 时返回 nil，调用方跳过写入）。
func NewIMSSOAuditSink(audit auditLogWriter) imSSOAuditSink {
	if audit == nil {
		return nil
	}
	return &imSSOAuditSinkAdapter{audit: audit}
}

func (a *imSSOAuditSinkAdapter) Log(ctx context.Context, entry *types.AuditLog) error {
	if a == nil || a.audit == nil {
		return nil
	}
	return a.audit.Log(ctx, entry)
}

// NewIMSSOServiceFromDeps 是容器装配入口：把 interfaces.UserService 还原成
// 具体 userService（网关构造函数需要它，与钉钉同一条路），再包成统一服务。
//
// 返回 nil 表示账号面不可用（例如装配了测试替身），调用方据此不注册端点。
func NewIMSSOServiceFromDeps(
	users interfaces.UserService,
	tenants interfaces.TenantService,
	identities interfaces.ExternalIdentityRepository,
	exchanger IMSSOExchanger,
) *IMSSOService {
	if exchanger == nil {
		return nil
	}
	concrete, ok := users.(*userService)
	if !ok || concrete == nil {
		return nil
	}
	return NewIMSSOService(
		exchanger,
		NewUserServiceDingTalkGateway(concrete, tenants),
		NewDingTalkIdentityStore(identities),
	)
}
func (s *IMSSOService) resolveUser(
	ctx context.Context, info *IMSSOUserInfo, provisioning types.TenantProvisioningMode,
) (*types.User, error) {
	if strings.TrimSpace(string(provisioning)) == "" {
		provisioning = types.TenantProvisioningTenantless
	}
	source := s.exchanger.Provider()
	extUserID := strings.TrimSpace(info.ExternalUserID)
	unionID := strings.TrimSpace(info.UnionID)

	var byUnion *types.ExternalIdentity
	if unionID != "" {
		identity, err := s.identities.FindByUnionID(ctx, source, unionID)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		byUnion = identity
	}
	var byExt *types.ExternalIdentity
	if extUserID != "" {
		identity, err := s.identities.FindByExternalUserID(ctx, source, extUserID)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		byExt = identity
	}
	if byUnion != nil && byExt != nil && byUnion.UserID != byExt.UserID {
		return nil, ErrIdentityAlreadyBound
	}
	if byUnion != nil {
		return s.gateway.GetUserByID(ctx, byUnion.UserID)
	}
	if byExt != nil {
		if unionID != "" && byExt.ExternalUnionID != "" && byExt.ExternalUnionID != unionID {
			return nil, ErrIdentityAlreadyBound
		}
		return s.gateway.GetUserByID(ctx, byExt.UserID)
	}

	// 未映射：自动建号（占位邮箱按渠道区分，避免三端邮箱撞车）。
	email := strings.TrimSpace(info.Email)
	if email == "" {
		email = fmt.Sprintf("%s_%s@%s.local", source, extUserID, source)
	}
	user, err := s.gateway.ProvisionUser(ctx, &types.OIDCUserInfo{
		Username: info.Name,
		Email:    email, Claims: map[string]interface{}{},
	}, provisioning)
	if err != nil {
		return nil, err
	}
	identity := &types.ExternalIdentity{
		ID: uuid.NewString(), UserID: user.ID, Source: source,
		ExternalUserID: extUserID, ExternalUnionID: unionID,
		SyncedAt: timeNowPtr(),
	}
	if err := s.identities.Create(ctx, identity); err != nil {
		return nil, err
	}
	logger.Infof(ctx, "im sso: provisioned user %s for %s external %s", user.ID, source, extUserID)
	return user, nil
}
