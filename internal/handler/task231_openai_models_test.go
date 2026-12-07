package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/models"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubListModelsAgentSvc struct {
	stubOpenAICustomAgentSvc
	list []*types.CustomAgent
}

func (s *stubListModelsAgentSvc) ListAgents(_ context.Context) ([]*types.CustomAgent, error) {
	return s.list, nil
}

// TestTask231OpenAIListModelsAndImageGenType covers PROD-P2-01 (GET /v1/models)
// and the imagegen / image_gen model_type parser fix.
func TestTask231OpenAIListModelsAndImageGenType(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// Bonus live-log fix: frontend imageGen / imagegen / image_gen must map to ModelTypeImageGen.
	for _, raw := range []string{"imagegen", "imageGen", "image_gen", "IMAGE_GEN", "ImageGen"} {
		parsed, ok := models.ParseModelType(raw)
		assert.True(t, ok, "ParseModelType(%q) should succeed", raw)
		assert.Equal(t, types.ModelTypeImageGen, parsed)
	}

	db := openAPIUsageTestDB(t)
	usageRepo := repository.NewAPIKeyUsageRepository(db)

	tid10 := uint64(10)
	scopedKey := &types.TenantAPIKey{
		ID:           70,
		TenantID:     &tid10,
		ScopeType:    types.APIKeyScopeTenant,
		Name:         "scoped-models-key",
		FullAccess:   false,
		Capabilities: types.StringArray{string(types.APIKeyCapabilityReadAgents)},
		AgentIDs:     types.StringArray{"ag-allowed"},
	}
	fullKey := &types.TenantAPIKey{
		ID:         71,
		TenantID:   &tid10,
		ScopeType:  types.APIKeyScopeTenant,
		Name:       "full-models-key",
		FullAccess: true,
	}
	apiKeySvc := &stubOpenAIAPIKeySvc{
		keysByToken: map[string]*types.TenantAPIKey{
			"sk-scoped-models": scopedKey,
			"sk-full-models":   fullKey,
		},
		keysByTen: map[uint64][]*types.TenantAPIKey{10: {scopedKey, fullKey}},
	}
	now := time.Unix(1733000000, 0).UTC()
	agentSvc := &stubListModelsAgentSvc{
		list: []*types.CustomAgent{
			{ID: "ag-allowed", TenantID: 10, Name: "法务助手", Description: "合同审核", CreatedAt: now},
			{ID: "ag-other", TenantID: 10, Name: "财务助手", Description: "报销审核", CreatedAt: now},
		},
	}

	h := NewOpenAIChatHandler(&stubOpenAISessionSvc{}, usageRepo, apiKeySvc, agentSvc)
	authz := middleware.NewAPIKeyRouteAuthorizer()
	authz.Register(http.MethodGet, "/v1/models",
		middleware.APIKeyRoutePolicy{}.
			WithCapability(types.APIKeyCapabilityChat).
			WithCapability(types.APIKeyCapabilityReadAgents),
	)

	r := gin.New()
	r.Use(middleware.Auth(&stubOpenAITenantSvc{}, &stubOpenAIUserSvc{}, nil, apiKeySvc, nil, nil))
	v1 := r.Group("/v1")
	v1.Use(authz.Middleware())
	v1.GET("/models", h.ListModels)

	// 1. Unauthenticated request is rejected with 401.
	wUnauth := httptest.NewRecorder()
	r.ServeHTTP(wUnauth, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	assert.Equal(t, http.StatusUnauthorized, wUnauth.Code)

	// 2. Scoped API key sees only its allowed agent_ids in standard OpenAI list format.
	reqScoped := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	reqScoped.Header.Set("Authorization", "Bearer sk-scoped-models")
	wScoped := httptest.NewRecorder()
	r.ServeHTTP(wScoped, reqScoped)
	require.Equal(t, http.StatusOK, wScoped.Code, wScoped.Body.String())

	var scopedResp struct {
		Object string `json:"object"`
		Data   []struct {
			ID      string `json:"id"`
			Object  string `json:"object"`
			Created int64  `json:"created"`
			OwnedBy string `json:"owned_by"`
			Name    string `json:"name"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(wScoped.Body.Bytes(), &scopedResp))
	assert.Equal(t, "list", scopedResp.Object)
	require.Len(t, scopedResp.Data, 1)
	assert.Equal(t, "agent-ag-allowed", scopedResp.Data[0].ID)
	assert.Equal(t, "model", scopedResp.Data[0].Object)
	assert.Equal(t, "fengfan", scopedResp.Data[0].OwnedBy)
	assert.Equal(t, "法务助手", scopedResp.Data[0].Name)
	assert.Equal(t, now.Unix(), scopedResp.Data[0].Created)

	// 3. Full-access API key sees all visible tenant agents.
	reqFull := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	reqFull.Header.Set("Authorization", "Bearer sk-full-models")
	wFull := httptest.NewRecorder()
	r.ServeHTTP(wFull, reqFull)
	require.Equal(t, http.StatusOK, wFull.Code, wFull.Body.String())

	var fullResp struct {
		Object string `json:"object"`
		Data   []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(wFull.Body.Bytes(), &fullResp))
	require.Len(t, fullResp.Data, 2)
}
