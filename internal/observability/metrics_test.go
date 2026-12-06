package observability

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStageBMetricsCollectorLowCardinalityAndAuthGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	col := NewCollector()
	col.RecordLLMCall(120, 45, false)
	col.IncWorkflowRuns()

	r := gin.New()
	r.Use(col.Middleware())
	r.GET("/api/v1/tenants/:id/items", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	r.GET("/metrics", col.Handler())

	// Hit parameterized route with two distinct IDs; label must collapse to /api/v1/tenants/:id/items
	for _, path := range []string{"/api/v1/tenants/101/items", "/api/v1/tenants/999/items"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code)
	}
	// Arbitrary non-standard HTTP method must collapse to "OTHER" (Audit P1-6 cardinality defense)
	wJunk := httptest.NewRecorder()
	reqJunk := httptest.NewRequest("JUNK_RANDOM_999", "/not-found", nil)
	r.ServeHTTP(wJunk, reqJunk)

	// 1. Public IP without token -> 403 Forbidden
	wPub := httptest.NewRecorder()
	reqPub := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	reqPub.RemoteAddr = "203.0.113.42:54321"
	r.ServeHTTP(wPub, reqPub)
	assert.Equal(t, http.StatusForbidden, wPub.Code)

	// 2. Loopback request via reverse proxy carrying public X-Forwarded-For -> 403 Forbidden
	wProxied := httptest.NewRecorder()
	reqProxied := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	reqProxied.RemoteAddr = "127.0.0.1:44320"
	reqProxied.Header.Set("X-Forwarded-For", "198.51.100.77")
	r.ServeHTTP(wProxied, reqProxied)
	assert.Equal(t, http.StatusForbidden, wProxied.Code)

	// 3. Direct internal K8s Pod scrape (10.244.1.9) -> 200 OK with Prometheus 0.0.4 metrics
	wPod := httptest.NewRecorder()
	reqPod := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	reqPod.RemoteAddr = "10.244.1.9:38192"
	r.ServeHTTP(wPod, reqPod)
	require.Equal(t, http.StatusOK, wPod.Code)
	body := wPod.Body.String()
	assert.Contains(t, body, `fengfan_http_requests_total{method="GET",route="/api/v1/tenants/:id/items",status="2xx"} 2`)
	assert.Contains(t, body, `fengfan_http_requests_total{method="OTHER",route="unmatched",status="4xx"} 1`)
	assert.NotContains(t, body, "JUNK_RANDOM_999")
	assert.NotContains(t, body, "101")
	assert.NotContains(t, body, "999")
	assert.Contains(t, body, `fengfan_llm_tokens_total{direction="input"} 120`)
	assert.Contains(t, body, `fengfan_workflow_runs_total 1`)

	// 4. METRICS_BEARER_TOKEN allows authenticated scrape even from external IP
	t.Setenv("METRICS_BEARER_TOKEN", "prom-secret-tok")
	wTok := httptest.NewRecorder()
	reqTok := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	reqTok.RemoteAddr = "203.0.113.42:54321"
	reqTok.Header.Set("Authorization", "Bearer prom-secret-tok")
	r.ServeHTTP(wTok, reqTok)
	assert.Equal(t, http.StatusOK, wTok.Code)
}

func TestStageBLoggerJSONFormatOutput(t *testing.T) {
	t.Setenv("WEKNORA_LOG_FORMAT", "json")
	defer func() {
		t.Setenv("WEKNORA_LOG_FORMAT", "")
		logger.ConfigureFromEnv()
	}()
	logger.ConfigureFromEnv()

	var buf bytes.Buffer
	logger.SetOutput(&buf)
	defer logger.ConfigureFromEnv()

	logger.GetLogger(nil).WithField("request_id", "req-stageb-1").Info("structured log ok")

	var parsed map[string]any
	require.NoError(t, json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &parsed))
	assert.Equal(t, "info", parsed["level"])
	assert.Equal(t, "structured log ok", parsed["message"])
	assert.Equal(t, "req-stageb-1", parsed["request_id"])
	assert.NotEmpty(t, parsed["timestamp"])
}
