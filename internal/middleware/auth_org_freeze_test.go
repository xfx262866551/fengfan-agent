package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

// 阶段 1d（任务59/A60①、A52①）：部门停用后，其成员的业务请求统一拦截，
// 申请页路由放行；公司管理者例外。

// orgFlagSettings 只覆写 GetBool：组织架构开关。
type orgFlagSettings struct {
	interfaces.SystemSettingService
	enabled bool
}

func (s *orgFlagSettings) GetBool(_ context.Context, key, _ string, _ bool) bool {
	return s.enabled && key == types.OrgStructureSettingKey
}

// multiTenantFake 按 ID 返回不同租户（fakeTenantService 只支持单一租户）。
type multiTenantFake struct {
	interfaces.TenantService
	tenants map[uint64]*types.Tenant
}

func (f *multiTenantFake) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	if t, ok := f.tenants[id]; ok {
		return t, nil
	}
	return nil, errors.New("tenant not found")
}

func (f *multiTenantFake) GetTenantsByIDs(_ context.Context, ids []uint64) (map[uint64]*types.Tenant, error) {
	out := make(map[uint64]*types.Tenant, len(ids))
	for _, id := range ids {
		if t, ok := f.tenants[id]; ok {
			out[id] = t
		}
	}
	return out, nil
}

func runOrgAuthRequest(
	t *testing.T, method, path string,
	tenants *multiTenantFake, members *fakeMemberService, settings *orgFlagSettings,
	dispatch types.InternalDispatch, users map[string]*types.User,
) int {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Auth(tenants, &dispatchUserService{t: t, users: users}, members, nil, settings, cfgWithRBAC(true)))
	r.Handle(method, path, func(c *gin.Context) { c.Status(http.StatusNoContent) })
	ctx := types.WithInternalDispatch(context.Background(), dispatch)
	req := httptest.NewRequest(method, path, nil).WithContext(ctx)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w.Code
}

func orgFreezeFixtures() (*multiTenantFake, *orgFlagSettings) {
	companyRoot := uint64(1)
	tenants := &multiTenantFake{tenants: map[uint64]*types.Tenant{
		1: {ID: 1, Name: "公司"},
		2: {ID: 2, Name: "研发部", ParentID: &companyRoot, Status: types.DepartmentStatusDisabled},
		3: {ID: 3, Name: "市场部", ParentID: &companyRoot, Status: types.DepartmentStatusActive},
	}}
	return tenants, &orgFlagSettings{enabled: true}
}

func TestDisabledDepartmentBlocksBusinessAPI(t *testing.T) {
	tenants, settings := orgFreezeFixtures()
	members := newFakeMemberService()
	members.seedActive("u1", 2, types.TenantRoleContributor)
	users := map[string]*types.User{"u1": {ID: "u1", TenantID: 2, IsActive: true}}

	// A60①：停用部门的成员调业务 API → 403（等同无部门）。
	code := runOrgAuthRequest(t, http.MethodGet, "/api/v1/knowledge-bases",
		tenants, members, settings,
		types.InternalDispatch{UserID: "u1", TenantID: 2}, users)
	if code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 for disabled-department member", code)
	}
}

func TestDisabledDepartmentAllowsJoinRequestRoutes(t *testing.T) {
	tenants, settings := orgFreezeFixtures()
	members := newFakeMemberService()
	members.seedActive("u1", 2, types.TenantRoleContributor)
	users := map[string]*types.User{"u1": {ID: "u1", TenantID: 2, IsActive: true}}

	// A52①：三种无部门场景行为一致——必须仍能提交加入申请（否则死循环）。
	code := runOrgAuthRequest(t, http.MethodPost, "/api/v1/tenants/join-requests",
		tenants, members, settings,
		types.InternalDispatch{UserID: "u1", TenantID: 2}, users)
	if code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (join-request route passes middleware)", code)
	}
}

func TestDisabledDepartmentCompanyAdminStillPasses(t *testing.T) {
	tenants, settings := orgFreezeFixtures()
	members := newFakeMemberService()
	// 公司管理者：根租户 owner + 显式切换到停用部门（A60③ 场景）。
	members.seedActive("admin", 1, types.TenantRoleOwner)
	members.seedActive("admin", 2, types.TenantRoleContributor)
	users := map[string]*types.User{"admin": {ID: "admin", TenantID: 1, IsActive: true}}

	code := runOrgAuthRequest(t, http.MethodGet, "/api/v1/knowledge-bases",
		tenants, members, settings,
		types.InternalDispatch{UserID: "admin", TenantID: 2}, users)
	if code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (company admin bypasses disabled-department block)", code)
	}
}

func TestActiveDepartmentMemberUnaffected(t *testing.T) {
	tenants, settings := orgFreezeFixtures()
	members := newFakeMemberService()
	members.seedActive("u2", 3, types.TenantRoleContributor)
	users := map[string]*types.User{"u2": {ID: "u2", TenantID: 3, IsActive: true}}

	code := runOrgAuthRequest(t, http.MethodGet, "/api/v1/knowledge-bases",
		tenants, members, settings,
		types.InternalDispatch{UserID: "u2", TenantID: 3}, users)
	if code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 for active-department member", code)
	}
}

func TestDisabledDepartmentBlockOnlyWhenOrgOn(t *testing.T) {
	tenants, settings := orgFreezeFixtures()
	settings.enabled = false
	members := newFakeMemberService()
	members.seedActive("u1", 2, types.TenantRoleContributor)
	users := map[string]*types.User{"u1": {ID: "u1", TenantID: 2, IsActive: true}}

	// 开关关闭：回到旧流程，停用状态不再拦（旧部署没有组织语义）。
	code := runOrgAuthRequest(t, http.MethodGet, "/api/v1/knowledge-bases",
		tenants, members, settings,
		types.InternalDispatch{UserID: "u1", TenantID: 2}, users)
	if code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 while org structure is off", code)
	}
}
