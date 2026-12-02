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

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// 钉钉开放平台端点（扫码登录）。
const (
	dingtalkUserAccessTokenURL = "https://api.dingtalk.com/v1.0/oauth2/userAccessToken"
	dingtalkContactUserURL     = "https://api.dingtalk.com/v1.0/contact/users/%s"
	dingtalkAuthorizeURL       = "https://login.dingtalk.com/oauth2/auth"
	// 凭据只从环境变量读取（源码/示例/测试不写入凭据字面量）。
	DingTalkAppKeyEnv    = "DINGTALK_APP_KEY"
	DingTalkAppSecretEnv = "DINGTALK_APP_SECRET"
)

// DingTalkSSOCodeExchanger 换取用户信息端口；真实实现打钉钉 API，测试用假实现。
type DingTalkSSOCodeExchanger interface {
	ExchangeUser(ctx context.Context, authCode string) (*types.DingTalkUserInfo, error)
}

// DingTalkIdentityStore 身份映射存储端口（SSO 解析用；sync 引擎写同一张表）。
type DingTalkIdentityStore interface {
	FindByExternalUserID(ctx context.Context, source, externalUserID string) (*types.ExternalIdentity, error)
	FindByUnionID(ctx context.Context, source, unionID string) (*types.ExternalIdentity, error)
	Create(ctx context.Context, identity *types.ExternalIdentity) error
}

// dingTalkSSOClient 真实实现：oauth2/userAccessToken + contact/users/{unionid}。
type dingTalkSSOClient struct {
	appKey    string
	appSecret string
	client    *http.Client
}

// NewDingTalkSSOClientFromEnv 从环境变量构造；凭据缺失返回错误（fail fast）。
func NewDingTalkSSOClientFromEnv() (*dingTalkSSOClient, error) {
	appKey := strings.TrimSpace(os.Getenv(DingTalkAppKeyEnv))
	appSecret := strings.TrimSpace(os.Getenv(DingTalkAppSecretEnv))
	if appKey == "" || appSecret == "" {
		return nil, fmt.Errorf("dingtalk sso: %s / %s environment variables are required",
			DingTalkAppKeyEnv, DingTalkAppSecretEnv)
	}
	cfg := secutils.DefaultSSRFSafeHTTPClientConfig()
	return &dingTalkSSOClient{
		appKey: appKey, appSecret: appSecret,
		client: secutils.NewSSRFSafeHTTPClient(cfg),
	}, nil
}

// dingTalkUserAccessTokenResponse 是 /v1.0/oauth2/userAccessToken 的响应子集。
type dingTalkUserAccessTokenResponse struct {
	AccessToken string `json:"accessToken"`
	UnionID     string `json:"unionId"`
}

