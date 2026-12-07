package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

// RegisterPromptVersionRoutes 注册 S4 Prompt 版本管理与 A/B 测试 API。
// 路由挂在 /agents/:id/ 下，与 CustomAgent 路径通配符保持一致。
func RegisterPromptVersionRoutes(
	agentsGroup *gin.RouterGroup,
	h *handler.AgentPromptVersionHandler,
	g *rbacGuards,
) {
	if h == nil {
		return
	}
	pv := agentsGroup.Group("/:id/prompt-versions")
	pv.GET("", g.Viewer(), h.ListVersions)
	pv.POST("", g.OwnedAgentOrAdmin(), h.CreateVersion)
	pv.GET("/:version", g.Viewer(), h.GetVersion)

	agentsGroup.PUT("/:id/active-prompt-version", g.OwnedAgentOrAdmin(), h.SetActiveVersion)
	agentsGroup.GET("/:id/ab-test", g.Viewer(), h.GetABTest)
	agentsGroup.PUT("/:id/ab-test", g.OwnedAgentOrAdmin(), h.SetABTest)
	agentsGroup.GET("/:id/release-gate", g.OwnedAgentOrAdmin(), h.PreviewReleaseGate)
}

// RegisterAgentAPIReferenceRoutes 注册 S3-A8 Per-Agent API 参考文档端点。
func RegisterAgentAPIReferenceRoutes(
	agentsGroup *gin.RouterGroup,
	h *handler.OpenAIChatHandler,
	g *rbacGuards,
) {
	if h == nil {
		return
	}
	agentsGroup.GET("/:id/api-reference", g.Viewer(), h.AgentAPIReference)
}

// RegisterOpenAIChatRoutes 注册 S3 OpenAI 兼容的 Agent API 发布端点。
// 同时挂载 /api/v1/chat/completions（经 apiKeyGroup 声明 chat/full_access 能力白名单）
// 及标准别名 /v1/chat/completions，兼容任意 OpenAI SDK base_url。
func RegisterOpenAIChatRoutes(
	r *gin.Engine,
	v1 *gin.RouterGroup,
	h *handler.OpenAIChatHandler,
	g *rbacGuards,
	rateLimiter gin.HandlerFunc,
) {
	if h == nil {
		return
	}
	handlers := make([]gin.HandlerFunc, 0, 2)
	if rateLimiter != nil {
		handlers = append(handlers, rateLimiter)
	}
	handlers = append(handlers, h.ChatCompletions)

	// 1. /api/v1/chat/completions & /api/v1/chat/models
	apiChat := g.apiKeyGroup(v1.Group("/chat"), apiKeyChat(apiKeyFullAccess()))
	apiChat.POST("/completions", handlers...)
	apiChat.With(apiKeyChat(apiKeyReadAgents(apiKeyFullAccess()))).GET("/models", h.ListModels)

	// 2. /v1/chat/completions & /v1/models (standard OpenAI SDK path aliases, behind global Auth + API-key gate)
	if r != nil {
		openAIV1 := r.Group("/v1")
		openAIV1.Use(g.apiKeyAuthorizer.Middleware())
		g.apiKeyGroup(openAIV1, apiKeyChat(apiKeyReadAgents(apiKeyFullAccess()))).GET("/models", h.ListModels)
		v1Chat := g.apiKeyGroup(openAIV1.Group("/chat"), apiKeyChat(apiKeyFullAccess()))
		v1Chat.POST("/completions", handlers...)
	}
}

// RegisterAPIUsageRoutes 注册 S3 API Key 用量统计端点（租户管理员权限 + PathTenantMatch）。
func RegisterAPIUsageRoutes(
	tenants *gin.RouterGroup,
	h *handler.OpenAIChatHandler,
	g *rbacGuards,
) {
	if h == nil {
		return
	}
	scoped := tenants.Group("", g.PathTenantMatch())
	scoped.GET("/api-keys/:key_id/usage", g.Admin(), h.UsageSummary)
	scoped.GET("/api-usage/summary", g.Admin(), h.TenantUsageSummary)
	// Backward-compatible alias for earlier draft path.
	scoped.GET("/api-usage/keys/:key_id", g.Admin(), h.UsageSummary)
}
