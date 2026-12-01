package router

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务179/A90 返工 P1-A：portalOptionalAuth 的成员态与角色必须真实。
//
// 原实现只判 `member != nil` 就把身份写进 ctx，且把角色硬编码成 viewer：
//   - 停用/待审批的成员行被当成活跃成员放行；
//   - 公司管理员切到部门空间后角色变成 viewer，服务层的「根管理员」判据失效。
// 本组把两处都钉住。

// portalAuthUserStub 只实现 ValidateToken，其余方法由嵌入的 nil 接口兜底
// （本测试不会调用它们；真调到时 panic 反而是有用的信号）。
type portalAuthUserStub struct {
	interfaces.UserService
	user *types.User
	err  error
}

func (s *portalAuthUserStub) ValidateToken(
	_ context.Context, _ string,
) (*types.User, uint64, error) {
	if s.err != nil {
		return nil, 0, s.err
	}
	return s.user, s.user.TenantID, nil
}

// portalAuthTenantStub 提供根租户与单租户读取（嵌入接口兜底其余方法）。
type portalAuthTenantStub struct {
	interfaces.TenantService
	root *types.Tenant
	byID map[uint64]*types.Tenant
}

func (s *portalAuthTenantStub) GetCompanyRootTenant(context.Context) (*types.Tenant, error) {
	return s.root, nil
}

func (s *portalAuthTenantStub) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	if t, ok := s.byID[id]; ok {
		return t, nil
	}
	return nil, nil
}

// portalAuthMemberStub 按 (user, tenant) 返回成员行（嵌入接口兜底其余方法）。
type portalAuthMemberStub struct {
	interfaces.TenantMemberService
	members map[string]*types.TenantMember
}

func memberKey(userID string, tenantID uint64) string {
	return strconv.FormatUint(tenantID, 10) + ":" + userID
}

func (s *portalAuthMemberStub) GetMembership(
	_ context.Context, userID string, tenantID uint64,
) (*types.TenantMember, error) {
	return s.members[memberKey(userID, tenantID)], nil
}