// ExchangeUser 用授权码换取用户信息。
func (c *dingTalkSSOClient) ExchangeUser(ctx context.Context, authCode string) (*types.DingTalkUserInfo, error) {
	if strings.TrimSpace(authCode) == "" {
		return nil, errors.New("dingtalk sso: authCode is required")
	}
	tokenPayload, marshalErr := json.Marshal(map[string]string{
		"clientKey": c.appKey, "clientSecret": c.appSecret,
		"code": authCode, "grantType": "authorization_code",
	})
	if marshalErr != nil {
		return nil, marshalErr
	}
	tokenReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		dingtalkUserAccessTokenURL, bytes.NewReader(tokenPayload))
	if err != nil {
		return nil, err
	}
	tokenReq.Header.Set("Content-Type", "application/json")
	tokenResp, err := c.client.Do(tokenReq)
	if err != nil {
		return nil, fmt.Errorf("dingtalk sso: token exchange: %w", err)
	}
	defer func() { _ = tokenResp.Body.Close() }()
	if tokenResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("dingtalk sso: token exchange status %d", tokenResp.StatusCode)
	}
	var tokenData dingTalkUserAccessTokenResponse
	if decodeErr := json.NewDecoder(tokenResp.Body).Decode(&tokenData); decodeErr != nil {
		return nil, fmt.Errorf("dingtalk sso: decode token response: %w", decodeErr)
	}
	if tokenData.AccessToken == "" || tokenData.UnionID == "" {
		return nil, errors.New("dingtalk sso: token response missing accessToken/unionId")
	}

	userReq, err := http.NewRequestWithContext(ctx, http.MethodGet,
		fmt.Sprintf(dingtalkContactUserURL, tokenData.UnionID), nil)
	if err != nil {
		return nil, err
	}
	userReq.Header.Set("x-acs-dingtalk-access-token", tokenData.AccessToken)
	userResp, err := c.client.Do(userReq)
	if err != nil {
		return nil, fmt.Errorf("dingtalk sso: fetch contact: %w", err)
	}
	defer func() { _ = userResp.Body.Close() }()
	if userResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("dingtalk sso: fetch contact status %d", userResp.StatusCode)
	}
	var contact struct {
		UnionID string `json:"unionId"`
		UserID  string `json:"userid"`
		Name    string `json:"name"`
		Email   string `json:"email"`
	}
	if decodeErr := json.NewDecoder(userResp.Body).Decode(&contact); decodeErr != nil {
		return nil, fmt.Errorf("dingtalk sso: decode contact: %w", decodeErr)
	}
	return &types.DingTalkUserInfo{
		UserID: contact.UserID, UnionID: contact.UnionID,
		Name: contact.Name, Email: contact.Email,
	}, nil
}

// DingTalkUserGateway 是用户账号端口的窄面：解析/建号/token 签发。
// 生产实现委托 userService（同包私有方法，见 UserServiceDingTalkGateway）；
// 测试注入 stub。
type DingTalkUserGateway interface {
	GetUserByID(ctx context.Context, id string) (*types.User, error)
	ProvisionUser(ctx context.Context, info *types.OIDCUserInfo, provisioning types.TenantProvisioningMode) (*types.User, error)
	GenerateTokensForTenant(ctx context.Context, user *types.User, tenantID uint64) (string, string, error)
	ResolveLoginTenantID(ctx context.Context, user *types.User) uint64
	BuildMembershipsForUser(ctx context.Context, user *types.User, tenant *types.Tenant) []types.Membership
	GetTenantByID(ctx context.Context, id uint64) (*types.Tenant, error)
}

// UserServiceDingTalkGateway 生产装配：委托 userService（同包可访问私有方法）。
type UserServiceDingTalkGateway struct {
	svc       *userService
	tenantSvc interfaces.TenantService
}

func NewUserServiceDingTalkGateway(svc *userService, tenantSvc interfaces.TenantService) *UserServiceDingTalkGateway {
	return &UserServiceDingTalkGateway{svc: svc, tenantSvc: tenantSvc}
}

func (g *UserServiceDingTalkGateway) GetUserByID(ctx context.Context, id string) (*types.User, error) {
	return g.svc.GetUserByID(ctx, id)
}

func (g *UserServiceDingTalkGateway) ProvisionUser(
	ctx context.Context, info *types.OIDCUserInfo, provisioning types.TenantProvisioningMode,
) (*types.User, error) {
	return g.svc.provisionOIDCUser(ctx, info, provisioning)
}

func (g *UserServiceDingTalkGateway) GenerateTokensForTenant(
	ctx context.Context, user *types.User, tenantID uint64,
) (string, string, error) {
	return g.svc.generateTokensForTenant(ctx, user, tenantID)
}

func (g *UserServiceDingTalkGateway) ResolveLoginTenantID(ctx context.Context, user *types.User) uint64 {
	return g.svc.resolveLoginTenantID(ctx, user)
}

func (g *UserServiceDingTalkGateway) BuildMembershipsForUser(
	ctx context.Context, user *types.User, tenant *types.Tenant,
) []types.Membership {
	return g.svc.buildMembershipsForUser(ctx, user, tenant)
}

