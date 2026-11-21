package service

import (
	"context"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type fakeSSOExchanger struct {
	info *types.DingTalkUserInfo
	err  error
}

func (f *fakeSSOExchanger) ExchangeUser(ctx context.Context, authCode string) (*types.DingTalkUserInfo, error) {
	return f.info, f.err
}

type fakeUserGateway struct {
	byID         map[string]*types.User
	provisioned  int
	lastMode     types.TenantProvisioningMode
	tokensIssued int
}

func (g *fakeUserGateway) GetUserByID(ctx context.Context, id string) (*types.User, error) {
	if u, ok := g.byID[id]; ok {
		return u, nil
	}
	return nil, gorm.ErrRecordNotFound
}

func (g *fakeUserGateway) ProvisionUser(
	ctx context.Context, info *types.OIDCUserInfo, mode types.TenantProvisioningMode,
) (*types.User, error) {
	g.provisioned++
	g.lastMode = mode
	return &types.User{ID: "user-new-" + info.Email, IsActive: true}, nil
}

func (g *fakeUserGateway) GenerateTokensForTenant(
	ctx context.Context, user *types.User, tenantID uint64,
) (string, string, error) {
	g.tokensIssued++
	return "access-" + user.ID, "refresh-" + user.ID, nil
}

func (g *fakeUserGateway) ResolveLoginTenantID(ctx context.Context, user *types.User) uint64 {
	return 100
}

func (g *fakeUserGateway) BuildMembershipsForUser(
	ctx context.Context, user *types.User, tenant *types.Tenant,
) []types.Membership {
	return []types.Membership{{TenantID: 100, Role: types.TenantRoleContributor}}
}

func (g *fakeUserGateway) GetTenantByID(ctx context.Context, id uint64) (*types.Tenant, error) {
	return &types.Tenant{ID: id, Name: "企业"}, nil
}

// gorm 这里只用于避免未使用 import；真正断言不依赖它
var _ = gorm.ErrRecordNotFound

func newSSOHarness(t *testing.T, exchanger DingTalkSSOCodeExchanger) (
	*DingTalkSSOService, *fakeUserGateway, *sqliteIdentityStore,
) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.ExternalIdentity{}))
	store := &sqliteIdentityStore{db: db}
	gateway := &fakeUserGateway{byID: map[string]*types.User{
		"user-1": {ID: "user-1", IsActive: true},
		"user-2": {ID: "user-2", IsActive: false},
	}}
	return NewDingTalkSSOService(gateway, store, exchanger), gateway, store
}

// 别名包装：sqlite 实现走 repository（与生产同代码路径）
type sqliteIdentityStore struct{ db *gorm.DB }

func (s *sqliteIdentityStore) repo() interfaces.ExternalIdentityRepository {
	return repository.NewExternalIdentityRepository(s.db)
}

func (s *sqliteIdentityStore) FindByExternalUserID(
	ctx context.Context, source, externalUserID string,
) (*types.ExternalIdentity, error) {
	return s.repo().FindByExternalUserID(ctx, source, externalUserID)
}

func (s *sqliteIdentityStore) FindByUnionID(
	ctx context.Context, source, unionID string,
) (*types.ExternalIdentity, error) {
	return s.repo().FindByUnionID(ctx, source, unionID)
}

func (s *sqliteIdentityStore) Create(ctx context.Context, identity *types.ExternalIdentity) error {
	return s.repo().Create(ctx, identity)
}

// 正例1：已有身份映射（unionid 命中）→ 不建号，直接发 token
func TestLoginWithExistingIdentity(t *testing.T) {
	ex := &fakeSSOExchanger{info: &types.DingTalkUserInfo{
		UserID: "dt-1", UnionID: "union-1", Name: "张三", Email: "z@x.local",
	}}
	svc, gateway, store := newSSOHarness(t, ex)
	require.NoError(t, store.Create(context.Background(), &types.ExternalIdentity{
		ID: "e1", UserID: "user-1", Source: DirectorySourceDingtalk,
		ExternalUserID: "dt-1", ExternalUnionID: "union-1",
	}))
	resp, err := svc.LoginWithDingTalk(context.Background(), "auth-code", types.TenantProvisioningCreatePersonal)
	require.NoError(t, err)
	assert.True(t, resp.Success)
	assert.Equal(t, "user-1", resp.User.ID)
	assert.Equal(t, 0, gateway.provisioned) // 不建号
	assert.Equal(t, 1, gateway.tokensIssued)
}

