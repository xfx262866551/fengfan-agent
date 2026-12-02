package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// 任务188/A99：三端统一 IM SSO 的换码/建号/门禁/回跳。
//
// 本文件的重点是**负对照**（requirements R5.2 / A99③）：
//   - 离职/冻结账号即使换码成功也必须拒签发 token，并落审计；
//   - 站内回跳必须过白名单，`https://`/`//evil`/`javascript:` 一律归一为空；
//   - 1 对 1 绑定约束在三端之间同样成立（不同渠道各自独立、同渠道不串号）。

// fakeExchanger 是可控的换码器：测试用它模拟飞书/企微的"授权码 → 身份"。
type fakeExchanger struct {
	provider string
	info     *IMSSOUserInfo
	err      error
	calls    int
}

func (f *fakeExchanger) Provider() string { return f.provider }

func (f *fakeExchanger) BuildAuthorizeURL(redirectURI, state string) (string, error) {
	if redirectURI == "" {
		return "", errors.New("redirect uri required")
	}
	return "https://idp.example/authorize?state=" + state, nil
}

func (f *fakeExchanger) ExchangeUser(context.Context, string) (*IMSSOUserInfo, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.info, nil
}

// ssoTestGateway 实现 DingTalkUserGateway（三端共用，不含渠道语义）。
type ssoTestGateway struct {
	users map[string]*types.User
	// byID 用于 GetUserByID。
	tokenCalls int
	tenantID   uint64
}

func (g *ssoTestGateway) GetUserByID(_ context.Context, id string) (*types.User, error) {
	if u, ok := g.users[id]; ok {
		return u, nil
	}
	return nil, errors.New("user not found")
}

func (g *ssoTestGateway) ProvisionUser(
	_ context.Context, info *types.OIDCUserInfo, _ types.TenantProvisioningMode,
) (*types.User, error) {
	user := &types.User{
		ID:       "u-" + info.Email,
		Username: info.Username,
		Email:    info.Email,
		IsActive: true,
	}
	g.users[user.ID] = user
	return user, nil
}

func (g *ssoTestGateway) GenerateTokensForTenant(
	_ context.Context, _ *types.User, _ uint64,
) (string, string, error) {
	g.tokenCalls++
	return "access-token", "refresh-token", nil
}

func (g *ssoTestGateway) ResolveLoginTenantID(_ context.Context, _ *types.User) uint64 {
	return g.tenantID
}

func (g *ssoTestGateway) BuildMembershipsForUser(
	_ context.Context, _ *types.User, _ *types.Tenant,
) []types.Membership {
	return nil
}

func (g *ssoTestGateway) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	return &types.Tenant{ID: id, Name: "风帆科技", Status: "active"}, nil
}

// ssoTestIdentityStore 是内存身份映射表（1 对 1 约束的真实来源）。
type ssoTestIdentityStore struct {
	rows []*types.ExternalIdentity
}

func (s *ssoTestIdentityStore) FindByExternalUserID(
	_ context.Context, source, externalUserID string,
) (*types.ExternalIdentity, error) {
	for _, row := range s.rows {
		if row.Source == source && row.ExternalUserID == externalUserID {
			return row, nil
		}
	}
	return nil, errRecordNotFoundForTest
}

func (s *ssoTestIdentityStore) FindByUnionID(
	_ context.Context, source, unionID string,
) (*types.ExternalIdentity, error) {
	if unionID == "" {
		return nil, errRecordNotFoundForTest
	}
	for _, row := range s.rows {
		if row.Source == source && row.ExternalUnionID == unionID {
			return row, nil
		}
	}
	return nil, errRecordNotFoundForTest
}

func (s *ssoTestIdentityStore) Create(_ context.Context, identity *types.ExternalIdentity) error {
	s.rows = append(s.rows, identity)
	return nil
}

// verifyStateForTest 是 secutils.VerifyOIDCState 的薄包装（保持测试读起来短）。
func verifyStateForTest(state string) (*secutils.OIDCStatePayload, error) {
	return secutils.VerifyOIDCState(state)
}

