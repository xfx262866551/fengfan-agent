package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type healthOrgStub struct {
	interfaces.OrgStructureService
	companyAdmins map[string]bool
}

func (s *healthOrgStub) IsCompanyAdmin(_ context.Context, userID string) (bool, error) {
	return s.companyAdmins[userID], nil
}

func TestHealthOverviewHandlerRBACAndProbe(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)

	svc := service.NewHealthOverviewService(db, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	orgStub := &healthOrgStub{
		companyAdmins: map[string]bool{
			"company-admin": true,
			"dept-mgr":      false,
			"emp-1":         false,
		},
	}
	h := NewHealthOverviewHandler(svc, orgStub)

	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.GET("/api/v1/system/health-overview", func(c *gin.Context) {
		uid := c.GetHeader("X-Test-User")
		role := types.TenantRole(c.GetHeader("X-Test-Role"))
		ctx := c.Request.Context()
		ctx = context.WithValue(ctx, types.UserIDContextKey, uid)
		ctx = types.WithCaller(ctx, types.Caller{TenantID: 1, UserID: uid, Role: role})
		c.Request = c.Request.WithContext(ctx)
		h.GetHealthOverview(c)
	})
	r.POST("/api/v1/system/health-overview/probe", func(c *gin.Context) {
		uid := c.GetHeader("X-Test-User")
		role := types.TenantRole(c.GetHeader("X-Test-Role"))
		ctx := c.Request.Context()
		ctx = context.WithValue(ctx, types.UserIDContextKey, uid)
		ctx = types.WithCaller(ctx, types.Caller{TenantID: 1, UserID: uid, Role: role})
		c.Request = c.Request.WithContext(ctx)
		h.ProbeHealthOverview(c)
	})

	// Department manager -> 403 on GET and POST
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		path := "/api/v1/system/health-overview"
		if method == http.MethodPost {
			path += "/probe"
		}
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("X-Test-User", "dept-mgr")
		req.Header.Set("X-Test-Role", string(types.TenantRoleAdmin))
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusForbidden, w.Code)
	}

	// Regular employee -> 403 on GET and POST
	wEmp := httptest.NewRecorder()
	reqEmp := httptest.NewRequest(http.MethodGet, "/api/v1/system/health-overview", nil)
	reqEmp.Header.Set("X-Test-User", "emp-1")
	reqEmp.Header.Set("X-Test-Role", string(types.TenantRoleViewer))
	r.ServeHTTP(wEmp, reqEmp)
	require.Equal(t, http.StatusForbidden, wEmp.Code)

	// Company admin -> 200 with 7 components
	wAdm := httptest.NewRecorder()
	reqAdm := httptest.NewRequest(http.MethodPost, "/api/v1/system/health-overview/probe", nil)
	reqAdm.Header.Set("X-Test-User", "company-admin")
	reqAdm.Header.Set("X-Test-Role", string(types.TenantRoleOwner))
	r.ServeHTTP(wAdm, reqAdm)
	require.Equal(t, http.StatusOK, wAdm.Code)

	var body struct {
		Success bool                 `json:"success"`
		Data    types.HealthOverview `json:"data"`
	}
	require.NoError(t, json.Unmarshal(wAdm.Body.Bytes(), &body))
	require.True(t, body.Success)
	require.Len(t, body.Data.Components, 7)
}
