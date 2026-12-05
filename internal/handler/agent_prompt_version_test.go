package handler

import (
	"bytes"
	"context"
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

func setupPromptVersionHandlerRouter(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared&_busy_timeout=5000"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)

	require.NoError(t, db.Exec(`
		CREATE TABLE custom_agents (
			id VARCHAR(36) NOT NULL,
			name VARCHAR(255) NOT NULL,
			description TEXT,
			avatar VARCHAR(64),
			is_builtin INTEGER DEFAULT 0,
			tenant_id INTEGER NOT NULL,
			created_by VARCHAR(36),
			visibility VARCHAR(32) NOT NULL DEFAULT 'department',
			office_seat_enabled INTEGER NOT NULL DEFAULT 0,
			active_prompt_version INTEGER NULL,
			ab_test_config TEXT NULL,
			config TEXT NOT NULL DEFAULT '{}',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			deleted_at DATETIME NULL,
			PRIMARY KEY (id, tenant_id)
		);
		CREATE TABLE agent_prompt_versions (
			id VARCHAR(36) PRIMARY KEY,
			agent_id VARCHAR(36) NOT NULL,
			tenant_id INTEGER NOT NULL,
			version_number INTEGER NOT NULL,
			content TEXT NOT NULL,
			description VARCHAR(500) DEFAULT '',
			created_by VARCHAR(36) NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE (agent_id, version_number)
		);
		INSERT INTO custom_agents (id, name, tenant_id, created_by, visibility)
		VALUES ('ag-100', '客服助手', 10, 'u1', 'department');
	`).Error)

	repo := repository.NewAgentPromptVersionRepository(db)
	store := service.NewDBAgentPromptStore(db)
	svc := service.NewAgentPromptVersionService(repo, store)
	h := NewAgentPromptVersionHandler(svc)

	r := gin.New()
	auth := r.Group("/api/v1/agents", func(c *gin.Context) {
		tid := uint64(10)
		if c.GetHeader("X-Test-Tenant") == "20" {
			tid = 20
		}
		ctx := types.WithCaller(c.Request.Context(), types.Caller{
			TenantID: tid, UserID: "u1", Role: types.TenantRoleAdmin,
		})
		ctx = context.WithValue(ctx, types.TenantIDContextKey, tid)
		ctx = context.WithValue(ctx, types.UserIDContextKey, "u1")
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	auth.GET("/:id/prompt-versions", h.ListVersions)
	auth.POST("/:id/prompt-versions", h.CreateVersion)
	auth.GET("/:id/prompt-versions/:version", h.GetVersion)
	auth.PUT("/:id/active-prompt-version", h.SetActiveVersion)
	auth.GET("/:id/ab-test", h.GetABTest)
	auth.PUT("/:id/ab-test", h.SetABTest)
	return r, db
}

func TestAgentPromptVersionHandler_CRUDAndCrossTenantDenied(t *testing.T) {
	r, _ := setupPromptVersionHandlerRouter(t)

	// 1. Create v1 & v2 in tenant 10
	for i, body := range []string{
		`{"content":"Prompt v1","description":"first"}`,
		`{"content":"Prompt v2","description":"second"}`,
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/agents/ag-100/prompt-versions", bytes.NewBufferString(body)))
		require.Equal(t, http.StatusCreated, w.Code)
		var resp struct {
			Data types.AgentPromptVersion `json:"data"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		require.Equal(t, i+1, resp.Data.VersionNumber)
	}

	// 2. Cross-tenant (tenant 20) gets 404 on list/create/active/ab-test
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/agents/ag-100/prompt-versions", ""},
		{http.MethodPost, "/api/v1/agents/ag-100/prompt-versions", `{"content":"evil"}`},
		{http.MethodPut, "/api/v1/agents/ag-100/active-prompt-version", `{"version":1}`},
		{http.MethodPut, "/api/v1/agents/ag-100/ab-test", `{"control":1,"variant":2,"split":0.5}`},
	} {
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
		req.Header.Set("X-Test-Tenant", "20")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusNotFound, w.Code, "expected 404 for cross-tenant %s %s", tc.method, tc.path)
	}

	// 3. Set active version & AB test in tenant 10
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/v1/agents/ag-100/active-prompt-version", bytes.NewBufferString(`{"version":2}`)))
	require.Equal(t, http.StatusOK, w.Code)

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/v1/agents/ag-100/ab-test", bytes.NewBufferString(`{"control":1,"variant":2,"split":0.3}`)))
	require.Equal(t, http.StatusOK, w.Code)

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/agents/ag-100/ab-test", nil))
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"split":0.3`)
}
