package router

import (
	"net/http"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

// RegisterAgentWorkflowPublicRoutes registers the secret-authenticated webhook trigger
// endpoint BEFORE the global JWT/API-key auth middleware, guarded by per-IP+workflow sliding-window rate limiting.
func RegisterAgentWorkflowPublicRoutes(r *gin.Engine, h *handler.AgentWorkflowHandler) {
	if h == nil {
		return
	}
	r.POST("/api/v1/workflows/:id/webhook", workflowWebhookRateLimitMiddleware(60, time.Minute), h.TriggerWebhook)
}

func workflowWebhookRateLimitMiddleware(maxPerWindow int, window time.Duration) gin.HandlerFunc {
	const maxTrackedKeys = 10000
	var mu sync.Mutex
	hits := make(map[string][]time.Time)
	lastSweep := time.Now()
	sweepLocked := func(now time.Time) {
		for k, ts := range hits {
			valid := ts[:0]
			for _, t := range ts {
				if now.Sub(t) < window {
					valid = append(valid, t)
				}
			}
			if len(valid) == 0 {
				delete(hits, k)
			} else {
				hits[k] = valid
			}
		}
		lastSweep = now
	}
	return func(c *gin.Context) {
		now := time.Now()
		ipKey := "ip|" + c.ClientIP()
		wfKey := ipKey + "|" + c.Param("id")
		mu.Lock()
		if now.Sub(lastSweep) > 2*window || len(hits) >= maxTrackedKeys {
			sweepLocked(now)
		}
		// Prevent unbounded map growth from random :id flooding when still full after sweep.
		if _, exists := hits[wfKey]; !exists && len(hits) >= maxTrackedKeys {
			mu.Unlock()
			c.Header("Retry-After", "60")
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"success": false,
				"error":   "webhook rate limit exceeded",
			})
			return
		}
		checkAndRecord := func(k string, limit int) bool {
			bucket := hits[k]
			valid := bucket[:0]
			for _, t := range bucket {
				if now.Sub(t) < window {
					valid = append(valid, t)
				}
			}
			if len(valid) >= limit {
				hits[k] = valid
				return false
			}
			hits[k] = append(valid, now)
			return true
		}
		if !checkAndRecord(ipKey, maxPerWindow*3) || !checkAndRecord(wfKey, maxPerWindow) {
			mu.Unlock()
			c.Header("Retry-After", "60")
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"success": false,
				"error":   "webhook rate limit exceeded",
			})
			return
		}
		mu.Unlock()
		c.Next()
	}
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
