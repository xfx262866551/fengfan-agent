package router

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/authrevocation"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func TestOrgLifecycleRouteRBACAndTransaction(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.Tenant{},
		&types.TenantMember{},
		&types.User{},
		&types.AuthToken{},
		&types.KnowledgeBase{},
		&types.Knowledge{},
		&types.Chunk{},
		&types.CustomAgent{},
		&types.PersonalSkill{},
		&types.KBBorrowGrant{},
		&types.KBBorrowRequest{},
		&types.DepartmentJoinRequest{},
	))

	rootID := uint64(1)
	require.NoError(t, db.Create(&types.Tenant{ID: 1, Name: "公司", Status: "active"}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 11, Name: "研发部", ParentID: &rootID, Status: "active"}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 12, Name: "市场部", ParentID: &rootID, Status: "active"}).Error)

	now := time.Now().UTC()
	for _, u := range []*types.User{
		{ID: "admin-1", Username: "admin", Email: "a@x.local", PasswordHash: "x", TenantID: 1, IsActive: true},
		{ID: "dept-1", Username: "dept", Email: "d@x.local", PasswordHash: "x", TenantID: 11, IsActive: true},
		{ID: "emp-1", Username: "emp", Email: "e@x.local", PasswordHash: "x", TenantID: 11, IsActive: true},
	} {
		require.NoError(t, db.Create(u).Error)
	}
	for _, m := range []*types.TenantMember{
		{UserID: "admin-1", TenantID: 1, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive, JoinedAt: now},
		{UserID: "dept-1", TenantID: 11, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive, JoinedAt: now},
		{UserID: "emp-1", TenantID: 11, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive, JoinedAt: now},
	} {
		require.NoError(t, db.Create(m).Error)
	}

	tenantRepo := repository.NewTenantRepository(db)
	memberSvc := service.NewTenantMemberService(repository.NewTenantMemberRepository(db), nil, nil, nil)
	lifecycleSvc := service.NewOrgLifecycleService(db, tenantRepo, memberSvc, nil, authrevocation.NewStore(nil))
	h := handler.NewOrgLifecycleHandler(lifecycleSvc)

	enforceRBAC := true
	g := &rbacGuards{
		cfg:              &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enforceRBAC}},
		apiKeyAuthorizer: middleware.NewAPIKeyRouteAuthorizer(),
	}

	var curUser string
	var curTenant uint64
	var curRole types.TenantRole
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		ctx := c.Request.Context()
		ctx = context.WithValue(ctx, types.UserIDContextKey, curUser)
		ctx = context.WithValue(ctx, types.TenantIDContextKey, curTenant)
		ctx = context.WithValue(ctx, types.TenantRoleContextKey, curRole)
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	v1 := r.Group("/api/v1")
	cm := v1.Group("/company/members", g.Viewer())
	cm.POST("/:user_id/offboard", h.OffboardMember)
	cm.POST("/:user_id/transfer-department", h.TransferDepartment)

	// 1. 部门管理员调用两接口均 403
	curUser, curTenant, curRole = "dept-1", 11, types.TenantRoleAdmin
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/company/members/emp-1/offboard", bytes.NewBufferString(`{"asset_strategy":"archive"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusForbidden, w.Code)

	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/company/members/emp-1/transfer-department", bytes.NewBufferString(`{"target_department_id":12}`))
	req2.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w2, req2)
	require.Equal(t, http.StatusForbidden, w2.Code)

	// 2. 公司管理员调岗 200，再离职归档 200
	curUser, curTenant, curRole = "admin-1", 1, types.TenantRoleOwner
	w3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodPost, "/api/v1/company/members/emp-1/transfer-department", bytes.NewBufferString(`{"target_department_id":12}`))
	req3.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w3, req3)
	require.Equal(t, http.StatusOK, w3.Code)

	w4 := httptest.NewRecorder()
	req4 := httptest.NewRequest(http.MethodPost, "/api/v1/company/members/emp-1/offboard", bytes.NewBufferString(`{"asset_strategy":"archive"}`))
	req4.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w4, req4)
	require.Equal(t, http.StatusOK, w4.Code)
}