// runPortalAuth 跑一次中间件，返回写入 ctx 的 caller 与「是否写入过身份」。
func runPortalAuth(
	t *testing.T,
	users *portalAuthUserStub,
	tenants *portalAuthTenantStub,
	members *portalAuthMemberStub,
	tenantHeader string,
) (types.Caller, bool) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	var got types.Caller
	var found bool
	engine := gin.New()
	engine.Use(portalOptionalAuth(users, tenants, members))
	engine.GET("/probe", func(c *gin.Context) {
		caller := types.CallerFromContext(c.Request.Context())
		got, found = caller, caller.UserID != ""
		c.Status(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/probe", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	if tenantHeader != "" {
		req.Header.Set("X-Tenant-ID", tenantHeader)
	}
	engine.ServeHTTP(httptest.NewRecorder(), req)
	return got, found
}

// P1-A：活跃成员写入**真实角色**，不再固定 viewer。
func TestPortalOptionalAuthWritesRealMemberRole(t *testing.T) {
	users := &portalAuthUserStub{user: &types.User{ID: "u-admin", TenantID: 11, IsActive: true}}
	tenants := &portalAuthTenantStub{
		root: &types.Tenant{ID: 1, Status: "active"},
		byID: map[uint64]*types.Tenant{11: {ID: 11, Status: "active"}},
	}
	members := &portalAuthMemberStub{members: map[string]*types.TenantMember{
		memberKey("u-admin", 11): {
			UserID: "u-admin", TenantID: 11,
			Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive,
		},
	}}

	caller, ok := runPortalAuth(t, users, tenants, members, "")
	require.True(t, ok)
	assert.Equal(t, types.TenantRoleAdmin, caller.Role,
		"the middleware must pass through the member's real role, not a hardcoded viewer")
	assert.Equal(t, uint64(11), caller.TenantID)
}

// P1-A：非 active 成员必须被降级为匿名。
func TestPortalOptionalAuthRejectsInactiveMember(t *testing.T) {
	for _, status := range []types.TenantMemberStatus{"invited", "pending", "disabled"} {
		users := &portalAuthUserStub{user: &types.User{ID: "u-x", TenantID: 11, IsActive: true}}
		tenants := &portalAuthTenantStub{
			root: &types.Tenant{ID: 1, Status: "active"},
			byID: map[uint64]*types.Tenant{11: {ID: 11, Status: "active"}},
		}
		members := &portalAuthMemberStub{members: map[string]*types.TenantMember{
			memberKey("u-x", 11): {
				UserID: "u-x", TenantID: 11, Role: types.TenantRoleAdmin, Status: status,
			},
		}}

		_, ok := runPortalAuth(t, users, tenants, members, "")
		assert.False(t, ok, "a %s member must be downgraded to anonymous", status)
	}
}

// P1-A：缺失成员行（memberService 返回 nil）同样降级为匿名。
func TestPortalOptionalAuthMissingMembershipIsAnonymous(t *testing.T) {
	users := &portalAuthUserStub{user: &types.User{ID: "u-none", TenantID: 11, IsActive: true}}
	tenants := &portalAuthTenantStub{
		root: &types.Tenant{ID: 1, Status: "active"},
		byID: map[uint64]*types.Tenant{11: {ID: 11, Status: "active"}},
	}
	members := &portalAuthMemberStub{members: map[string]*types.TenantMember{}}

	_, ok := runPortalAuth(t, users, tenants, members, "")
	assert.False(t, ok, "a missing membership row must not grant an identity")
}

// P1-A：跨空间切换必须持有 root 的**活跃** Admin/Owner，且切后保留该角色。
func TestPortalOptionalAuthCrossTenantSwitchKeepsAdminRole(t *testing.T) {
	users := &portalAuthUserStub{user: &types.User{ID: "u-root", TenantID: 1, IsActive: true}}
	tenants := &portalAuthTenantStub{
		root: &types.Tenant{ID: 1, Status: "active"},
		byID: map[uint64]*types.Tenant{1: {ID: 1, Status: "active"}, 11: {ID: 11, Status: "active"}},
	}
	members := &portalAuthMemberStub{members: map[string]*types.TenantMember{
		memberKey("u-root", 1): {
			UserID: "u-root", TenantID: 1,
			Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive,
		},
	}}

	caller, ok := runPortalAuth(t, users, tenants, members, "11")
	require.True(t, ok, "a company root owner must be allowed to switch into a department space")
	assert.Equal(t, uint64(11), caller.TenantID, "the switched tenant must be the target")
	assert.Equal(t, types.TenantRoleOwner, caller.Role,
		"the root admin role must be preserved so the service layer can authorise the review")
}

// P1-A：根租户普通员工不能借 X-Tenant-ID 切到部门空间。
func TestPortalOptionalAuthViewerCannotSwitchTenant(t *testing.T) {
	users := &portalAuthUserStub{user: &types.User{ID: "u-viewer", TenantID: 1, IsActive: true}}
	tenants := &portalAuthTenantStub{
		root: &types.Tenant{ID: 1, Status: "active"},
		byID: map[uint64]*types.Tenant{1: {ID: 1, Status: "active"}, 11: {ID: 11, Status: "active"}},
	}
	members := &portalAuthMemberStub{members: map[string]*types.TenantMember{
		memberKey("u-viewer", 1): {
			UserID: "u-viewer", TenantID: 1,
			Role: types.TenantRoleViewer, Status: types.TenantMemberStatusActive,
		},
	}}

	_, ok := runPortalAuth(t, users, tenants, members, "11")
	assert.False(t, ok, "a root viewer must not switch into another tenant's space")
}

// P1-A：停用的目标租户拒绝写入身份。
func TestPortalOptionalAuthDisabledTargetTenantIsAnonymous(t *testing.T) {
	users := &portalAuthUserStub{user: &types.User{ID: "u-root", TenantID: 1, IsActive: true}}
	tenants := &portalAuthTenantStub{
		root: &types.Tenant{ID: 1, Status: "active"},
		byID: map[uint64]*types.Tenant{1: {ID: 1, Status: "active"}, 11: {ID: 11, Status: "disabled"}},
	}
	members := &portalAuthMemberStub{members: map[string]*types.TenantMember{
		memberKey("u-root", 1): {
			UserID: "u-root", TenantID: 1,
			Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive,
		},
	}}

	_, ok := runPortalAuth(t, users, tenants, members, "11")
	assert.False(t, ok, "switching into a disabled tenant must not grant an identity")
}

// P1-A：令牌校验失败一律匿名（不阻断，保证 scoped_token 可用）。
func TestPortalOptionalAuthInvalidTokenIsAnonymous(t *testing.T) {
	users := &portalAuthUserStub{err: errors.New("invalid token")}
	tenants := &portalAuthTenantStub{root: &types.Tenant{ID: 1}}
	members := &portalAuthMemberStub{members: map[string]*types.TenantMember{}}

	_, ok := runPortalAuth(t, users, tenants, members, "")
	assert.False(t, ok, "an invalid token must degrade to anonymous, not block")
}