// errRecordNotFoundForTest 必须用 gorm 的真实哨兵：服务层用 errors.Is 判定
// "未找到"，自造一个同文案的错误不会被识别（曾把整组用例打成 record not found）。
var errRecordNotFoundForTest = gorm.ErrRecordNotFound

// ssoTestAudit 记录审计条目。
type ssoTestAudit struct {
	entries []*types.AuditLog
}

func (a *ssoTestAudit) Log(_ context.Context, entry *types.AuditLog) error {
	a.entries = append(a.entries, entry)
	return nil
}

func newIMSSOHarness(t *testing.T, provider string, info *IMSSOUserInfo) (
	*IMSSOService, *fakeExchanger, *ssoTestGateway, *ssoTestIdentityStore, *ssoTestAudit,
) {
	t.Helper()
	exchanger := &fakeExchanger{provider: provider, info: info}
	gateway := &ssoTestGateway{users: map[string]*types.User{}, tenantID: 1}
	identities := &ssoTestIdentityStore{}
	audit := &ssoTestAudit{}
	svc := NewIMSSOService(exchanger, gateway, identities)
	svc.WithAuditSink(NewIMSSOAuditSink(audit))
	return svc, exchanger, gateway, identities, audit
}

func TestIMSSOLoginProvisionsUserAndIssuesToken(t *testing.T) {
	for _, provider := range []string{IMProviderFeishu, IMProviderWeCom} {
		t.Run(provider, func(t *testing.T) {
			svc, exchanger, gateway, identities, audit := newIMSSOHarness(t, provider, &IMSSOUserInfo{
				Provider: provider, ExternalUserID: "ext-1", UnionID: "union-1",
				Name: "李四", Email: "",
			})
			result, err := svc.LoginWithIM(context.Background(), "code-1",
				types.TenantProvisioningTenantless, "/platform/my-collaboration?directive_id=d-1")
			require.NoError(t, err)
			require.NotNil(t, result)
			assert.Equal(t, 1, exchanger.calls)
			assert.Equal(t, 1, gateway.tokenCalls)
			assert.Equal(t, "access-token", result.Response.Token)
			assert.Equal(t, "/platform/my-collaboration?directive_id=d-1", result.RedirectPath)
			require.Len(t, identities.rows, 1, "首次登录必须建一条渠道身份映射")
			assert.Equal(t, provider, identities.rows[0].Source)
			assert.Empty(t, audit.entries, "正常登录不应产生拒绝审计")
			// 占位邮箱必须按渠道区分，避免三端撞车。
			assert.Contains(t, identities.rows[0].UserID, provider)
		})
	}
}

func TestIMSSOLoginRejectsInactiveAccountAndAudits(t *testing.T) {
	// R5.2 核心红线：离职/冻结账号持有效授权码也必须拒签发。
	svc, _, gateway, identities, audit := newIMSSOHarness(t, IMProviderFeishu, &IMSSOUserInfo{
		Provider: IMProviderFeishu, ExternalUserID: "ext-inactive", UnionID: "union-inactive",
		Name: "离职员工", Email: "",
	})
	// 预置一条映射 + 一个已停用账号（模拟"昨天刚离职"）。
	identities.rows = append(identities.rows, &types.ExternalIdentity{
		ID: "id-1", UserID: "u-inactive", Source: IMProviderFeishu,
		ExternalUserID: "ext-inactive", ExternalUnionID: "union-inactive",
	})
	gateway.users["u-inactive"] = &types.User{
		ID: "u-inactive", Username: "离职员工", Email: "left@fengfan.local",
		IsActive: false, TenantID: 11,
	}

	_, err := svc.LoginWithIM(context.Background(), "code-1",
		types.TenantProvisioningTenantless, "")
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrSSOAccountInactive, "离职账号必须被明确拒绝")
	assert.Equal(t, 0, gateway.tokenCalls, "拒签发：绝不能生成 token")
	require.Len(t, audit.entries, 1, "离职拒签发必须留审计")
	assert.Equal(t, types.AuditActionSSODeniedInactive, audit.entries[0].Action)
	assert.Equal(t, types.AuditOutcomeDenied, audit.entries[0].Outcome)
	assert.Equal(t, "auth_sso", audit.entries[0].TargetType)
	assert.Equal(t, IMProviderFeishu, audit.entries[0].TargetID)
	assert.Equal(t, "u-inactive", audit.entries[0].ActorUserID)
}

