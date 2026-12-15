package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func orgRegressionDB(t *testing.T, models ...any) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, db.AutoMigrate(models...))
	return db
}

func TestR25R26DepartmentAndBorrowHTTP(t *testing.T) {
	db := orgRegressionDB(t, &types.Tenant{}, &types.User{}, &types.TenantMember{},
		&types.KnowledgeBase{}, &types.KBBorrowRequest{}, &types.Notification{})
	root := uint64(1)
	require.NoError(t, db.Create([]types.Tenant{
		{ID: root, Name: "company"}, {ID: 2, ParentID: &root, Name: "source"}, {ID: 3, ParentID: &root, Name: "target"},
	}).Error)
	require.NoError(t, db.Create(&types.User{ID: "mgr", Username: "mgr", Email: "mgr@test.local"}).Error)
	require.NoError(t, db.Create([]types.TenantMember{
		{TenantID: 2, UserID: "emp", Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
		{TenantID: 3, UserID: "mgr", Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
		{TenantID: 3, UserID: "viewer", Role: types.TenantRoleViewer, Status: types.TenantMemberStatusActive},
	}).Error)
	kb := types.KnowledgeBase{ID: "kb", TenantID: 3, Name: "test", Hierarchy: types.KBHierarchyDepartment}
	require.NoError(t, db.Create(&kb).Error)
	settings := &tenantPolicyKeyMapSettings{values: map[string]bool{"enterprise.org_structure": true}}
	repo := repository.NewTenantRepository(db)
	members := service.NewTenantMemberService(repository.NewTenantMemberRepository(db), nil, nil, nil)
	org := service.NewOrgStructureService(repo, nil, members, settings, nil, nil, nil, db)
	borrow := service.NewKBBorrowService(db, settings, members, repo, nil, nil)
	r := gin.New()
	r.Use(tenantPolicyErrorCapture())
	r.GET("/departments/:id", NewOrgStructureHandler(org, borrow).GetDepartment)
	r.POST("/borrow", NewOrgBorrowHandler(borrow).CreateBorrowRequest)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/departments/3", nil))
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"member_count":2`)
	ctx := context.WithValue(context.Background(), types.CallerContextKey, types.Caller{TenantID: 2, UserID: "emp"})
	w = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/borrow", strings.NewReader(`{"kb_ids":["kb"]}`))
	r.ServeHTTP(w, req.WithContext(ctx))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var notice types.Notification
	require.NoError(t, db.First(&notice, "tenant_id = 3 AND user_id = 'mgr'").Error)
	require.Contains(t, w.Body.String(), notice.SourceID)
}

func TestR28InviteUpgradeHTTPAndReview(t *testing.T) {
	db := orgRegressionDB(t, &types.Organization{}, &types.OrganizationTenantMember{},
		&types.OrganizationJoinRequest{}, &types.User{})
	repo := repository.NewOrganizationRepository(db)
	ctx := context.Background()
	require.NoError(t, repo.Create(ctx, &types.Organization{ID: "org", OwnerID: "admin",
		Name: "team", OwnerTenantID: 1, InviteCode: "code"}))
	svc := service.NewOrganizationService(repo, nil, nil, nil)
	require.NoError(t, svc.AddTenantMember(ctx, "org", 1, "admin", types.OrgRoleAdmin))
	_, err := svc.JoinByInviteCode(ctx, "code", "rep", 2)
	require.NoError(t, err)
	h := &OrganizationHandler{orgService: svc}
	post := func(tenant uint64, role string, want int) {
		t.Helper()
		r := gin.New()
		r.Use(tenantPolicyErrorCapture())
		r.POST("/:id/request-upgrade", func(c *gin.Context) {
			c.Set(types.TenantIDContextKey.String(), tenant)
			c.Set(types.UserIDContextKey.String(), "rep")
			h.RequestRoleUpgrade(c)
		})
		w := httptest.NewRecorder()
		body := strings.NewReader(`{"requested_role":"` + role + `"}`)
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/org/request-upgrade", body))
		require.Equal(t, want, w.Code, w.Body.String())
	}
	post(1, "admin", 400)
	post(9, "admin", 403)
	post(2, "viewer", 400)
	post(2, "bad", 400)
	for _, approve := range []bool{false, true} {
		post(2, "editor", 200)
		post(2, "admin", 400)
		pending, err := svc.GetPendingUpgradeRequest(ctx, "org", 2)
		require.NoError(t, err)
		require.Equal(t, types.OrgRoleViewer, pending.PrevRole)
		require.Equal(t, types.JoinRequestStatusPending, pending.Status)
		require.NoError(t, svc.ReviewJoinRequest(ctx, "org", pending.ID, approve, "admin", 1, "", nil))
		_, err = svc.GetPendingUpgradeRequest(ctx, "org", 2)
		require.ErrorIs(t, err, service.ErrJoinRequestNotFound)
		stored, err := repo.GetJoinRequestByID(ctx, pending.ID)
		require.NoError(t, err)
		role, err := svc.GetTenantRoleInOrg(ctx, "org", 2)
		require.NoError(t, err)
		if approve {
			require.Equal(t, types.JoinRequestStatusApproved, stored.Status)
			require.Equal(t, types.OrgRoleEditor, role)
		} else {
			require.Equal(t, types.JoinRequestStatusRejected, stored.Status)
			require.Equal(t, types.OrgRoleViewer, role)
		}
	}
	post(2, "viewer", 400)
}

type firstWorkspaceUser struct {
	tenantPolicyUserService
	saved uint64
}

func (u *firstWorkspaceUser) UpdateUser(_ context.Context, user *types.User) error {
	u.saved = user.TenantID
	return nil
}

func TestR29SelfServicePolicyWithSingleRoot(t *testing.T) {
	db := orgRegressionDB(t, &types.Tenant{}, &types.TenantMember{})
	require.NoError(t, db.Exec(`CREATE UNIQUE INDEX uq_tenants_single_root ON tenants(COALESCE(parent_id,-1))
		WHERE parent_id IS NULL AND deleted_at IS NULL`).Error)
	settings := &tenantPolicyKeyMapSettings{values: map[string]bool{}}
	tenants := service.NewTenantService(repository.NewTenantRepository(db), nil, settings)
	ctx := context.Background()
	root, err := tenants.CreateTenant(ctx, &types.Tenant{Name: "company"})
	require.NoError(t, err)
	require.Nil(t, root.ParentID)
	users := &firstWorkspaceUser{tenantPolicyUserService: tenantPolicyUserService{user: &types.User{ID: "new"}}}
	members := service.NewTenantMemberService(repository.NewTenantMemberRepository(db), nil, nil, nil)
	h := &TenantHandler{
		service: tenants, userService: users, systemSettingSvc: settings, memberService: members,
		config: &config.Config{Tenant: &config.TenantConfig{MaxOwnedPerUser: 1}},
	}
	r := gin.New()
	r.Use(tenantPolicyErrorCapture())
	r.POST("/tenants", h.CreateTenant)
	post := func(enabled, org bool, body string, want int) {
		t.Helper()
		settings.values["tenant.self_service_creation_enabled"] = enabled
		settings.values["enterprise.org_structure"] = org
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/tenants", strings.NewReader(body)))
		require.Equal(t, want, w.Code, w.Body.String())
	}
	const body = `{"name":"workspace","parent_id":999}`
	post(false, false, body, 403)
	post(true, true, body, 403)
	post(true, false, `{"name":"  "}`, 400)
	post(true, false, body, 201)
	require.NotZero(t, users.saved)
	child, err := tenants.GetTenantByID(ctx, users.saved)
	require.NoError(t, err)
	require.Equal(t, &root.ID, child.ParentID)
	owned, err := members.ListByUser(ctx, "new")
	require.NoError(t, err)
	require.Len(t, owned, 1)
	require.Equal(t, child.ID, owned[0].TenantID)
	require.Equal(t, types.TenantRoleOwner, owned[0].Role)
	post(true, false, body, 400)
	var count int64
	require.NoError(t, db.Model(&types.Tenant{}).Count(&count).Error)
	require.EqualValues(t, 2, count)
}