// 正例2：未映射 → 自动建号 + 落身份映射 + 发 token
func TestLoginProvisionsUnknownUser(t *testing.T) {
	ex := &fakeSSOExchanger{info: &types.DingTalkUserInfo{
		UserID: "dt-new", UnionID: "union-new", Name: "李四",
	}}
	svc, gateway, store := newSSOHarness(t, ex)
	resp, err := svc.LoginWithDingTalk(context.Background(), "auth-code", types.TenantProvisioningCreatePersonal)
	require.NoError(t, err)
	assert.True(t, resp.Success)
	assert.Equal(t, 1, gateway.provisioned)
	identity, err := store.FindByExternalUserID(context.Background(), DirectorySourceDingtalk, "dt-new")
	require.NoError(t, err)
	assert.NotEmpty(t, identity.UserID)
}

// 负例：停用账号 → Success=false 不发 token
func TestLoginDisabledAccount(t *testing.T) {
	ex := &fakeSSOExchanger{info: &types.DingTalkUserInfo{
		UserID: "dt-2", UnionID: "union-2", Name: "王五",
	}}
	svc, gateway, store := newSSOHarness(t, ex)
	require.NoError(t, store.Create(context.Background(), &types.ExternalIdentity{
		ID: "e2", UserID: "user-2", Source: DirectorySourceDingtalk,
		ExternalUserID: "dt-2", ExternalUnionID: "union-2",
	}))
	resp, err := svc.LoginWithDingTalk(context.Background(), "auth-code", types.TenantProvisioningCreatePersonal)
	require.NoError(t, err)
	assert.False(t, resp.Success)
	assert.Empty(t, resp.Token)
	assert.Equal(t, 0, gateway.tokensIssued)
}

// 授权 URL：client_id 来自环境变量、state 可验签
func TestGetAuthorizeURL(t *testing.T) {
	t.Setenv(DingTalkAppKeyEnv, "test-app-key")
	svc := &DingTalkSSOService{}
	urlStr, state, _, err := svc.GetAuthorizeURL(context.Background(), "https://app.example/callback")
	require.NoError(t, err)
	assert.Contains(t, urlStr, "client_id=test-app-key")
	assert.Contains(t, urlStr, "redirect_uri=https%3A%2F%2Fapp.example%2Fcallback")
	payload, err := secutils.VerifyOIDCState(state)
	require.NoError(t, err)
	assert.Equal(t, "https://app.example/callback", payload.RedirectURI)
}

// 环境变量缺失 → fail fast
func TestAuthorizeURLWithoutAppKey(t *testing.T) {
	t.Setenv(DingTalkAppKeyEnv, "")
	svc := &DingTalkSSOService{}
	_, _, _, err := svc.GetAuthorizeURL(context.Background(), "https://app.example/callback")
	require.Error(t, err)
	assert.Contains(t, err.Error(), DingTalkAppKeyEnv)
}

// 空授权码 → 拒绝
func TestEmptyAuthCodeRejected(t *testing.T) {
	svc, _, _ := newSSOHarness(t, &fakeSSOExchanger{})
	_, err := svc.LoginWithDingTalk(context.Background(), "", types.TenantProvisioningCreatePersonal)
	require.Error(t, err)
	assert.True(t, strings.Contains(err.Error(), "authCode"))
}

// 任务132：已登录用户扫码绑定钉钉（1 对 1 绑定与冲突拦截）
func TestBindDingTalkToUser_StrictOneToOne(t *testing.T) {
	ex := &fakeSSOExchanger{info: &types.DingTalkUserInfo{
		UserID: "dt-bind-1", UnionID: "union-bind-1", Name: "张三",
	}}
	svc, _, store := newSSOHarness(t, ex)
	svc.WithExternalIdentityService(NewExternalIdentityService(store.repo()))

	// 1. 绑定成功
	ident, err := svc.BindDingTalkToUser(context.Background(), "user-1", "auth-1")
	require.NoError(t, err)
	assert.Equal(t, "user-1", ident.UserID)
	assert.Equal(t, "dt-bind-1", ident.ExternalUserID)
	assert.Equal(t, "union-bind-1", ident.ExternalUnionID)

	// 2. 同一用户再次扫码同一钉钉账号：幂等成功
	again, err := svc.BindDingTalkToUser(context.Background(), "user-1", "auth-2")
	require.NoError(t, err)
	assert.Equal(t, ident.ID, again.ID)

	// 3. 其他平台账号扫码绑定同一钉钉账号 -> ErrIdentityAlreadyBound
	_, err = svc.BindDingTalkToUser(context.Background(), "user-2", "auth-3")
	require.ErrorIs(t, err, ErrIdentityAlreadyBound)

	// 4. user-1 试图再绑另一个钉钉账号 -> ErrUserAlreadyBound
	ex.info = &types.DingTalkUserInfo{
		UserID: "dt-bind-2", UnionID: "union-bind-2", Name: "张三小号",
	}
	_, err = svc.BindDingTalkToUser(context.Background(), "user-1", "auth-4")
	require.ErrorIs(t, err, ErrUserAlreadyBound)
}

