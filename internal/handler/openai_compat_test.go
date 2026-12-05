package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type stubOpenAISessionSvc struct{}

func (s *stubOpenAISessionSvc) ExecuteChat(
	_ context.Context, _ uint64, agentID string, messages []types.OpenAIChatMessage, onDelta func(string),
) (*types.OpenAIChatResult, error) {
	if agentID == "missing-agent" {
		return nil, service.ErrOpenAIAgentNotFound
	}
	reply := "Reply from " + agentID + ": " + messages[len(messages)-1].Content
	if onDelta != nil {
		onDelta("Reply from " + agentID + ": ")
		onDelta(messages[len(messages)-1].Content)
	}
	return &types.OpenAIChatResult{
		Content:      reply,
		InputTokens:  15,
		OutputTokens: 25,
		TotalTokens:  40,
		AgentName:    "测试助手",
	}, nil
}

type stubOpenAIAPIKeySvc struct {
	interfaces.TenantAPIKeyService
	keysByToken map[string]*types.TenantAPIKey
	keysByTen   map[uint64][]*types.TenantAPIKey
}

func (s *stubOpenAIAPIKeySvc) AuthenticateAPIKey(_ context.Context, token string) (*types.TenantAPIKey, error) {
	if k, ok := s.keysByToken[token]; ok {
		return k, nil
	}
	return nil, repository.ErrTenantAPIKeyNotFound
}

func (s *stubOpenAIAPIKeySvc) ListAPIKeys(_ context.Context, tenantID uint64) ([]*types.TenantAPIKey, error) {
	return s.keysByTen[tenantID], nil
}

type stubOpenAITenantSvc struct {
	interfaces.TenantService
}

func (s *stubOpenAITenantSvc) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	return &types.Tenant{ID: id, Name: "TestTenant"}, nil
}

type stubOpenAIUserSvc struct {
	interfaces.UserService
}

func (s *stubOpenAIUserSvc) GetUserByTenantID(_ context.Context, tenantID uint64) (*types.User, error) {
	return &types.User{ID: "u-api", TenantID: tenantID, IsActive: true}, nil
}

type stubOpenAICustomAgentSvc struct {
	interfaces.CustomAgentService
	agents map[uint64]map[string]*types.CustomAgent
}

func (s *stubOpenAICustomAgentSvc) GetAgentByID(ctx context.Context, id string) (*types.CustomAgent, error) {
	tid, _ := types.TenantIDFromContext(ctx)
	if m, ok := s.agents[tid]; ok {
		if ag, found := m[id]; found {
			return ag, nil
		}
	}
	return nil, service.ErrOpenAIAgentNotFound
}

func openAPIUsageTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared&_busy_timeout=5000"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.Exec(`
		CREATE TABLE IF NOT EXISTS api_key_usage_records (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			api_key_id INTEGER NOT NULL,
			tenant_id INTEGER NOT NULL,
			agent_id VARCHAR(128) NOT NULL DEFAULT '',
			session_id VARCHAR(64) NOT NULL DEFAULT '',
			request_id VARCHAR(64) NOT NULL DEFAULT '',
			input_tokens INTEGER NOT NULL DEFAULT 0,
			output_tokens INTEGER NOT NULL DEFAULT 0,
			total_tokens INTEGER NOT NULL DEFAULT 0,
			is_estimated INTEGER NOT NULL DEFAULT 0,
			duration_ms INTEGER NOT NULL DEFAULT 0,
			status VARCHAR(16) NOT NULL DEFAULT 'ok',
			error_message TEXT DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
	`).Error)
	return db
}

func TestOpenAIChatHandler_BearerAPIKey_Stream_Scope_Usage_RateLimit_Reference(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openAPIUsageTestDB(t)
	usageRepo := repository.NewAPIKeyUsageRepository(db)

	tid10 := uint64(10)
	scopedKey := &types.TenantAPIKey{
		ID:           7,
		TenantID:     &tid10,
		ScopeType:    types.APIKeyScopeTenant,
		Name:         "scoped-agent-key",
		FullAccess:   false,
		Capabilities: types.StringArray{string(types.APIKeyCapabilityChat)},
		AgentIDs:     types.StringArray{"ag-allowed"},
	}
	apiKeySvc := &stubOpenAIAPIKeySvc{
		keysByToken: map[string]*types.TenantAPIKey{"sk-test-token-123": scopedKey},
		keysByTen:   map[uint64][]*types.TenantAPIKey{10: {scopedKey}},
	}
	agentSvc := &stubOpenAICustomAgentSvc{
		agents: map[uint64]map[string]*types.CustomAgent{
			10: {
				"ag-allowed": {
					ID: "ag-allowed", Name: "对外客服助手", TenantID: 10,
					Config: types.CustomAgentConfig{AgentMode: "smart-reasoning"},
				},
			},
		},
	}

	h := NewOpenAIChatHandler(&stubOpenAISessionSvc{}, usageRepo, apiKeySvc, agentSvc)

	r := gin.New()
	r.Use(middleware.AuthWithRevocation(
		&stubOpenAITenantSvc{}, &stubOpenAIUserSvc{}, nil, apiKeySvc, nil, nil, nil,
	))

	authz := middleware.NewAPIKeyRouteAuthorizer()
	authz.Register(http.MethodPost, "/v1/chat/completions",
		middleware.APIKeyRoutePolicy{RequireFullAccess: true}.WithCapability(types.APIKeyCapabilityChat))

	v1 := r.Group("/v1")
	v1.Use(authz.Middleware())
	v1.POST("/chat/completions", h.ChatCompletions)

	// Authenticated tenant & agent management endpoints for usage + api-reference tests
	r.GET("/api/v1/tenants/:id/api-keys/:key_id/usage", h.UsageSummary)
	r.GET("/api/v1/tenants/:id/api-usage/summary", h.TenantUsageSummary)
	r.GET("/api/v1/agents/:id/api-reference", h.AgentAPIReference)

	// 1. Authorization: Bearer sk-... with allowed agent (stream=false) -> 200 OK
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions",
		bytes.NewBufferString(`{"model":"agent-ag-allowed","messages":[{"role":"user","content":"你好"}],"stream":false}`))
	req.Header.Set("Authorization", "Bearer sk-test-token-123")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	var nonStreamResp map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &nonStreamResp))
	require.Equal(t, "chat.completion", nonStreamResp["object"])
	choices := nonStreamResp["choices"].([]any)
	msg := choices[0].(map[string]any)["message"].(map[string]any)
	require.Equal(t, "Reply from ag-allowed: 你好", msg["content"])

	// 2. stream=true -> OpenAI SSE chunks + data: [DONE]
	reqStream := httptest.NewRequest(http.MethodPost, "/v1/chat/completions",
		bytes.NewBufferString(`{"model":"agent-ag-allowed","messages":[{"role":"user","content":"流式测试"}],"stream":true}`))
	reqStream.Header.Set("Authorization", "Bearer sk-test-token-123")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, reqStream)
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Header().Get("Content-Type"), "text/event-stream")
	bodyStr := w.Body.String()
	require.Contains(t, bodyStr, `"object":"chat.completion.chunk"`)
	require.Contains(t, bodyStr, `"content":"流式测试"`)
	require.Contains(t, bodyStr, "data: [DONE]")

	// 3. Disallowed agent_id -> 403 permission_error
	reqForbid := httptest.NewRequest(http.MethodPost, "/v1/chat/completions",
		bytes.NewBufferString(`{"model":"agent-other-secret","messages":[{"role":"user","content":"hi"}]}`))
	reqForbid.Header.Set("Authorization", "Bearer sk-test-token-123")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, reqForbid)
	require.Equal(t, http.StatusForbidden, w.Code)
	require.Contains(t, w.Body.String(), "permission_error")

	// Wait briefly for async usage goroutines to flush into SQLite
	require.Eventually(t, func() bool {
		sum, err := usageRepo.SummaryByKey(context.Background(), 10, 7, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
		return err == nil && sum.TotalCalls >= 2
	}, 2*time.Second, 20*time.Millisecond)

	// 4. Usage summary for tenant 10 succeeds, cross-tenant (tenant 20) gets 404!
	reqUsage := httptest.NewRequest(http.MethodGet, "/api/v1/tenants/10/api-keys/7/usage", nil)
	reqUsage.Header.Set("Authorization", "Bearer sk-test-token-123")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, reqUsage)
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"total_tokens":80`)

	reqCrossUsage := httptest.NewRequest(http.MethodGet, "/api/v1/tenants/20/api-keys/7/usage", nil)
	reqCrossUsage.Header.Set("Authorization", "Bearer sk-test-token-123")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, reqCrossUsage)
	require.Equal(t, http.StatusNotFound, w.Code)

	reqSummary := httptest.NewRequest(http.MethodGet, "/api/v1/tenants/10/api-usage/summary", nil)
	reqSummary.Header.Set("Authorization", "Bearer sk-test-token-123")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, reqSummary)
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"api_key_id":7`)

	// 5. Agent API reference endpoint (S3-A8)
	reqRef := httptest.NewRequest(http.MethodGet, "/api/v1/agents/ag-allowed/api-reference", nil)
	reqRef.Header.Set("Authorization", "Bearer sk-test-token-123")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, reqRef)
	require.Equal(t, http.StatusOK, w.Code)
	require.True(t, strings.Contains(w.Body.String(), `"model":"agent-ag-allowed"`))
	require.True(t, strings.Contains(w.Body.String(), "from openai import OpenAI"))

	// 6. Rate limiter 429 + Retry-After verification (S3-A7)
	t.Setenv("OPENAI_API_RATE_LIMIT_MAX", "2")
	rlRouter := gin.New()
	rlRouter.Use(func(c *gin.Context) {
		ctx := types.WithTenantAPIKeyScope(c.Request.Context(), types.TenantAPIKeyScope{KeyID: 9999})
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	rlRouter.POST("/rl", middleware.OpenAIChatRateLimit(), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})
	for i := 0; i < 2; i++ {
		rw := httptest.NewRecorder()
		rlRouter.ServeHTTP(rw, httptest.NewRequest(http.MethodPost, "/rl", nil))
		require.Equal(t, http.StatusOK, rw.Code)
	}
	rw3 := httptest.NewRecorder()
	rlRouter.ServeHTTP(rw3, httptest.NewRequest(http.MethodPost, "/rl", nil))
	require.NotEmpty(t, rw3.Header().Get("Retry-After"))
}