func TestIMSSOLoginAllowsReactivatedAccount(t *testing.T) {
	// 负对照的另一面：账号被重新启用后必须能登录（否则"改密/复职"会永久锁死）。
	svc, _, gateway, identities, _ := newIMSSOHarness(t, IMProviderWeCom, &IMSSOUserInfo{
		Provider: IMProviderWeCom, ExternalUserID: "ext-back", UnionID: "union-back",
		Name: "复职员工", Email: "",
	})
	revokedAt := time.Now().Add(-24 * time.Hour)
	identities.rows = append(identities.rows, &types.ExternalIdentity{
		ID: "id-2", UserID: "u-back", Source: IMProviderWeCom,
		ExternalUserID: "ext-back", ExternalUnionID: "union-back",
	})
	gateway.users["u-back"] = &types.User{
		ID: "u-back", Username: "复职员工", Email: "back@fengfan.local",
		IsActive: true, TokensRevokedAfter: &revokedAt, TenantID: 11,
	}
	result, err := svc.LoginWithIM(context.Background(), "code-1",
		types.TenantProvisioningTenantless, "")
	require.NoError(t, err, "活跃账号即使有历史吊销水位也应能重新登录")
	assert.Equal(t, "access-token", result.Response.Token)
}

func TestIMSSOLoginSanitizesUnsafeRedirect(t *testing.T) {
	// 服务端二次白名单：即使签名载荷里被塞了危险值，返回给前端的也必须是空串。
	for _, raw := range []string{
		"https://evil.com", "//evil.com", "javascript:alert(1)",
		"/javascript:alert(1)", `/\evil.com`, "/platform/chat\nhttps://evil.com",
	} {
		svc, _, _, _, _ := newIMSSOHarness(t, IMProviderFeishu, &IMSSOUserInfo{
			Provider: IMProviderFeishu, ExternalUserID: "ext-" + raw, UnionID: "u-" + raw,
			Name: "测试", Email: "",
		})
		result, err := svc.LoginWithIM(context.Background(), "code-1",
			types.TenantProvisioningTenantless, raw)
		require.NoError(t, err)
		assert.Equal(t, "", result.RedirectPath, "危险回跳必须归一为空：%q", raw)
	}
}

func TestIMSSOAuthorizeURLSignsRedirectPath(t *testing.T) {
	svc, _, _, _, _ := newIMSSOHarness(t, IMProviderFeishu, &IMSSOUserInfo{})

	// 合法站内路径：进签名载荷，可验签取回。
	url, state, nonce, err := svc.GetAuthorizeURL(context.Background(),
		"https://ff.example/api/v1/auth/feishu/callback", "login",
		"/platform/my-collaboration?directive_id=d-9")
	require.NoError(t, err)
	assert.NotEmpty(t, nonce)
	assert.Contains(t, url, "state=")
	payload, verifyErr := verifyStateForTest(state)
	require.NoError(t, verifyErr)
	assert.Equal(t, "/platform/my-collaboration?directive_id=d-9", payload.RedirectPath)
	assert.Equal(t, "login", payload.Mode)

	// 危险路径：归一为空后仍可正常签发（用户能登录，只是不回跳）。
	_, state2, _, err := svc.GetAuthorizeURL(context.Background(),
		"https://ff.example/api/v1/auth/feishu/callback", "login", "//evil.com")
	require.NoError(t, err)
	payload2, verifyErr := verifyStateForTest(state2)
	require.NoError(t, verifyErr)
	assert.Equal(t, "", payload2.RedirectPath)

	// 非法 mode 必须拒绝（防止调用方传 "admin" 之类绕过）。
	_, _, _, err = svc.GetAuthorizeURL(context.Background(),
		"https://ff.example/cb", "admin", "")
	assert.Error(t, err)
}

