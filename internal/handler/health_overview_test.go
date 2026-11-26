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

	// Nil handler MUST return 500 without panicking
	rNil := gin.New()
	rNil.Use(middleware.ErrorHandler())
	var nilHandler *HealthOverviewHandler
	rNil.GET("/api/v1/system/health-overview", nilHandler.GetHealthOverview)
	wNil := httptest.NewRecorder()
	require.NotPanics(t, func() {
		rNil.ServeHTTP(wNil, httptest.NewRequest(http.MethodGet, "/api/v1/system/health-overview", nil))
	})
	require.Equal(t, http.StatusInternalServerError, wNil.Code)

	// GET /system/health-overview also enforces HealthProbeRateLimit()
	t.Setenv("RATE_LIMIT_HEALTH_PROBE_MAX", "2")
	t.Setenv("RATE_LIMIT_HEALTH_PROBE_WINDOW_SEC", "60")
	rRL := gin.New()
	rRL.Use(middleware.ErrorHandler())
	rRL.GET("/api/v1/system/health-overview", middleware.HealthProbeRateLimit(), func(c *gin.Context) {
		ctx := context.WithValue(c.Request.Context(), types.UserIDContextKey, "company-admin")
		ctx = types.WithCaller(ctx, types.Caller{TenantID: 1, UserID: "company-admin", Role: types.TenantRoleOwner})
		c.Request = c.Request.WithContext(ctx)
		h.GetHealthOverview(c)
	})
	for i := 0; i < 2; i++ {
		wOK := httptest.NewRecorder()
		reqOK := httptest.NewRequest(http.MethodGet, "/api/v1/system/health-overview", nil)
		reqOK.RemoteAddr = "10.88.0.1:1234"
		rRL.ServeHTTP(wOK, reqOK)
		require.Equal(t, http.StatusOK, wOK.Code)
	}
	w429 := httptest.NewRecorder()
	req429 := httptest.NewRequest(http.MethodGet, "/api/v1/system/health-overview", nil)
	req429.RemoteAddr = "10.88.0.1:1234"
	rRL.ServeHTTP(w429, req429)
	require.Equal(t, http.StatusTooManyRequests, w429.Code)
}
