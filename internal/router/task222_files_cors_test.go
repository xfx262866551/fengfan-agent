package router

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubTask222FileService struct {
	interfaces.FileService
}

func (stubTask222FileService) SaveFile(context.Context, *multipart.FileHeader, uint64, string) (string, error) {
	return "", nil
}
func (stubTask222FileService) SaveBytes(context.Context, []byte, uint64, string, bool) (string, error) {
	return "", nil
}
func (stubTask222FileService) GetFile(_ context.Context, _ string) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader([]byte("confidential-doc"))), nil
}
func (stubTask222FileService) DeleteFile(context.Context, string) error { return nil }
func (stubTask222FileService) CheckConnectivity(context.Context) error  { return nil }

type stubTask222ResourceCatalog struct {
	interfaces.ResourceCatalog
	res *types.StoredResource
}

func (s stubTask222ResourceCatalog) ResolveAccessGrant(_ context.Context, token string) (*types.StoredResource, error) {
	if token == "grant-tok" {
		return s.res, nil
	}
	return nil, nil
}

func (s stubTask222ResourceCatalog) ResolveReadPath(context.Context, string) (string, *types.StoredResource, error) {
	return "", nil, nil
}

type stubTask222TenantService struct {
	interfaces.TenantService
	byID map[uint64]*types.Tenant
}

func (s stubTask222TenantService) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	return s.byID[id], nil
}

func TestCORSAllowHeaders_IncludesPortalAndWorkflowTokens(t *testing.T) {
	cfg := buildCORSConfigFromEnv("https://office.example.com", "release")
	assert.Contains(t, cfg.AllowHeaders, "X-Portal-Token")
	assert.Contains(t, cfg.AllowHeaders, "X-Workflow-Secret")
}

func TestFilesAndResourceGrants_PrivateCacheHeaderAndDisabledTenantFreeze(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fileSvc := stubTask222FileService{}

	// 1. Active tenant on /files -> 200 OK with Cache-Control: private, no-store (never public).
	activeEngine := gin.New()
	activeEngine.Use(func(c *gin.Context) {
		ctx := context.WithValue(c.Request.Context(), types.TenantInfoContextKey, &types.Tenant{
			ID:     11,
			Status: "active",
		})
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	activeEngine.GET("/files", newFileServeHandler(fileSvc, nil))

	wActive := httptest.NewRecorder()
	activeEngine.ServeHTTP(wActive, httptest.NewRequest(http.MethodGet, "/files?file_path=local://11/doc.txt", nil))
	require.Equal(t, http.StatusOK, wActive.Code)
	assert.Equal(t, "private, no-store", wActive.Header().Get("Cache-Control"))

	// 2. Disabled tenant on /files -> 403 Forbidden.
	disabledEngine := gin.New()
	disabledEngine.Use(func(c *gin.Context) {
		ctx := context.WithValue(c.Request.Context(), types.TenantInfoContextKey, &types.Tenant{
			ID:     12,
			Status: types.DepartmentStatusDisabled,
		})
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	disabledEngine.GET("/files", newFileServeHandler(fileSvc, nil))

	wDisabled := httptest.NewRecorder()
	disabledEngine.ServeHTTP(wDisabled, httptest.NewRequest(http.MethodGet, "/files?file_path=local://12/doc.txt", nil))
	assert.Equal(t, http.StatusForbidden, wDisabled.Code)

	// 3. Disabled tenant on /r/:token -> 403 Forbidden.
	grantEngine := gin.New()
	catalog := stubTask222ResourceCatalog{
		res: &types.StoredResource{
			ID:           "res-12",
			TenantID:     12,
			PhysicalPath: "local://12/doc.txt",
			OriginalName: "doc.txt",
		},
	}
	tenants := stubTask222TenantService{
		byID: map[uint64]*types.Tenant{
			12: {ID: 12, Status: types.DepartmentStatusDisabled},
		},
	}
	serveResourceGrants(grantEngine, catalog, tenants, fileSvc, nil)

	wGrant := httptest.NewRecorder()
	grantEngine.ServeHTTP(wGrant, httptest.NewRequest(http.MethodGet, "/r/grant-tok", nil))
	assert.Equal(t, http.StatusForbidden, wGrant.Code)
}
