package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// 任务165/A56：routes_enterprise.go 剩余 8 个 /tenants/:id/* 子路由组必须与
// operations/feedback/analytics 同口径挂 PathTenantMatch()，否则跨租户路径
// 会静默回退到调用者自身数据返回 200。
//
// 本测试同时钉住两处刻意例外，防止后人「顺手统一」误伤：
//   - /document-workflows：:id 是总公司管理员的跨部门审批视角（鉴权在
//     service.ListForScope），绝不能挂守卫；
//   - /kb-access-requests：PRD 8-47 废弃接口（组织架构开启返回 410），保持原样。
func TestEnterpriseRemainingRoutesPathTenantMatch(t *testing.T) {
	previousMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { gin.SetMode(previousMode) })

	enforceRBAC := true
	cfg := &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enforceRBAC}}
	g := &rbacGuards{
		cfg:              cfg,
		apiKeyAuthorizer: middleware.NewAPIKeyRouteAuthorizer(),
	}

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(
		&types.EnterprisePlatformSettings{}, &types.EnterpriseKBColumns{},
	))
	require.NoError(t, db.Exec(`INSERT INTO enterprise_platform_settings (id) VALUES (1)`).Error)
	// 文档工作流与营销的 handler 只做路由注册，越权判定在 service；这里给
	// 空 db 即可，正对照只断言「不被守卫拦成路径不匹配」。
	require.NoError(t, db.Exec(`
		CREATE TABLE IF NOT EXISTS document_workflows (
			id VARCHAR(64) PRIMARY KEY, tenant_id INTEGER NOT NULL DEFAULT 0,
			title VARCHAR(255), status VARCHAR(32), author_user_id VARCHAR(64),
			created_at DATETIME, updated_at DATETIME, deleted_at DATETIME
		);
	`).Error)

	newEngine := func(tenantID uint64, role types.TenantRole, userID string) *gin.Engine {
		r := gin.New()
		r.Use(middleware.ErrorHandler())
		r.Use(func(c *gin.Context) {
			ctx := types.WithCaller(c.Request.Context(), types.Caller{
				TenantID: tenantID, UserID: userID, Role: role,
			})
			ctx = context.WithValue(ctx, types.TenantIDContextKey, tenantID)
			ctx = context.WithValue(ctx, types.UserIDContextKey, userID)
			ctx = context.WithValue(ctx, types.TenantRoleContextKey, role)
			c.Request = c.Request.WithContext(ctx)
			c.Next()
		})
		api := r.Group("/api/v1")
		RegisterEnterpriseRoutes(api, EnterpriseHandlers{
			KBTier: handler.NewKBTierAdminHandler(
				service.NewKBTierAdminService(db, repository.NewKBAccessRequestRepository(db), &memoryAdminAudit{}), nil),
			Stats: handler.NewOperationsStatsHandler(
				repository.NewLLMUsageRepository(db), repository.NewNoAnswerRecordRepository(db),
				service.NewUsageDepartmentService(
					repository.NewLLMUsageRepository(db), repository.NewExternalOrgNodeRepository(db))),
			Files: handler.NewEphemeralFileHandler(
				service.NewEphemeralFileService(repository.NewEphemeralFileStore(db), echoTextParser{})),
			Memory: handler.NewMemoryArbitrationHandler(service.NewMemoryArbitrationService(db)),
			Feedback: handler.NewFeedbackHandler(
				service.NewFeedbackService(repository.NewMessageFeedbackRepository(db))),
			Identities: handler.NewExternalIdentityHandler(
				service.NewExternalIdentityService(repository.NewExternalIdentityRepository(db))),
			SessionHistory: handler.NewSessionHistoryHandler(service.NewSessionHistoryService(db)),
			ToolTiers:      handler.NewToolTierHandler(),
			ExternalDB: handler.NewExternalDataSourceHandler(
				service.NewExternalDataSourceService(
					repository.NewExternalDataSourceRepository(db), nil, &memoryAdminAudit{}, nil), nil),
			DocWorkflows: handler.NewDocumentWorkflowHandler(
				service.NewDocumentWorkflowService(
					repository.NewDocumentWorkflowRepository(db), nil, &memoryAdminAudit{}, nil)),
			Marketing:    handler.NewMarketingHandler(nil, nil),
			OfficeConfig: handler.NewOfficeConfigHandler(nil, nil),
		}, g)
		return r
	}

	// 负对照：租户 11 调租户 1 的路径 → 一律 403（守卫拦下，绝不静默回退）。
	foreign := newEngine(11, types.TenantRoleAdmin, "admin-11")
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPatch, "/api/v1/tenants/1/kbs/kb-1/tier", `{"tier":"department"}`},
		{http.MethodGet, "/api/v1/tenants/1/settings/enterprise-agreement", ""},
		{http.MethodGet, "/api/v1/tenants/1/sessions/s1/files", ""},
		{http.MethodGet, "/api/v1/tenants/1/memories", ""},
		{http.MethodGet, "/api/v1/tenants/1/external-identities", ""},
		{http.MethodGet, "/api/v1/tenants/1/external-data-sources", ""},
		{http.MethodGet, "/api/v1/tenants/1/marketing/config", ""},
		{http.MethodPost, "/api/v1/tenants/1/knowledge-bases/kb-1/marketing/prompt/enhance", `{"prompt":"p"}`},
		{http.MethodGet, "/api/v1/tenants/1/office/brand", ""},
		{http.MethodPut, "/api/v1/tenants/1/office/brand", `{"slogan":"x"}`},
		{http.MethodPost, "/api/v1/tenants/1/office/brand/logo", ""},
		{http.MethodGet, "/api/v1/tenants/1/office/brand/logo/file-id", ""},
		{http.MethodGet, "/api/v1/tenants/1/office/ai-seats", ""},
		{http.MethodPut, "/api/v1/tenants/1/office/ai-seats", `{"agent_ids":[]}`},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		if tc.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		foreign.ServeHTTP(w, req)
		assert.Equal(t, http.StatusForbidden, w.Code,
			"%s %s 跨租户必须被 PathTenantMatch 拦成 403，实际 %d: %s",
			tc.method, tc.path, w.Code, w.Body.String())
	}

	// 负对照：非法 :id → 400（不是 403，也不是静默放行）。
	// 用各路由实际注册的方法，否则 gin 先返回 404 就测不到守卫。
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPatch, "/api/v1/tenants/abc/kbs/kb-1/tier"},
		{http.MethodGet, "/api/v1/tenants/abc/settings/enterprise-agreement"},
		{http.MethodGet, "/api/v1/tenants/abc/sessions/s1/files"},
		{http.MethodGet, "/api/v1/tenants/abc/memories"},
		{http.MethodGet, "/api/v1/tenants/abc/external-identities"},
		{http.MethodGet, "/api/v1/tenants/abc/external-data-sources"},
		{http.MethodGet, "/api/v1/tenants/abc/marketing/config"},
		{http.MethodPost, "/api/v1/tenants/abc/knowledge-bases/kb-1/marketing/prompt/enhance"},
		{http.MethodGet, "/api/v1/tenants/abc/office/brand"},
		{http.MethodPut, "/api/v1/tenants/abc/office/brand"},
		{http.MethodPost, "/api/v1/tenants/abc/office/brand/logo"},
		{http.MethodGet, "/api/v1/tenants/abc/office/brand/logo/file-id"},
		{http.MethodGet, "/api/v1/tenants/abc/office/ai-seats"},
		{http.MethodPut, "/api/v1/tenants/abc/office/ai-seats"},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{"prompt":"p","tier":"department"}`))
		req.Header.Set("Content-Type", "application/json")
		foreign.ServeHTTP(w, req)
		assert.Equal(t, http.StatusBadRequest, w.Code,
			"%s %s 非法租户 id 必须 400，实际 %d: %s", tc.method, tc.path, w.Code, w.Body.String())
	}

	// 正对照：同租户路径不被守卫拦（守卫放行 → 落到 handler；handler 侧可能再
	// 判 403/404/500，但绝不会是守卫的 400/403 口径之外的「路径不匹配」）。
	own := newEngine(1, types.TenantRoleAdmin, "admin-1")
	wOwn := httptest.NewRecorder()
	own.ServeHTTP(wOwn, httptest.NewRequest(http.MethodGet,
		"/api/v1/tenants/1/settings/enterprise-agreement", nil))
	assert.NotEqual(t, http.StatusBadRequest, wOwn.Code, "同租户路径不能判非法 id")
	assert.NotContains(t, wOwn.Body.String(), "URL workspace does not match",
		"同租户路径不能被守卫判成跨租户")

	// 正对照（红线）：/document-workflows 刻意不挂守卫。租户 11 调租户 1 的
	// 路径不能被 PathTenantMatch 拦成「workspace 不匹配」——该 :id 表示总公司
	// 管理员的跨部门审批视角，越权由 service.ListForScope 收窄。
	wDocs := httptest.NewRecorder()
	foreign.ServeHTTP(wDocs, httptest.NewRequest(http.MethodGet,
		"/api/v1/tenants/1/document-workflows", nil))
	assert.NotContains(t, wDocs.Body.String(), "URL workspace does not match",
		"/document-workflows 严禁挂 PathTenantMatch（跨部门审批视角）")
	assert.NotEqual(t, http.StatusBadRequest, wDocs.Code,
		"/document-workflows 的 :id 可以是别的部门")
}