// resolveUser：同一用户的 unionid 与 userid 指向不同账号时拒绝
func TestResolveUserRejectsSplitIdentityConflict(t *testing.T) {
	ex := &fakeSSOExchanger{info: &types.DingTalkUserInfo{
		UserID: "dt-ext", UnionID: "union-other", Name: "冲突用户",
	}}
	svc, _, store := newSSOHarness(t, ex)
	require.NoError(t, store.Create(context.Background(), &types.ExternalIdentity{
		ID: "e-u", UserID: "user-1", Source: DirectorySourceDingtalk,
		ExternalUserID: "dt-u", ExternalUnionID: "union-other",
	}))
	require.NoError(t, store.Create(context.Background(), &types.ExternalIdentity{
		ID: "e-x", UserID: "user-2", Source: DirectorySourceDingtalk,
		ExternalUserID: "dt-ext", ExternalUnionID: "union-x",
	}))

	_, err := svc.LoginWithDingTalk(context.Background(), "code-conflict", types.TenantProvisioningCreatePersonal)
	require.ErrorIs(t, err, ErrIdentityAlreadyBound)
}

// 任务138/#9：① LoginWithDingTalk 透传 provisioning 参数到 resolveUser -> gateway.ProvisionUser，
// 默认空值时兜底为 TenantProvisioningTenantless（不再硬编码 TenantProvisioningCreatePersonal）。
func TestLoginWithDingTalkPropagatesProvisioningMode(t *testing.T) {
	t.Run("explicit tenantless mode is propagated", func(t *testing.T) {
		ex := &fakeSSOExchanger{info: &types.DingTalkUserInfo{
			UserID: "dt-prov-1", UnionID: "un-prov-1", Name: "新员工甲",
		}}
		svc, gateway, _ := newSSOHarness(t, ex)
		resp, err := svc.LoginWithDingTalk(context.Background(), "code-1", types.TenantProvisioningTenantless)
		require.NoError(t, err)
		assert.True(t, resp.Success)
		assert.Equal(t, 1, gateway.provisioned)
		assert.Equal(t, types.TenantProvisioningTenantless, gateway.lastMode)
	})

	t.Run("empty provisioning defaults to tenantless", func(t *testing.T) {
		ex := &fakeSSOExchanger{info: &types.DingTalkUserInfo{
			UserID: "dt-prov-2", UnionID: "un-prov-2", Name: "新员工乙",
		}}
		svc, gateway, _ := newSSOHarness(t, ex)
		resp, err := svc.LoginWithDingTalk(context.Background(), "code-2", "")
		require.NoError(t, err)
		assert.True(t, resp.Success)
		assert.Equal(t, 1, gateway.provisioned)
		assert.Equal(t, types.TenantProvisioningTenantless, gateway.lastMode)
	})

	t.Run("explicit create_personal mode is honored", func(t *testing.T) {
		ex := &fakeSSOExchanger{info: &types.DingTalkUserInfo{
			UserID: "dt-prov-3", UnionID: "un-prov-3", Name: "新员工丙",
		}}
		svc, gateway, _ := newSSOHarness(t, ex)
		resp, err := svc.LoginWithDingTalk(context.Background(), "code-3", types.TenantProvisioningCreatePersonal)
		require.NoError(t, err)
		assert.True(t, resp.Success)
		assert.Equal(t, 1, gateway.provisioned)
		assert.Equal(t, types.TenantProvisioningCreatePersonal, gateway.lastMode)
	})
}

// 任务138/#9：③ GetAuthorizeURLWithMode 将 state_mode 签入 HMAC state 载荷。
func TestGetAuthorizeURLWithModeSignsMode(t *testing.T) {
	t.Setenv(DingTalkAppKeyEnv, "test-app-key")
	svc := &DingTalkSSOService{}

	_, bindState, bindNonce, err := svc.GetAuthorizeURLWithMode(
		context.Background(), "https://app.example/cb", "bind",
	)
	require.NoError(t, err)
	payload, err := secutils.VerifyOIDCState(bindState)
	require.NoError(t, err)
	assert.Equal(t, bindNonce, payload.Nonce)
	assert.Equal(t, "bind", payload.Mode)
}