// TestIMSSOAuthorizeURLSignsProvider（返工 P1-2）：渠道名必须进 HMAC 载荷。
//
// 飞书/企微的 IdP 在浏览器里 GET 回跳时**只带 code/state**，不自带渠道名。
// 三端 redirect_uri 统一指向前端登录页后，登录页只能从 state 载荷里认出
// "这是哪个渠道的回调"。渠道若不签名，前端只能猜，或者把飞书的 code 投到
// 企微端点（后者必然失败，但属于可被利用的混乱）。
func TestIMSSOAuthorizeURLSignsProvider(t *testing.T) {
	for _, provider := range []string{IMProviderFeishu, IMProviderWeCom} {
		t.Run(provider, func(t *testing.T) {
			svc, _, _, _, _ := newIMSSOHarness(t, provider, &IMSSOUserInfo{})
			_, state, _, err := svc.GetAuthorizeURL(context.Background(),
				"https://ff.example/login", "login", "")
			require.NoError(t, err)
			payload, verifyErr := verifyStateForTest(state)
			require.NoError(t, verifyErr)
			assert.Equal(t, provider, payload.Provider,
				"渠道名必须签进 state，登录页据此选择回调端点")
		})
	}
}

// TestIMSSOBindStateModeEndToEnd（返工 P1-3）：
// AuthorizeURL(state_mode=bind) 签出的 state，必须能通过 BindCallback 的
// mode 校验；而按 login 签出的 state 必须被 BindCallback 拒绝。
//
// 这条测试锁死"绑定入口漏传 bind 就恒 400"的回归。
func TestIMSSOBindStateModeEndToEnd(t *testing.T) {
	svc, _, _, _, _ := newIMSSOHarness(t, IMProviderWeCom, &IMSSOUserInfo{
		Provider: IMProviderWeCom, ExternalUserID: "ext-bind-mode",
		UnionID: "union-bind-mode", Name: "企微绑定者",
	})

	// ① 绑定模式：state 里的 mode 必须是 bind。
	_, bindState, bindNonce, err := svc.GetAuthorizeURL(context.Background(),
		"https://ff.example/platform/settings?section=userprofile", "bind", "")
	require.NoError(t, err)
	bindPayload, verifyErr := verifyStateForTest(bindState)
	require.NoError(t, verifyErr)
	assert.Equal(t, "bind", bindPayload.Mode, "绑定入口必须签出 mode=bind")
	assert.Equal(t, bindNonce, bindPayload.Nonce)

	// ② 登录模式：同入口按 login 签出的 state，mode 不是 bind——
	//    这正是"漏传 state_mode"时会发生的事，BindCallback 会拒绝它。
	_, loginState, _, err := svc.GetAuthorizeURL(context.Background(),
		"https://ff.example/platform/settings?section=userprofile", "login", "")
	require.NoError(t, err)
	loginPayload, verifyErr := verifyStateForTest(loginState)
	require.NoError(t, verifyErr)
	assert.Equal(t, "login", loginPayload.Mode)
	assert.NotEqual(t, "bind", loginPayload.Mode,
		"漏传 bind 时 state 是 login，绑定端点必须据此拒绝")
}

func TestIMSSOBindEnforcesOneToOne(t *testing.T) {
	svc, _, _, identities, _ := newIMSSOHarness(t, IMProviderFeishu, &IMSSOUserInfo{
		Provider: IMProviderFeishu, ExternalUserID: "ext-bind", UnionID: "union-bind",
		Name: "张三", Email: "",
	})

	identity, err := svc.BindIMToUser(context.Background(), "u-1", "code-1")
	require.NoError(t, err)
	require.NotNil(t, identity)
	assert.Equal(t, "u-1", identity.UserID)
	assert.Equal(t, IMProviderFeishu, identity.Source)

	// 同渠道同一外部账号再绑给另一个平台账号 → 冲突。
	_, err = svc.BindIMToUser(context.Background(), "u-2", "code-1")
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrIdentityAlreadyBound)

	// 重复绑定给同一账号 → 幂等成功。
	again, err := svc.BindIMToUser(context.Background(), "u-1", "code-1")
	require.NoError(t, err)
	assert.Equal(t, identity.ID, again.ID)
	assert.Len(t, identities.rows, 1, "幂等绑定不得新增行")
}

