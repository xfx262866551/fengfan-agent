package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestBudgetQuotaRoutePathTenantMatchAndParamIsolation(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var seenQuotaID, seenTenantID string
	probe := gin.New()
	tenantsProbe := probe.Group("/api/v1/tenants/:id")
	quotasProbe := tenantsProbe.Group("/budget-quotas")
	quotasProbe.DELETE("/:quota_id", func(c *gin.Context) {
		seenQuotaID = c.Param("quota_id")
		seenTenantID = c.Param("id")
		c.Status(http.StatusOK)
	})
	wProbe := httptest.NewRecorder()
	probe.ServeHTTP(wProbe, httptest.NewRequest(http.MethodDelete, "/api/v1/tenants/11/budget-quotas/q-uuid-123", nil))
	require.Equal(t, http.StatusOK, wProbe.Code)
	require.Equal(t, "q-uuid-123", seenQuotaID)
	require.Equal(t, "11", seenTenantID)

	enforceRBAC := true
	cfg := &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enforceRBAC}}
	g := &rbacGuards{
		cfg:              cfg,
		apiKeyAuthorizer: middleware.NewAPIKeyRouteAuthorizer(),
	}

	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		ctx := c.Request.Context()
		ctx = context.WithValue(ctx, types.TenantIDContextKey, uint64(11))
		ctx = context.WithValue(ctx, types.UserIDContextKey, "u-dept-11")
		ctx = context.WithValue(ctx, types.TenantRoleContextKey, types.TenantRoleViewer)
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})

	bSvc := service.NewBudgetQuotaService(nil, nil, nil, nil, nil, nil, nil)
	api := r.Group("/api/v1")
	RegisterEnterpriseRoutes(api, EnterpriseHandlers{
		KBTier:          &handler.KBTierAdminHandler{},
		Stats:           &handler.OperationsStatsHandler{},
		Files:           &handler.EphemeralFileHandler{},
		Memory:          &handler.MemoryArbitrationHandler{},
		Feedback:        &handler.FeedbackHandler{},
		Identities:      &handler.ExternalIdentityHandler{},
		PromptTemplates: &handler.PromptTemplateHandler{},
		BudgetQuotas:    handler.NewBudgetQuotaHandler(bSvc),
	}, g)

	cases := []struct {
		name       string
		path       string
		wantStatus int
	}{
		{"cross-tenant budget-quotas forbidden", "/api/v1/tenants/12/budget-quotas/my", http.StatusForbidden},
		{"non-numeric tenant budget-quotas", "/api/v1/tenants/abc/budget-quotas", http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
			require.Equal(t, tc.wantStatus, w.Code)
		})
	}
}
