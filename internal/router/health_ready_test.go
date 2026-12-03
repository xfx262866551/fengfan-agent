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

func TestHealthReadyAndMultipartLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mr := miniredis.RunT(t)
	mrAddr := mr.Addr()
	rdb := redis.NewClient(&redis.Options{Addr: mrAddr})
	t.Cleanup(func() { _ = rdb.Close() })

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)

	engine := NewRouter(RouterParams{
		Config:             &config.Config{},
		SystemHandler:      &handler.SystemHandler{},
		MCPServer:          &mcpserver.Server{},
		MCPEndpointService: &stubMCPEndpointServiceForRoutes{},
		DB:                 db,
		RedisClient:        rdb,
	})
	assert.Equal(t, int64(10<<20), engine.MaxMultipartMemory)

	// Both DB and Redis healthy -> 200 ok.
	req := httptest.NewRequest(http.MethodGet, "/health/ready", nil)
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)

	var body struct {
		Status string            `json:"status"`
		Checks map[string]string `json:"checks"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "ok", body.Status)
	assert.Equal(t, "ok", body.Checks["db"])
	assert.Equal(t, "ok", body.Checks["redis"])

	// Stop Redis -> 503 unavailable, sanitized ("error", no raw addr/err leaked).
	mr.Close()
	req2 := httptest.NewRequest(http.MethodGet, "/health/ready", nil)
	rec2 := httptest.NewRecorder()
	engine.ServeHTTP(rec2, req2)
	assert.Equal(t, http.StatusServiceUnavailable, rec2.Code)
	raw := rec2.Body.String()
	assert.NotContains(t, raw, mrAddr, "public /health/ready must not leak backend address or raw error")

	var body2 struct {
		Status string            `json:"status"`
		Checks map[string]string `json:"checks"`
	}
	require.NoError(t, json.Unmarshal(rec2.Body.Bytes(), &body2))
	assert.Equal(t, "unavailable", body2.Status)
	assert.Equal(t, "ok", body2.Checks["db"])
	assert.Equal(t, "error", body2.Checks["redis"])
}