func (g *UserServiceDingTalkGateway) GetTenantByID(ctx context.Context, id uint64) (*types.Tenant, error) {
	return g.tenantSvc.GetTenantByID(ctx, id)
}

// DingTalkSSOService 钉钉扫码登录：授权码 → 用户信息 → 身份映射 →
// （必要时）自动建号 → 签发本地 token。流程对齐 LoginWithOIDC。
type DingTalkSSOService struct {
	gateway     DingTalkUserGateway
	identities  DingTalkIdentityStore
	exchanger   DingTalkSSOCodeExchanger
	identitySvc *ExternalIdentityService
	// auditSink 任务188 返工(P1-6②)：SSO 拒绝审计（nil 安全）。
	auditSink imSSOAuditSink
}

// NewDingTalkSSOService constructs the SSO service.
func NewDingTalkSSOService(gateway DingTalkUserGateway,
	identities DingTalkIdentityStore, exchanger DingTalkSSOCodeExchanger,
) *DingTalkSSOService {
	return &DingTalkSSOService{gateway: gateway, identities: identities, exchanger: exchanger}
}

// WithExternalIdentityService injects ExternalIdentityService for strict 1-to-1 binding and audit logging.
func (s *DingTalkSSOService) WithExternalIdentityService(svc *ExternalIdentityService) *DingTalkSSOService {
	s.identitySvc = svc
	return s
}

// WithIMSSOAuditSink 注入 SSO 拒绝审计面（任务188 返工 P1-6②，nil 安全）。
//
// 与飞书/企微共用同一个 imSSOAuditSink 接口，保证 `auth.sso_denied_inactive`
// 在三端是同一条审计动作、同一份载荷形状。
func (s *DingTalkSSOService) WithIMSSOAuditSink(sink imSSOAuditSink) *DingTalkSSOService {
	if s == nil {
		return s
	}
	s.auditSink = sink
	return s
}

// imSSOAuditSink 返回审计面（nil 安全）。
func (s *DingTalkSSOService) imSSOAuditSink() imSSOAuditSink {
	if s == nil {
		return nil
	}
	return s.auditSink
}

func (s *DingTalkSSOService) resolveIdentityBinder() *ExternalIdentityService {
	if s.identitySvc != nil {
		return s.identitySvc
	}
	if store, ok := s.identities.(*externalIdentityStore); ok && store != nil && store.repo != nil {
		return NewExternalIdentityService(store.repo)
	}
	return nil
}

// GetAuthorizeURL 构造钉钉扫码授权 URL（默认 mode="login"）。state 签名防篡改（复用 OIDC state
// 机制），nonce 由 handler 写 HttpOnly cookie，回调时校验。
func (s *DingTalkSSOService) GetAuthorizeURL(ctx context.Context, redirectURI string) (string, string, string, error) {
	return s.GetAuthorizeURLWithMode(ctx, redirectURI, "login")
}

// GetAuthorizeURLWithMode 构造钉钉扫码授权 URL，并将 mode（"login" / "bind"）绑定进 HMAC 签名 state 载荷（任务138/#9）。
func (s *DingTalkSSOService) GetAuthorizeURLWithMode(
	ctx context.Context, redirectURI, stateMode string,
) (string, string, string, error) {
	return s.GetAuthorizeURLWithModeAndRedirectPath(ctx, redirectURI, stateMode, "")
}

