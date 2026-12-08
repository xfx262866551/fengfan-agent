package router

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWorkflowWebhookRateLimitSharedAcrossReplicasViaRedis(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	buildReplica := func() *gin.Engine {
		r := gin.New()
		r.POST("/api/v1/workflows/:id/webhook", workflowWebhookRateLimitMiddlewareWithRedis(2, time.Minute, rdb), func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{"ok": true})
		})
		return r
	}

	podA := buildReplica()
	podB := buildReplica()

	send := func(r *gin.Engine) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/workflows/wf-1/webhook", nil)
		req.RemoteAddr = "203.0.113.10:12345"
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	// Hit 1 on Pod A and Hit 2 on Pod B exhaust the shared 2-req/min quota.
	assert.Equal(t, http.StatusOK, send(podA).Code)
	assert.Equal(t, http.StatusOK, send(podB).Code)

	// Hit 3 on Pod A must be rate-limited (429) because the budget is shared in Redis.
	w3 := send(podA)
	assert.Equal(t, http.StatusTooManyRequests, w3.Code)
	assert.NotEmpty(t, w3.Header().Get("Retry-After"))
}

func TestNewHealthOnlyRouterIsolatesBackgroundRoles(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	r := NewHealthOnlyRouter(nil, rdb, "worker")

	wHealth := httptest.NewRecorder()
	r.ServeHTTP(wHealth, httptest.NewRequest(http.MethodGet, "/health", nil))
	require.Equal(t, http.StatusOK, wHealth.Code)
	assert.Contains(t, wHealth.Body.String(), `"role":"worker"`)

	wReady := httptest.NewRecorder()
	r.ServeHTTP(wReady, httptest.NewRequest(http.MethodGet, "/health/ready", nil))
	require.Equal(t, http.StatusOK, wReady.Code)
	assert.Contains(t, wReady.Body.String(), `"redis":"ok"`)

	// User-facing API routes must not be mounted on worker/scheduler health router.
	wAPI := httptest.NewRecorder()
	r.ServeHTTP(wAPI, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil))
	assert.Equal(t, http.StatusNotFound, wAPI.Code)
}
