package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

// EnterpriseHandlers bundles the enterprise-platform handlers so the route
// registration signature stays stable as features grow (任务8/15/18/21/27/10/16).
type EnterpriseHandlers struct {
	KBTier     *handler.KBTierAdminHandler
	Stats      *handler.OperationsStatsHandler
	Files      *handler.EphemeralFileHandler
	Memory     *handler.MemoryArbitrationHandler
	Feedback   *handler.FeedbackHandler
	Identities *handler.ExternalIdentityHandler
}

// RegisterEnterpriseRoutes 企业平台管理后台 API。
// 层级/分级与审批端点要求 Admin（RBAC 中间件 + service 层双保险）；
// 申请端点对全体成员开放（viewer 即可发起，A3 入口）。
// 身份从请求上下文的 Caller 读取（JWT / API-key 中间件注入）。
func RegisterEnterpriseRoutes(
	r *gin.RouterGroup, h EnterpriseHandlers, g *rbacGuards,
) {
	tenants := r.Group("/tenants/:id")
	kbs := tenants.Group("/kbs")
	kbs.PATCH("/:kb_id/tier", g.Admin(), h.KBTier.PatchKBTier)

	requests := tenants.Group("/kb-access-requests")
	requests.POST("", h.KBTier.CreateAccessRequest)
	requests.GET("", g.Admin(), h.KBTier.ListPendingAccessRequests)
	requests.POST("/:req_id/approve", g.Admin(), h.KBTier.ApproveAccessRequest)
	requests.POST("/:req_id/reject", g.Admin(), h.KBTier.RejectAccessRequest)

	settings := tenants.Group("/settings")
	settings.GET("/enterprise-agreement", h.KBTier.GetEnterpriseAgreement)
	settings.PUT("/enterprise-agreement", g.Admin(), h.KBTier.SetEnterpriseAgreement)

	// 运营统计报表（任务18 / A18 判定面）：仅租户 Admin 可查
	operations := tenants.Group("/operations")
	operations.GET("/stats", g.Admin(), h.Stats.GetStats)

	// 会话级临时文件（任务15 / A20）：成员即可上传/查看（会话内问答用）
	sessions := tenants.Group("/sessions")
	sessions.POST("/:session_id/files", h.Files.Upload)
	sessions.GET("/:session_id/files", h.Files.List)

	// 我的长期记忆（A14）：写入/确认/查询/删除，作用域为调用者本人
	memories := tenants.Group("/memories")
	memories.GET("", h.Memory.List)
	memories.PUT("/:key", h.Memory.Put)
	memories.DELETE("/:key", h.Memory.Delete)

	// 答案反馈（任务27）：成员提交点踩；黄金集候选列表仅 Admin 查看
	feedback := tenants.Group("/feedback")
	feedback.POST("", h.Feedback.Submit)
	feedback.GET("/golden-candidates", g.Admin(), h.Feedback.GoldenCandidates)

	// 外部身份映射（任务10/16）：钉钉/飞书/企微 → 内部用户；仅 Admin 管理
	identities := tenants.Group("/external-identities")
	identities.GET("", g.Admin(), h.Identities.List)
	identities.PUT("", g.Admin(), h.Identities.Upsert)
}