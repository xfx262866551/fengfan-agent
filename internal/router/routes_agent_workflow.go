package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

// RegisterAgentWorkflowPublicRoutes registers the secret-authenticated webhook trigger
// endpoint BEFORE the global JWT/API-key auth middleware.
func RegisterAgentWorkflowPublicRoutes(r *gin.Engine, h *handler.AgentWorkflowHandler) {
	if h == nil {
		return
	}
	r.POST("/api/v1/workflows/:id/webhook", h.TriggerWebhook)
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
	wf.DELETE("/:id", g.Admin(), h.DeleteWorkflow)
	wf.POST("/:id/publish", g.Admin(), h.PublishWorkflow)
	wf.POST("/:id/run", g.Contributor(), h.RunWorkflow)
	wf.GET("/:id/runs", g.Viewer(), h.ListRuns)

	runs := v1.Group("/workflow-runs")
	runs.GET("/:run_id", g.Viewer(), h.GetRun)
	runs.GET("/:run_id/stream", g.Viewer(), h.StreamRun)
	runs.POST("/:run_id/cancel", g.Contributor(), h.CancelRun)
	runs.POST("/:run_id/nodes/:node_id/approve", g.Contributor(), h.ApproveNode)
	runs.POST("/:run_id/nodes/:node_id/reject", g.Contributor(), h.RejectNode)
}
