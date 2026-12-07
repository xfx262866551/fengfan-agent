package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTenantOptionalAPI_NewcomerReadOnlyAndAvatarRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)

	allowed := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/system/capabilities"},
		{http.MethodGet, "/api/v1/system/parser-engines"},
		{http.MethodGet, "/api/v1/office/weather"},
		{http.MethodPut, "/api/v1/me/office-avatar"},
	}
	for _, tc := range allowed {
		assert.True(t, isTenantOptionalAPI(tc.path, tc.method), "%s %s must allow tenant_id==0", tc.method, tc.path)
	}
	// Negative controls: mutating parser-engines or tenant KBs must NOT be tenant-optional.
	assert.False(t, isTenantOptionalAPI("/api/v1/system/parser-engines/check", http.MethodPost))
	assert.False(t, isTenantOptionalAPI("/api/v1/knowledge-bases", http.MethodGet))

	// Verify RequireRole(Viewer) with RBAC enforcement ON lets tenantless authenticated web users
	// access tenant-optional GET endpoints without 403, while blocking non-optional endpoints.
	rbacTrue := true
	cfg := &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &rbacTrue}}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		attachTenantlessUserContext(c, &types.User{ID: "u-newcomer", Username: "newcomer", IsActive: true})
		c.Next()
	})
	r.GET("/api/v1/system/capabilities", RequireRole(types.TenantRoleViewer, cfg), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	r.GET("/api/v1/system/parser-engines", RequireRole(types.TenantRoleViewer, cfg), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	r.GET("/api/v1/knowledge-bases", RequireRole(types.TenantRoleContributor, cfg), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	for _, p := range []string{"/api/v1/system/capabilities", "/api/v1/system/parser-engines"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, p, nil)
		r.ServeHTTP(w, req)
		assert.Equal(t, http.StatusOK, w.Code, "tenantless newcomer should get 200 on %s", p)
	}

	wDenied := httptest.NewRecorder()
	r.ServeHTTP(wDenied, httptest.NewRequest(http.MethodGet, "/api/v1/knowledge-bases", nil))
	assert.Equal(t, http.StatusForbidden, wDenied.Code, "non-optional route must remain 403 under RBAC")
}

type stubEmbedChannelValidator struct {
	interfaces.EmbedChannelService
	ch *types.EmbedChannel
}

func (s stubEmbedChannelValidator) LookupForEmbed(_ context.Context, id, token string) (*types.EmbedChannel, error) {
	if s.ch != nil && s.ch.ID == id && token == "valid-embed-token" {
		return s.ch, nil
	}
	return nil, service.ErrEmbedChannelNotFound
}

type stubEmbedTenantSvc struct {
	interfaces.TenantService
	tenants map[uint64]*types.Tenant
}

func (s stubEmbedTenantSvc) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	return s.tenants[id], nil
}

func TestEmbedAuth_RejectsDisabledDepartmentWorkspace(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ch := &types.EmbedChannel{
		ID:                 "ch-disabled",
		TenantID:           22,
		Enabled:            true,
		AllowedOrigins:     types.JSON(`["https://portal.example.com"]`),
		RateLimitPerMinute: 60,
		RateLimitPerDay:    1000,
	}
	tenantSvc := stubEmbedTenantSvc{
		tenants: map[uint64]*types.Tenant{
			22: {ID: 22, Name: "已停用事业部", Status: types.DepartmentStatusDisabled},
		},
	}

	r := gin.New()
	r.GET("/embed/:channel_id/config", EmbedAuth(stubEmbedChannelValidator{ch: ch}, tenantSvc, nil), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	req := httptest.NewRequest(http.MethodGet, "/embed/ch-disabled/config", nil)
	req.Header.Set("Authorization", "Embed valid-embed-token")
	req.Header.Set("Origin", "https://portal.example.com")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), "disabled")
}
