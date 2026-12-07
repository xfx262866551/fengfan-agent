package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type stubMCPServiceForCreate struct {
	interfaces.MCPServiceService
	created int
}

func (s *stubMCPServiceForCreate) CreateMCPService(_ context.Context, _ *types.MCPService) error {
	s.created++
	return nil
}

func TestCreateMCPService_ValidatesGovernanceConfig(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stubSvc := &stubMCPServiceForCreate{}
	h := &MCPServiceHandler{mcpServiceService: stubSvc}

	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		c.Set(types.TenantIDContextKey.String(), uint64(10))
		c.Next()
	})
	r.POST("/api/v1/mcp-services", h.CreateMCPService)

	// 1. Invalid min_role -> 400 Bad Request
	badRoleBody := `{"name":"bad-mcp","transport_type":"sse","governance_config":{"min_role":"super_root"}}`
	w1 := httptest.NewRecorder()
	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/mcp-services", strings.NewReader(badRoleBody))
	req1.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w1, req1)
	assert.Equal(t, http.StatusBadRequest, w1.Code)
	assert.Equal(t, 0, stubSvc.created)

	// 2. Negative max_rpm -> 400 Bad Request
	badRPMBody := `{"name":"bad-rpm","transport_type":"sse","governance_config":{"max_rpm":-5}}`
	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/mcp-services", strings.NewReader(badRPMBody))
	req2.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w2, req2)
	assert.Equal(t, http.StatusBadRequest, w2.Code)
	assert.Equal(t, 0, stubSvc.created)

	// 3. Valid governance_config -> 200 OK
	goodBody := `{"name":"good-mcp","transport_type":"sse","governance_config":{"min_role":"admin","max_rpm":60}}`
	w3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodPost, "/api/v1/mcp-services", strings.NewReader(goodBody))
	req3.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w3, req3)
	assert.Equal(t, http.StatusOK, w3.Code)
	assert.Equal(t, 1, stubSvc.created)
}

type slowStreamingOpenAISvc struct {
	delay time.Duration
}

func (s slowStreamingOpenAISvc) ExecuteChat(
	_ context.Context,
	_ uint64,
	_ string,
	_ []types.OpenAIChatMessage,
	onDelta func(delta string),
) (*types.OpenAIChatResult, error) {
	time.Sleep(s.delay)
	if onDelta != nil {
		onDelta("深度思考后的最终答案")
	}
	return &types.OpenAIChatResult{
		Content:      "深度思考后的最终答案",
		FinishReason: "stop",
		InputTokens:  10,
		OutputTokens: 8,
		TotalTokens:  18,
	}, nil
}

func TestOpenAICompat_StreamingSSEKeepalivePingNoRace(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevInterval := openAISSEKeepaliveInterval
	openAISSEKeepaliveInterval = 15 * time.Millisecond
	t.Cleanup(func() { openAISSEKeepaliveInterval = prevInterval })

	h := NewOpenAIChatHandler(slowStreamingOpenAISvc{delay: 55 * time.Millisecond}, nil, nil, nil)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		ctx := types.WithCaller(c.Request.Context(), types.Caller{
			UserID:   "u-1",
			TenantID: 10,
			Role:     types.TenantRoleContributor,
		})
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	r.POST("/v1/chat/completions", h.ChatCompletions)

	body := `{"model":"agent-demo","stream":true,"messages":[{"role":"user","content":"请长思考"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	out := w.Body.String()
	assert.Contains(t, out, ": ping\n\n", "long-thinking SSE stream must emit ': ping' keepalive comments")
	assert.Contains(t, out, "深度思考后的最终答案")
	assert.Contains(t, out, "data: [DONE]")
}

type passThroughDefaultSettingSvc struct {
	interfaces.SystemSettingService
}

func (passThroughDefaultSettingSvc) GetBool(_ context.Context, _, _, def bool) bool { return def }

func TestEvalHandler_DefaultEnabledAndTriggerRunConcurrentNoRace(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&types.EvalRun{}, &types.EvalCaseRecord{}))

	tmpDir := t.TempDir()
	goldenFile := filepath.Join(tmpDir, "golden.yaml")
	require.NoError(t, os.WriteFile(goldenFile, []byte("cases: []\n"), 0o600))

	evalSvc := service.NewEvalService(repository.NewEvalRunRepository(db))
	orgSvc := &stubEvalOrgSvc{companyAdmins: map[string]bool{"u-admin": true}}

	// Note: passThroughDefaultSettingSvc returns the caller-supplied `def` parameter,
	// verifying EvalHandler.enabled passes `true` by default when unset!
	settingSvc := &stubEvalSettingSvc{enabled: true}
	h := NewEvalHandler(evalSvc, settingSvc, orgSvc, db)
	assert.True(t, (&EvalHandler{
		settingSvc: defaultCheckingSettingSvc{},
	}).enabled(context.Background()), "EvalHandler.enabled must pass def=true when unset")

	h.GoldenPath = goldenFile
	h.PrepareCases = func(context.Context, uint64, string) ([]service.EvalCase, error) {
		return []service.EvalCase{{Question: "Q1", ExpectNoAnswer: true}}, nil
	}
	h.RunnerFactory = func(context.Context, uint64) (*service.EvalRunner, error) {
		return &service.EvalRunner{}, nil
	}

	r := gin.New()
	r.Use(func(c *gin.Context) {
		ctx := types.WithCaller(c.Request.Context(), types.Caller{
			TenantID: 1,
			UserID:   "u-admin",
			Role:     types.TenantRoleOwner,
		})
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	r.POST("/api/v1/eval/runs", h.TriggerRun)

	// Fire 8 concurrent TriggerRun requests under -race to verify zero unsynchronized writes on evalSvc.RunnerFactory.
	var wg sync.WaitGroup
	codes := make([]int, 8)
	for i := 0; i < 8; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			payload, _ := json.Marshal(map[string]string{})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/eval/runs", bytes.NewReader(payload))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			codes[i] = w.Code
		}()
	}
	wg.Wait()

	acceptedCount := 0
	for _, code := range codes {
		assert.Contains(t, []int{http.StatusAccepted, http.StatusConflict}, code)
		if code == http.StatusAccepted {
			acceptedCount++
		}
	}
	assert.GreaterOrEqual(t, acceptedCount, 1)
}

type defaultCheckingSettingSvc struct {
	interfaces.SystemSettingService
}

func (defaultCheckingSettingSvc) GetBool(_ context.Context, _, _ string, def bool) bool {
	return def
}
