package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type stubStorageOrgService struct {
	interfaces.OrgStructureService
	isCompanyAdmin bool
}

func (s *stubStorageOrgService) IsCompanyAdmin(context.Context, string) (bool, error) {
	return s.isCompanyAdmin, nil
}

type spyParserDocReader struct {
	interfaces.DocumentReader
	lastOverrides map[string]string
}

func (s *spyParserDocReader) IsConnected() bool { return true }

func (s *spyParserDocReader) ListEngines(_ context.Context, overrides map[string]string) ([]types.ParserEngineInfo, error) {
	s.lastOverrides = overrides
	return nil, nil
}

type rootAwareTenantSvc struct {
	stubTenantService
	root *types.Tenant
}

func (s *rootAwareTenantSvc) GetCompanyRootTenant(context.Context) (*types.Tenant, error) {
	return s.root, nil
}

func TestCheckStorageEngineForbidsDepartmentAdminAndAllowsCompanyAdmin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	parentID := uint64(1)
	deptTenant := &types.Tenant{ID: 11, ParentID: &parentID}
	rootTenant := &types.Tenant{ID: 1, ParentID: nil}

	t.Run("department admin forbidden 403", func(t *testing.T) {
		h := &SystemHandler{orgService: &stubStorageOrgService{isCompanyAdmin: false}}
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		req := httptest.NewRequest(http.MethodPost, "/system/storage-engine-check", strings.NewReader(`{"provider":"local"}`))
		ctx := context.WithValue(req.Context(), types.UserIDContextKey, "dept-admin")
		ctx = context.WithValue(ctx, types.TenantInfoContextKey, deptTenant)
		ctx = context.WithValue(ctx, types.TenantRoleContextKey, types.TenantRoleAdmin)
		c.Request = req.WithContext(ctx)

		h.CheckStorageEngine(c)
		require.Equal(t, http.StatusForbidden, rec.Code)
	})

	t.Run("company admin allowed", func(t *testing.T) {
		h := &SystemHandler{orgService: &stubStorageOrgService{isCompanyAdmin: true}}
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		req := httptest.NewRequest(http.MethodPost, "/system/storage-engine-check", strings.NewReader(`{"provider":"local"}`))
		req.Header.Set("Content-Type", "application/json")
		ctx := context.WithValue(req.Context(), types.UserIDContextKey, "company-admin")
		ctx = context.WithValue(ctx, types.TenantInfoContextKey, rootTenant)
		ctx = context.WithValue(ctx, types.TenantRoleContextKey, types.TenantRoleAdmin)
		c.Request = req.WithContext(ctx)

		h.CheckStorageEngine(c)
		require.Equal(t, http.StatusOK, rec.Code)
	})
}

func TestUpdateTenantKVStorageEngineConfigForbidsDepartmentAdmin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	parentID := uint64(1)
	deptTenant := &types.Tenant{ID: 11, ParentID: &parentID}
	rootTenant := &types.Tenant{ID: 1, ParentID: nil}

	makeEngine := func(tenant *types.Tenant, isCompanyAdmin bool) *gin.Engine {
		h := &TenantHandler{
			service:    &stubTenantService{tenant: tenant},
			orgService: &stubStorageOrgService{isCompanyAdmin: isCompanyAdmin},
		}
		r := gin.New()
		r.Use(middleware.ErrorHandler())
		r.Use(func(c *gin.Context) {
			ctx := context.WithValue(c.Request.Context(), types.TenantIDContextKey, tenant.ID)
			ctx = context.WithValue(ctx, types.UserIDContextKey, "u-1")
			ctx = context.WithValue(ctx, types.TenantRoleContextKey, types.TenantRoleAdmin)
			ctx = context.WithValue(ctx, types.TenantInfoContextKey, tenant)
			c.Request = c.Request.WithContext(ctx)
			c.Set(types.TenantIDContextKey.String(), tenant.ID)
			c.Next()
		})
		r.PUT("/tenants/kv/:key", h.UpdateTenantKV)
		return r
	}

	t.Run("department admin forbidden 403", func(t *testing.T) {
		r := makeEngine(deptTenant, false)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, "/tenants/kv/storage-engine-config", strings.NewReader(`{"default_provider":"local"}`))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(rec, req)
		require.Equal(t, http.StatusForbidden, rec.Code)
	})

	t.Run("company admin passes storage gate", func(t *testing.T) {
		r := makeEngine(rootTenant, true)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, "/tenants/kv/storage-engine-config", strings.NewReader(`{bad-json`))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(rec, req)
		require.Equal(t, http.StatusBadRequest, rec.Code, "company admin must pass the 403 gate and reach payload validation")
	})
}

func TestListParserEnginesInheritsCompanyRootOverrides(t *testing.T) {
	gin.SetMode(gin.TestMode)
	parentID := uint64(1)
	deptTenant := &types.Tenant{ID: 11, ParentID: &parentID}
	rootTenant := &types.Tenant{
		ID: 1,
		ParserEngineConfig: &types.ParserEngineConfig{
			MinerUEndpoint: "https://mineru.company.example",
			MinerUAPIKey:   "root-key",
		},
		Credentials: &types.CredentialsConfig{
			WeKnoraCloud: &types.WeKnoraCloudCredentials{AppID: "root-app-id", AppSecret: "root-app-secret"},
		},
	}

	reader := &spyParserDocReader{}
	h := &SystemHandler{
		documentReader: reader,
		tenantSvc:      &rootAwareTenantSvc{stubTenantService: stubTenantService{tenant: deptTenant}, root: rootTenant},
	}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/system/parser-engines", nil)
	c.Set(types.TenantInfoContextKey.String(), deptTenant)

	h.ListParserEngines(c)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "https://mineru.company.example", reader.lastOverrides["mineru_endpoint"])
	require.Equal(t, "root-key", reader.lastOverrides["mineru_api_key"])
	require.Equal(t, "root-app-id", reader.lastOverrides["weknoracloud_app_id"])
}