// GetAuthorizeURLWithModeAndRedirectPath 与 GetAuthorizeURLWithMode 相同，
// 额外把**站内回跳路径**签进 state（任务188 返工 P1-6②）。
//
// 钉钉侧此前只签了 mode，没有签 redirect_path：IM 批示卡片的免登 Deep Link
// 在钉钉渠道上会丢失，登录完只能回首页。三端现在行为一致——回跳路径一律
// 经 ValidateSafeInternalRedirect 归一后进 HMAC，回调时直接取用。
func (s *DingTalkSSOService) GetAuthorizeURLWithModeAndRedirectPath(
	ctx context.Context, redirectURI, stateMode, redirectPath string,
) (string, string, string, error) {
	appKey := strings.TrimSpace(os.Getenv(DingTalkAppKeyEnv))
	if appKey == "" {
		return "", "", "", fmt.Errorf("dingtalk sso: %s is required", DingTalkAppKeyEnv)
	}
	stateMode = strings.TrimSpace(stateMode)
	if stateMode == "" {
		stateMode = "login"
	}
	nonce, err := generateRandomString(24)
	if err != nil {
		return "", "", "", err
	}
	state, err := secutils.SignOIDCState(&secutils.OIDCStatePayload{
		Nonce: nonce,
		// 钉钉的 IdP 回跳只带 code/state，登录页要靠载荷里的 provider 认出渠道
		// （返工 P1-2 把三端 redirect_uri 统一指向前端登录页）。
		Provider:     "dingtalk",
		RedirectURI:  redirectURI,
		Mode:         stateMode,
		RedirectPath: secutils.ValidateSafeInternalRedirect(redirectPath),
	})
	if err != nil {
		return "", "", "", err
	}
	authorizeURL := fmt.Sprintf("%s?client_id=%s&redirect_uri=%s&response_type=code&scope=openid&state=%s",
		dingtalkAuthorizeURL, url.QueryEscape(appKey), url.QueryEscape(redirectURI), url.QueryEscape(state))
	return authorizeURL, state, nonce, nil
}

// LoginWithDingTalk 用授权码完成登录：换取用户信息 → unionid/userid 查身份映射
// → 未映射则自动建号（占位邮箱 + 随机密码，OidcOnlyLogin，透传 provisioning）并建映射 →
// 签发本地 token。流程对齐 LoginWithOIDC（同包复用其私有方法）。
func (s *DingTalkSSOService) LoginWithDingTalk(
	ctx context.Context, authCode string, provisioning types.TenantProvisioningMode,
) (*types.OIDCCallbackResponse, error) {
	if strings.TrimSpace(authCode) == "" {
		return nil, errors.New("authCode is required")
	}
	if strings.TrimSpace(string(provisioning)) == "" {
		provisioning = types.TenantProvisioningTenantless
	}
	info, err := s.exchanger.ExchangeUser(ctx, authCode)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(info.UnionID) == "" && strings.TrimSpace(info.UserID) == "" {
		return nil, errors.New("dingtalk sso: user info missing both unionid and userid")
	}

	user, err := s.resolveUser(ctx, info, provisioning)
	if err != nil {
		return nil, err
	}
	if !user.IsActive {
		// 任务188 返工(P1-6②)：离职/冻结账号拒签发，并写与飞书/企微同口径的
		// auth.sso_denied_inactive 审计（三端一致，安全审计才能统一查询）。
		logIMSSODenied(ctx, s.imSSOAuditSink(), "dingtalk", user.ID, "account_inactive",
			user.TenantID)
		return &types.OIDCCallbackResponse{Success: false, Message: "Account is disabled"}, nil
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
			logger.Warnf(ctx, "dingtalk login: failed to load tenant %d for user %s: %v",
				resolvedTenantID, user.ID, terr)
		}
	}
	memberships := s.gateway.BuildMembershipsForUser(ctx, user, tenant)

	return &types.OIDCCallbackResponse{
		Success:      true,
		Message:      "登录成功",
		User:         user,
		Tenant:       tenant,
		Memberships:  memberships,
		Token:        accessToken,
		RefreshToken: refreshToken,
	}, nil
}