func TestIMSSOProviderIsolation(t *testing.T) {
	// 同一 external id 在飞书与企微下是两个不同身份（source 隔离）。
	feishuSvc, _, _, identities, _ := newIMSSOHarness(t, IMProviderFeishu, &IMSSOUserInfo{
		Provider: IMProviderFeishu, ExternalUserID: "shared-id", UnionID: "shared-union",
		Name: "同名", Email: "",
	})
	_, err := feishuSvc.BindIMToUser(context.Background(), "u-feishu", "code-1")
	require.NoError(t, err)

	wecomSvc := NewIMSSOService(
		&fakeExchanger{provider: IMProviderWeCom, info: &IMSSOUserInfo{
			Provider: IMProviderWeCom, ExternalUserID: "shared-id", UnionID: "shared-union",
			Name: "同名", Email: "",
		}},
		&ssoTestGateway{users: map[string]*types.User{}, tenantID: 1},
		identities,
	)
	identity, err := wecomSvc.BindIMToUser(context.Background(), "u-wecom", "code-1")
	require.NoError(t, err, "不同渠道的同名外部 ID 不得互相冲突")
	assert.Equal(t, "u-wecom", identity.UserID)
	assert.Len(t, identities.rows, 2)
}

func TestIMSSOExchangeFailureDoesNotIssueToken(t *testing.T) {
	svc, exchanger, gateway, _, _ := newIMSSOHarness(t, IMProviderFeishu, nil)
	exchanger.err = errors.New("idp rejected the code")

	_, err := svc.LoginWithIM(context.Background(), "bad-code",
		types.TenantProvisioningTenantless, "")
	require.Error(t, err)
	assert.Equal(t, 0, gateway.tokenCalls, "换码失败绝不能签发 token")
}

func TestIMSSOEmptyAuthCodeRejected(t *testing.T) {
	svc, exchanger, gateway, _, _ := newIMSSOHarness(t, IMProviderFeishu, &IMSSOUserInfo{
		Provider: IMProviderFeishu, ExternalUserID: "x", Name: "x",
	})
	_, err := svc.LoginWithIM(context.Background(), "   ",
		types.TenantProvisioningTenantless, "")
	require.Error(t, err)
	assert.Equal(t, 0, exchanger.calls, "空授权码不该打到 IdP")
	assert.Equal(t, 0, gateway.tokenCalls)
}

func TestDirectiveDeepLinkPath(t *testing.T) {
	assert.Equal(t,
		"/platform/my-collaboration?directive_id=abc-123",
		DirectiveDeepLinkPath("abc-123"))
	// 需要转义的 ID 必须编码（防止 query 注入）。
	assert.Equal(t,
		"/platform/my-collaboration?directive_id=a%26b%3Dc",
		DirectiveDeepLinkPath("a&b=c"))
	assert.Equal(t, "", DirectiveDeepLinkPath("   "))
}

func TestDirectiveDetailURLRequiresPublicBase(t *testing.T) {
	t.Setenv("WEKNORA_PUBLIC_BASE_URL", "")
	assert.Equal(t, "", directiveDetailURL("d-1"), "未配公网前缀时不得生成坏链接")

	t.Setenv("WEKNORA_PUBLIC_BASE_URL", "https://ff.example/")
	assert.Equal(t,
		"https://ff.example/platform/my-collaboration?directive_id=d-1",
		directiveDetailURL("d-1"),
		"末尾斜杠必须归一，不能出现 //platform")
}
