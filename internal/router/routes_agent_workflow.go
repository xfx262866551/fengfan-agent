package router

import (
	"fmt"
	"math"
	"net/http"
	"time"

	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/ratelimit"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

// RegisterAgentWorkflowPublicRoutes registers the secret-authenticated webhook trigger
// endpoint BEFORE the global JWT/API-key auth middleware, guarded by per-IP+workflow sliding-window rate limiting.
func RegisterAgentWorkflowPublicRoutes(r *gin.Engine, h *handler.AgentWorkflowHandler) {
	RegisterAgentWorkflowPublicRoutesWithRedis(r, h, nil)
}

// RegisterAgentWorkflowPublicRoutesWithRedis wires the public webhook route with a
// Redis-backed cluster-wide sliding-window rate limiter (falling back to bounded
// local memory when rdb is nil, e.g. Lite mode or unit tests).
func RegisterAgentWorkflowPublicRoutesWithRedis(r *gin.Engine, h *handler.AgentWorkflowHandler, rdb *redis.Client) {
	if h == nil {
		return
	}
	r.POST("/api/v1/workflows/:id/webhook", workflowWebhookRateLimitMiddlewareWithRedis(60, time.Minute, rdb), h.TriggerWebhook)
}

func workflowWebhookRateLimitMiddleware(maxPerWindow int, window time.Duration) gin.HandlerFunc {
	return workflowWebhookRateLimitMiddlewareWithRedis(maxPerWindow, window, nil)
}

func workflowWebhookRateLimitMiddlewareWithRedis(maxPerWindow int, window time.Duration, rdb *redis.Client) gin.HandlerFunc {
	limiter := ratelimit.New(rdb, "weknora:workflow:webhook_rl:", window, "")
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		ipKey := "ip|" + c.ClientIP()
		wfKey := ipKey + "|" + c.Param("id")

		if ok, retryAfter := limiter.AllowWithRetry(ctx, ipKey, maxPerWindow*3); !ok {
			abortWebhookRateLimited(c, retryAfter)
			return
		}
		if ok, retryAfter := limiter.AllowWithRetry(ctx, wfKey, maxPerWindow); !ok {
			abortWebhookRateLimited(c, retryAfter)
			return
		}
		c.Next()
	}
}

func abortWebhookRateLimited(c *gin.Context, retryAfter time.Duration) {
	secs := int(math.Ceil(retryAfter.Seconds()))
	if secs < 1 {
		secs = 60
	}
	c.Header("Retry-After", fmt.Sprintf("%d", secs))
	c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
		"success": false,
		"error":   "webhook rate limit exceeded",
	})
}

// RegisterAgentWorkflowRoutes registers S1 visual Agent workflow orchestration endpoints
// inside the authenticated /api/v1 group with Viewer/Contributor/Admin RBAC gates.
func RegisterAgentWorkflowRoutes(v1 *gin.RouterGroup, h *handler.AgentWorkflowHandler, g *rbacGuards) {
	if h == nil {
		return
	}

	wf := v1.Group("/workflows")
	wf.GET("/templates", g.Viewer(), h.ListTemplates)
	wf.POST("/validate", g.Viewer(), h.ValidateGraph)
	wf.GET("", g.Viewer(), h.ListWorkflows)
	wf.POST("", g.Contributor(), h.CreateWorkflow)
	wf.GET("/:id", g.Viewer(), h.GetWorkflow)
	wf.PUT("/:id", g.Contributor(), h.UpdateWorkflow)
	wf.DELETE("/:id", g.Contributor(), h.DeleteWorkflow)
	wf.POST("/:id/publish", g.Admin(), h.PublishWorkflow)
	wf.GET("/:id/release-gate", g.Admin(), h.PreviewReleaseGate)
	wf.POST("/:id/run", g.Contributor(), h.RunWorkflow)
	wf.GET("/:id/runs", g.Viewer(), h.ListRuns)
	wf.POST("/:id/nodes/:node_id/debug-run", g.Contributor(), h.DebugRunNode)

	runs := v1.Group("/workflow-runs")
	runs.GET("/:run_id", g.Viewer(), h.GetRun)
	runs.GET("/:run_id/stream", g.Viewer(), h.StreamRun)
	runs.POST("/:run_id/cancel", g.Contributor(), h.CancelRun)
	runs.POST("/:run_id/nodes/:node_id/approve", g.Contributor(), h.ApproveNode)
	runs.POST("/:run_id/nodes/:node_id/reject", g.Contributor(), h.RejectNode)
}