// BindDingTalkToUser 为已登录的平台账号扫码绑定钉钉账号，严格执行双向 1 对 1。
func (s *DingTalkSSOService) BindDingTalkToUser(
	ctx context.Context, userID, authCode string,
) (*types.ExternalIdentity, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, ErrInvalidIdentity
	}
	authCode = strings.TrimSpace(authCode)
	if authCode == "" {
		return nil, errors.New("authCode is required")
	}
	if s.exchanger == nil {
		return nil, errors.New("dingtalk sso: exchanger not configured")
	}
	info, err := s.exchanger.ExchangeUser(ctx, authCode)
	if err != nil {
		return nil, err
	}
	if info == nil || (strings.TrimSpace(info.UnionID) == "" && strings.TrimSpace(info.UserID) == "") {
		return nil, errors.New("dingtalk sso: user info missing both unionid and userid")
	}

	externalUserID := strings.TrimSpace(info.UserID)
	unionID := strings.TrimSpace(info.UnionID)
	if externalUserID == "" {
		externalUserID = unionID
	}

	if binder := s.resolveIdentityBinder(); binder != nil {
		return binder.BindForUser(ctx, userID, DirectorySourceDingtalk, externalUserID, unionID, "")
	}

	// Fallback for narrow DingTalkIdentityStore test doubles without full ExternalIdentityRepository.
	if unionID != "" {
		existing, err := s.identities.FindByUnionID(ctx, DirectorySourceDingtalk, unionID)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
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
	existingExt, err := s.identities.FindByExternalUserID(ctx, DirectorySourceDingtalk, externalUserID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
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
		Source:          DirectorySourceDingtalk,
		ExternalUserID:  externalUserID,
		ExternalUnionID: unionID,
		SyncedAt:        timeNowPtr(),
	}
	if err := s.identities.Create(ctx, identity); err != nil {
		return nil, err
	}
	return identity, nil
}

// resolveUser 按 unionid → userid 顺序解析身份映射并校验 1 对 1 一致性；
// 未映射的用户自动建号并落 external_identities（同步引擎与 SSO 共用这张表——唯一真源）。
func (s *DingTalkSSOService) resolveUser(
	ctx context.Context, info *types.DingTalkUserInfo, provisioning types.TenantProvisioningMode,
) (*types.User, error) {
	if strings.TrimSpace(string(provisioning)) == "" {
		provisioning = types.TenantProvisioningTenantless
	}
	unionID := strings.TrimSpace(info.UnionID)
	extUserID := strings.TrimSpace(info.UserID)

	var byUnion *types.ExternalIdentity
	if unionID != "" {
		identity, err := s.identities.FindByUnionID(ctx, DirectorySourceDingtalk, unionID)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		byUnion = identity
	}
	var byExt *types.ExternalIdentity
	if extUserID != "" {
		identity, err := s.identities.FindByExternalUserID(ctx, DirectorySourceDingtalk, extUserID)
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

	if extUserID == "" {
		extUserID = unionID
	}

	// 未映射：自动建号（占位邮箱，随机密码；用户登录方式=SSO，透传 provisioning 参数，任务138/#9）
	email := info.Email
	if strings.TrimSpace(email) == "" {
		email = fmt.Sprintf("dingtalk_%s@dingtalk.local", extUserID)
	}
	user, err := s.gateway.ProvisionUser(ctx, &types.OIDCUserInfo{
		Username: info.Name,
		Email:    email, Claims: map[string]interface{}{},
	}, provisioning)
	if err != nil {
		return nil, err
	}
	identity := &types.ExternalIdentity{
		ID: uuid.NewString(), UserID: user.ID, Source: DirectorySourceDingtalk,
		ExternalUserID: extUserID, ExternalUnionID: unionID,
		OrgNodeExternalID: "", SyncedAt: timeNowPtr(),
	}
	if err := s.identities.Create(ctx, identity); err != nil {
		return nil, err
	}
	logger.Infof(ctx, "dingtalk sso: provisioned user %s for external %s", user.ID, extUserID)
	return user, nil
}
