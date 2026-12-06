package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/mcpserver"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestStageB_HealthReadyAndMetricsRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	r := NewRouter(RouterParams{
		Config:             &config.Config{},
		SystemHandler:      &handler.SystemHandler{},
		MCPServer:          &mcpserver.Server{},
		MCPEndpointService: &stubMCPEndpointServiceForRoutes{},
		DB:                 db,
		RedisClient:        rdb,
	})

	// 1. Healthy DB + Redis -> /health/ready returns 200 OK
	wReady := httptest.NewRecorder()
	reqReady := httptest.NewRequest(http.MethodGet, "/health/ready", nil)
	r.ServeHTTP(wReady, reqReady)
	require.Equal(t, http.StatusOK, wReady.Code)
	var readyBody map[string]any
	require.NoError(t, json.Unmarshal(wReady.Body.Bytes(), &readyBody))
	assert.Equal(t, "ok", readyBody["status"])

	// 2. Metrics scrape from loopback -> 200 OK; from public IP -> 403 Forbidden
	wMetOK := httptest.NewRecorder()
	reqMetOK := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	reqMetOK.RemoteAddr = "127.0.0.1:50123"
	r.ServeHTTP(wMetOK, reqMetOK)
	require.Equal(t, http.StatusOK, wMetOK.Code)
	assert.Contains(t, wMetOK.Body.String(), "fengfan_http_requests_total")

	wMetPub := httptest.NewRecorder()
	reqMetPub := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	reqMetPub.RemoteAddr = "198.51.100.25:50123"
	r.ServeHTTP(wMetPub, reqMetPub)
	assert.Equal(t, http.StatusForbidden, wMetPub.Code)

	// 3. Stop Redis -> /health stays 200 (liveness), /health/ready drops to 503 (readiness)
	mr.Close()

	wLive := httptest.NewRecorder()
	r.ServeHTTP(wLive, httptest.NewRequest(http.MethodGet, "/health", nil))
	assert.Equal(t, http.StatusOK, wLive.Code)

	wDown := httptest.NewRecorder()
	r.ServeHTTP(wDown, httptest.NewRequest(http.MethodGet, "/health/ready", nil))
	assert.Equal(t, http.StatusServiceUnavailable, wDown.Code)
}
