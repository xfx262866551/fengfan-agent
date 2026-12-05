package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupBudgetHandlerTest(t *testing.T) (*BudgetQuotaHandler, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	ddls := []string{
		`CREATE TABLE IF NOT EXISTS tenants (id INTEGER PRIMARY KEY, parent_id INTEGER, name TEXT, description TEXT, status TEXT, retriever_engines TEXT, business TEXT, storage_quota INTEGER DEFAULT 0, storage_used INTEGER DEFAULT 0, context_config TEXT, web_search_config TEXT, parser_engine_config TEXT, credentials TEXT, storage_engine_config TEXT, default_storage_backend_id TEXT, chat_history_config TEXT, retrieval_config TEXT, memory_config TEXT, assistant_config TEXT, default_settings TEXT, api_principal_config TEXT, api_key TEXT, created_at DATETIME, updated_at DATETIME, deleted_at DATETIME)`,
		`CREATE TABLE IF NOT EXISTS tenant_members (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id TEXT NOT NULL, tenant_id INTEGER NOT NULL, role TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'active', invited_by TEXT, joined_at DATETIME, created_at DATETIME, updated_at DATETIME, deleted_at DATETIME)`,
		`CREATE TABLE IF NOT EXISTS budget_quotas (id TEXT PRIMARY KEY, root_tenant_id INTEGER NOT NULL, scope_type TEXT NOT NULL, scope_id TEXT NOT NULL, department_tenant_id INTEGER, monthly_token_limit INTEGER NOT NULL DEFAULT 0, monthly_cost_limit_micros INTEGER NOT NULL DEFAULT 0, warn_threshold_percent INTEGER NOT NULL DEFAULT 80, over_limit_action TEXT NOT NULL DEFAULT 'warn_only', downgrade_pool_id TEXT NOT NULL DEFAULT '', enabled INTEGER NOT NULL DEFAULT 1, created_by_user_id TEXT NOT NULL DEFAULT '', updated_by_user_id TEXT NOT NULL DEFAULT '', created_at DATETIME, updated_at DATETIME, deleted_at DATETIME)`,
		`CREATE TABLE IF NOT EXISTS budget_alert_events (id TEXT PRIMARY KEY, quota_id TEXT NOT NULL, root_tenant_id INTEGER NOT NULL, scope_type TEXT NOT NULL, scope_id TEXT NOT NULL, month_key TEXT NOT NULL, threshold INTEGER NOT NULL, used_tokens INTEGER NOT NULL DEFAULT 0, used_cost_micros INTEGER NOT NULL DEFAULT 0, limit_tokens INTEGER NOT NULL DEFAULT 0, limit_cost_micros INTEGER NOT NULL DEFAULT 0, notified_channels TEXT NOT NULL DEFAULT '', created_at DATETIME)`,
		`CREATE TABLE IF NOT EXISTS llm_usage (id TEXT PRIMARY KEY, tenant_id INTEGER NOT NULL, user_id TEXT, provider TEXT NOT NULL, model TEXT, input_tokens INTEGER DEFAULT 0, output_tokens INTEGER DEFAULT 0, cache_read_tokens INTEGER DEFAULT 0, cache_creation_tokens INTEGER DEFAULT 0, web_search_requests INTEGER DEFAULT 0, web_fetch_requests INTEGER DEFAULT 0, scene TEXT, session_id TEXT, request_id TEXT DEFAULT '', created_at DATETIME, model_id TEXT, model_type TEXT, pool_id TEXT, failover_from_model_id TEXT, agent_id TEXT, agent_name TEXT, tools_used TEXT, reasoning_effort TEXT, unit_count INTEGER DEFAULT 0, duration_ms INTEGER DEFAULT 0, estimated_cost_micros INTEGER DEFAULT 0)`,
		`INSERT INTO tenants (id, parent_id, name, status) VALUES (1, NULL, '总公司', 'active'), (11, 1, '研发部', 'active')`,
		`INSERT INTO tenant_members (user_id, tenant_id, role, status) VALUES ('admin', 1, 'owner', 'active'), ('lisi', 11, 'viewer', 'active')`,
	}
	for _, stmt := range ddls {
		require.NoError(t, db.Exec(stmt).Error)
	}

	repo := repository.NewBudgetQuotaRepository(db)
	tenantRepo := repository.NewTenantRepository(db)
	memberRepo := repository.NewTenantMemberRepository(db)
	memberSvc := service.NewTenantMemberService(memberRepo, nil, nil, nil)
	svc := service.NewBudgetQuotaService(repo, tenantRepo, memberSvc, nil, nil, nil, nil)
	t.Cleanup(func() { _ = svc.Close() })
	return NewBudgetQuotaHandler(svc), db
}

func TestBudgetQuotaHandlerEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, _ := setupBudgetHandlerTest(t)

	newRouter := func(caller types.Caller) *gin.Engine {
		r := gin.New()
		r.Use(func(c *gin.Context) {
			ctx := types.WithCaller(c.Request.Context(), caller)
			c.Request = c.Request.WithContext(ctx)
			c.Next()
		})
		g := r.Group("/api/v1/tenants/:id/budget-quotas")
		g.GET("/my", h.GetMyStatus)
		g.GET("/downgrade-pools", h.ListDowngradePools)
		g.GET("", h.List)
		g.POST("", h.Create)
		g.PUT("/:quota_id", h.Update)
		g.DELETE("/:quota_id", h.Delete)
		return r
	}

	empRouter := newRouter(types.Caller{TenantID: 11, UserID: "lisi"})
	w := httptest.NewRecorder()
	empRouter.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/tenants/11/budget-quotas/my", nil))
	require.Equal(t, http.StatusOK, w.Code)

	w = httptest.NewRecorder()
	empRouter.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/tenants/11/budget-quotas", bytes.NewBufferString(`{"scope_type":"company","monthly_token_limit":1000,"over_limit_action":"block"}`)))
	require.Equal(t, http.StatusForbidden, w.Code)

	adminRouter := newRouter(types.Caller{TenantID: 1, UserID: "admin"})
	w = httptest.NewRecorder()
	adminRouter.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/tenants/1/budget-quotas", bytes.NewBufferString(`{"scope_type":"company","monthly_token_limit":50000,"over_limit_action":"warn_only"}`)))
	require.Equal(t, http.StatusCreated, w.Code)

	var created struct {
		Success bool              `json:"success"`
		Data    types.BudgetQuota `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))
	require.NotEmpty(t, created.Data.ID)

	w = httptest.NewRecorder()
	adminRouter.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/v1/tenants/1/budget-quotas/"+created.Data.ID, bytes.NewBufferString(`{"monthly_token_limit":60000}`)))
	require.Equal(t, http.StatusOK, w.Code)

	w = httptest.NewRecorder()
	adminRouter.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/api/v1/tenants/1/budget-quotas/"+created.Data.ID, nil))
	require.Equal(t, http.StatusOK, w.Code)
}
