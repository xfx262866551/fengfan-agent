package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/gin-gonic/gin"
)

// EnterpriseHandlers bundles the enterprise-platform handlers so the route
// registration signature stays stable as features grow (任务8/15/18/21/27/10/16/25).
type EnterpriseHandlers struct {
	KBTier *handler.KBTierAdminHandler
	Stats  *handler.OperationsStatsHandler
	// Ops 运营看板 4 视图（任务149）；nil 时不注册该组路由
	Ops            *handler.OpsHandler
	Files          *handler.EphemeralFileHandler
	Memory         *handler.MemoryArbitrationHandler
	Feedback       *handler.FeedbackHandler
	Identities     *handler.ExternalIdentityHandler
	SessionHistory *handler.SessionHistoryHandler
	ToolTiers      *handler.ToolTierHandler
	// ExternalDB 外部数据源管理（阶段3）；nil 时不注册该组路由
	ExternalDB *handler.ExternalDataSourceHandler
	// DocWorkflows 文档工作流（阶段2）；nil 时不注册
	DocWorkflows *handler.DocumentWorkflowHandler
	// Marketing 营销工具组（阶段2）；nil 时不注册
	Marketing *handler.MarketingHandler
	// PromptTemplates 三级提示词模板与首页场景卡（任务154）；nil 时不注册。
	// 只挂 Viewer() 认证下限：公司级/部门级/个人级三种作用域的 403 由 service
	// 按调用者身份判定，路由层角色守卫表达不了「同一端点三种口径」。
	PromptTemplates *handler.PromptTemplateHandler
	// BudgetQuotas FinOps 月度预算配额与「我的本月配额」（任务155/A81）；nil 时不注册。
	BudgetQuotas *handler.BudgetQuotaHandler
	// KnowledgeQuality 知识质量运营治理：零命中巡检（任务156/A82）；nil 时不注册。
	KnowledgeQuality *handler.KnowledgeQualityHandler
	// SupervisorDirectives 上级交互指令与追溯台账（任务181/A92）；nil 时不注册。
	// 同样只挂 Viewer() 认证下限：发令权限（仅 Owner/Admin）、跨部门 403、
	// 台账范围裁剪都由 service 判定。
	SupervisorDirectives *handler.SupervisorDirectiveHandler
	// Office 团队实时工作态势与推进时间轴（任务180/A91）；nil 时不注册。
	Office *handler.OfficeCollaborationHandler
	// OfficeConfig 公司品牌与部门 AI 工位管理（任务185/A96）；nil 时不注册。
	OfficeConfig *handler.OfficeConfigHandler
	// OrgStructure 部门管理（任务184/A95 的租户路径 PATCH）。
	OrgStructure *handler.OrgStructureHandler
	// IMDirectorySync 三端 IM 组织同步状态与手动触发（任务189/A100）；nil 时不注册。
	IMDirectorySync *handler.IMDirectorySyncHandler
}

// RegisterEnterpriseRoutes 企业平台管理后台 API。
// 层级/分级与审批端点要求 Admin（RBAC 中间件 + service 层双保险）；
// 申请端点对全体成员开放（viewer 即可发起，A3 入口）。
// 身份从请求上下文的 Caller 读取（JWT / API-key 中间件注入）。
func RegisterEnterpriseRoutes(
	r *gin.RouterGroup, h EnterpriseHandlers, g *rbacGuards,
) {
	tenants := r.Group("/tenants/:id")
	// 任务165/A56：路径租户守卫统一。除下面两处刻意例外，所有 /tenants/:id/*
	// 子组一律挂 g.PathTenantMatch()——否则跨租户路径会静默回退到调用者自身
	// 数据并返回 200，同一类端点在「越权」与「读自己」之间口径割裂。
	//   1. /document-workflows：:id 表达总公司管理员的跨部门审批视角，鉴权在
	//      service.ListForScope 内按身份收窄（见 handler/document_workflow.go）。
	//   2. /kb-access-requests：PRD 8-47 已废弃（组织架构开启返回 410），
	//      保持与既有契约兼容不动。
	kbs := tenants.Group("/kbs", g.PathTenantMatch())
	kbs.PATCH("/:kb_id/tier", g.Admin(), h.KBTier.PatchKBTier)

	requests := tenants.Group("/kb-access-requests")
	requests.POST("", h.KBTier.CreateAccessRequest)
	requests.GET("", g.Admin(), h.KBTier.ListPendingAccessRequests)
	requests.POST("/:req_id/approve", g.Admin(), h.KBTier.ApproveAccessRequest)
	requests.POST("/:req_id/reject", g.Admin(), h.KBTier.RejectAccessRequest)

	settings := tenants.Group("/settings", g.PathTenantMatch())
	settings.GET("/enterprise-agreement", h.KBTier.GetEnterpriseAgreement)
	settings.PUT("/enterprise-agreement", g.Admin(), h.KBTier.SetEnterpriseAgreement)

	// 运营统计报表（任务18/19 / A18 判定面）：强制 PathTenantMatch 防止跨租户路径静默回退到自身数据
	operations := tenants.Group("/operations", g.PathTenantMatch())
	operations.GET("/stats", g.Admin(), h.Stats.GetStats)
	// 部门维度归因（任务19）：按部门子租户分组汇总
	operations.GET("/departments", g.Admin(), h.Stats.GetDepartmentStats)

	// 任务149/A75：运营看板 4 视图。
	// 路由不按 Admin 拦——部门管理员需要能看自己的部门；具体可见范围由
	// service.OpsService.ResolveScope 决定，越权返回 403。
	if h.Ops != nil {
		operations.GET("/overview", h.Ops.Overview)
		operations.GET("/users", h.Ops.Users)
		operations.GET("/users/:user_id/activities", h.Ops.UserActivities)
		operations.GET("/models", h.Ops.Models)
		operations.GET("/traces", g.Admin(), h.Ops.Traces)
		operations.GET("/traces/timeline", g.Admin(), h.Ops.TraceTimeline)
		operations.GET("/outcomes", g.Admin(), h.Ops.Outcomes)
		operations.GET("/blind-spots", g.Admin(), h.Ops.BlindSpots)
	}

	// 会话级临时文件（任务15 / A20）：成员即可上传/查看（会话内问答用）
	sessions := tenants.Group("/sessions", g.PathTenantMatch())
	sessions.POST("/:session_id/files", h.Files.Upload)
	sessions.GET("/:session_id/files", h.Files.List)

	// 我的长期记忆（A14）：写入/确认/查询/删除，作用域为调用者本人
	memories := tenants.Group("/memories", g.PathTenantMatch())
	memories.GET("", h.Memory.List)
	memories.PUT("/:key", h.Memory.Put)
	memories.DELETE("/:key", h.Memory.Delete)

	// 答案反馈（任务27）：成员提交点踩；黄金集候选列表仅 Admin 查看
	feedback := tenants.Group("/feedback", g.PathTenantMatch())
	feedback.POST("", h.Feedback.Submit)
	feedback.GET("/golden-candidates", g.Admin(), h.Feedback.GoldenCandidates)
	// 任务156/A82：知识质量运营闭环。待处理队列与转 FAQ 只对公司管理员开放
	// （AdminOrSystemAdmin），部门管理员与员工一律 403 —— 队列里是全公司的
	// 点踩原文，越权可见等于把员工提问内容泄露给部门管理者。
	feedback.GET("/pending", g.AdminOrSystemAdmin(), h.Feedback.Pending)
	feedback.POST("/:feedback_id/promote-faq", g.AdminOrSystemAdmin(), h.Feedback.PromoteFAQ)

	// 任务156/A82：零命中/低命中文档巡检。与队列同一权限口径。
	if h.KnowledgeQuality != nil {
		analytics := tenants.Group("/analytics", g.PathTenantMatch())
		analytics.GET("/zero-hit-docs", g.AdminOrSystemAdmin(), h.KnowledgeQuality.ZeroHitDocs)
		// 手动触发一轮有效期扫描（部署后立即验证 / 验收用；生产由每日
		// ticker 驱动）。只提醒，绝不删除文档。
		analytics.POST("/expiry-scan", g.AdminOrSystemAdmin(), h.KnowledgeQuality.TriggerExpiryScan)
	}

	// 任务184/A95：公司管理员修改部门名与 3D 空间配置。
	// 必须挂在 /tenants/:id 组并显式 PathTenantMatch；旧 /tenants/departments/*
	// 生命周期路由保持向后兼容。
	if h.OrgStructure != nil {
		tenants.PATCH("/departments/:dept_id", g.PathTenantMatch(), g.Viewer(), h.OrgStructure.UpdateDepartment)
	}

	// 任务180/A91：团队实时工作态势与推进时间轴。
	// 挂 PathTenantMatch() 统一路径租户守卫；范围裁剪（公司/部门/本人）与
	// 跨部门 403 由 service.ResolveScope 落地（含 rbac.access_denied 审计）。
	// 只给 Viewer() 作为认证下限——部门管理员与员工都需要访问自己的视图。
	if h.Office != nil || h.OfficeConfig != nil {
		office := tenants.Group("/office", g.PathTenantMatch(), g.Viewer())
		if h.Office != nil {
			office.GET("/presence", h.Office.GetPresence)
			office.GET("/stream", h.Office.StreamPresence)
			office.GET("/members/:user_id/timeline", h.Office.GetMemberTimeline)
			// 任务187/A98：AI 数字员工工位的只读脱敏运行摘要（近 7 日）。
			office.GET("/ai-seats/:user_id/activity", h.Office.GetAISeatActivity)
			// 任务220/A126：空间轻协同（在线同事一键敲门轻会话与零信任卡片共享）。
			office.PUT("/focus", h.Office.UpdateMyFocus)
			office.POST("/knocks", h.Office.SendKnock)
			office.GET("/knocks/inbox", h.Office.ListKnocksInbox)
			office.POST("/knocks/:knock_id/ack", h.Office.AckKnock)
		}
		if h.OfficeConfig != nil {
			office.GET("/brand", h.OfficeConfig.GetBrand)
			office.PUT("/brand", h.OfficeConfig.UpdateBrand)
			office.POST("/brand/logo", h.OfficeConfig.UploadLogo)
			office.GET("/brand/logo/:file_id", h.OfficeConfig.GetLogo)
			office.GET("/ai-seats", h.OfficeConfig.GetAISeats)
			office.PUT("/ai-seats", h.OfficeConfig.UpdateAISeats)
		}
	}

	// 任务189/A100：三端 IM 组织同步管理面（公司管理员专属）。
	//
	// 路由层只挂 Viewer() 作为认证下限；"必须公司管理员"由 handler 内的
	// requireCompanyAdmin 判定（它需要路径租户与调用者租户的关系，
	// 那是服务语义而不是路由模式）。限流防止手动触发被当 DoS 打。
	if h.IMDirectorySync != nil {
		imSync := tenants.Group("/im-sync", g.PathTenantMatch(), g.Viewer())
		imSync.GET("/status", h.IMDirectorySync.GetStatus)
		imSync.POST("/:provider/trigger",
			middleware.OfficeSyncTriggerRateLimit(), h.IMDirectorySync.Trigger)
	}

	// 任务181/A92：上级交互指令。**刻意不存在修改正文（PUT/PATCH）与删除（DELETE）**
	// 的路由——不可篡改性的入口层保证。状态推进用语义明确的 POST 子路径。
	if h.SupervisorDirectives != nil {
		directives := tenants.Group("/directives", g.PathTenantMatch(), g.Viewer())
		// 任务192/A103 返工 P1-1：发令与完结在路由层要求 Admin（service 仍做
		// 发起人校验）；**收件人动作（已读/回复）必须保持 Viewer**——普通员工
		// 要能读上级批示并回复，收成 Contributor 会让新员工连"已读"都点不了。
		// 这也是 8a 已签收的行为，不得再收紧。
		directives.POST("", g.Admin(), h.SupervisorDirectives.CreateDirective)
		directives.GET("", h.SupervisorDirectives.ListDirectives)
		directives.GET("/inbox", h.SupervisorDirectives.Inbox)
		directives.GET("/export", h.SupervisorDirectives.ExportDirectives)
		directives.POST("/:directive_id/read", h.SupervisorDirectives.MarkRead)
		directives.POST("/:directive_id/reply", h.SupervisorDirectives.ReplyDirective)
		directives.POST("/:directive_id/complete", g.Admin(), h.SupervisorDirectives.CompleteDirective)
		// 事件流水：可读方 = 发令人 / 收件人 / 目标部门管理员 / 公司根管理员。
		directives.GET("/:directive_id/events", h.SupervisorDirectives.ListDirectiveEvents)
		// 任务194/A105：AI 指令发令与在线确认执行。
		// 与真人发令不同：普通员工有权调用本部门共享 AI，故 AI 发令挂 Viewer 守卫，
		// 目标合法性（部门共享 + office_seat_enabled + 非 private）由 service 校验；
		// 确认执行同理挂 Viewer（service 再做发起人本人 + 在线双重校验）。
		directives.POST("/ai", h.SupervisorDirectives.CreateAIDirective)
		directives.POST("/:directive_id/confirm", h.SupervisorDirectives.ConfirmAIDirective)
	}

	// 外部身份映射（任务10/16/132）：钉钉/飞书/企微 → 内部用户；仅 Admin 管理
	identities := tenants.Group("/external-identities", g.PathTenantMatch())
	identities.GET("", g.Admin(), h.Identities.List)
	identities.PUT("", g.Admin(), h.Identities.Upsert)
	identities.DELETE("/:identity_id", g.Admin(), h.Identities.DeleteByAdmin)

	// 会话历史自助导出（任务25 / A15）：挂在租户作用域下的会话路径，
	// handler 内按 caller.UserID 做 owner 校验（与上游 /sessions/:id 删除同源）。
	// 通配符名沿用本组既有的 :session_id（gin 同一路径段只允许一个名字）。
	if h.SessionHistory != nil {
		sessions.GET("/:session_id/export", middleware.ExportDownloadRateLimit(), h.SessionHistory.Export)
	}

	// 工具分级目录（任务22 / A13）：编辑器按级展示与开关（成员可读）
	if h.ToolTiers != nil {
		r.GET("/tool-tiers", h.ToolTiers.Catalog)
	}

	// 外部数据源（阶段3 任务34/35 / A21）：全部 Admin 级。
	// 能配数据源就等于能决定"公司谁可以问哪些表"，不应开放给普通成员。
	if h.ExternalDB != nil {
		ext := tenants.Group("/external-data-sources", g.PathTenantMatch())
		ext.POST("", g.Admin(), h.ExternalDB.Create)
		ext.GET("", g.Admin(), h.ExternalDB.List)
		ext.GET("/:ds_id", g.Admin(), h.ExternalDB.Get)
		ext.PUT("/:ds_id", g.Admin(), h.ExternalDB.Update)
		ext.DELETE("/:ds_id", g.Admin(), h.ExternalDB.Delete)
		// 测试连接 + 只读校验：A21 的准入动作
		ext.POST("/:ds_id/test", g.Admin(), h.ExternalDB.Test)
		// 启用要求此前测试通过（service 层强制）
		ext.POST("/:ds_id/enable", g.Admin(), h.ExternalDB.Enable)
		ext.POST("/:ds_id/disable", g.Admin(), h.ExternalDB.Disable)
		// Schema 探测：保留已配白名单
		ext.POST("/:ds_id/scan", g.Admin(), h.ExternalDB.ScanSchema)
		// 白名单管理（前端管理页依赖）：列全部（含未启用），
		// 表开关与列业务名/敏感标记分开更新，避免整表覆盖丢配置。
		ext.GET("/:ds_id/tables", g.Admin(), h.ExternalDB.ListTables)
		ext.GET("/:ds_id/columns", g.Admin(), h.ExternalDB.ListColumns)
		ext.PUT("/:ds_id/tables/:table", g.Admin(), h.ExternalDB.SetTableEnabled)
		ext.PUT("/:ds_id/tables/:table/columns/:column", g.Admin(), h.ExternalDB.UpdateColumnMeta)
		// 数据中台（任务124/134/A21,A24,A25）：一键装载 OA/ERP 演练库 + 在线问数试运行。
		ext.POST("/seed-demo", g.Admin(), h.ExternalDB.SeedDemoOADataCenter)
		ext.POST("/seed-erp-demo", g.Admin(), h.ExternalDB.SeedDemoERPDataCenter)
		ext.POST("/playground", g.Admin(), h.ExternalDB.Playground)
	}

	// 文档工作流（阶段2）：成员起草，管理员人审。
	// 「未审不得下发」由 service 在 publish/export 强制（409），这里只分角色：
	// - 起草/提交/下发：Contributor 及以上（作者本人仍由 service 校验）
	// - 审批：Admin 及以上，且审批人不得是作者（service 校验）
	if h.DocWorkflows != nil {
		docs := tenants.Group("/document-workflows")
		docs.POST("", g.Contributor(), h.DocWorkflows.Create)
		docs.GET("", h.DocWorkflows.List)
		docs.GET("/:wf_id", h.DocWorkflows.Get)
		docs.PUT("/:wf_id/draft", g.Contributor(), h.DocWorkflows.SaveDraft)
		docs.POST("/:wf_id/generate", g.Contributor(), h.DocWorkflows.Generate)
		docs.POST("/:wf_id/submit", g.Contributor(), h.DocWorkflows.Submit)
		docs.POST("/:wf_id/approve", g.Admin(), h.DocWorkflows.Approve)
		docs.POST("/:wf_id/reject", g.Admin(), h.DocWorkflows.Reject)
		docs.POST("/:wf_id/publish", g.Contributor(), h.DocWorkflows.Publish)
		docs.GET("/:wf_id/export", middleware.ExportDownloadRateLimit(), h.DocWorkflows.Export)
	}

	// 营销工具组（阶段2）：提示词增强 + 出图。
	// 出图依赖服务端 MARKETING_IMAGE_* 配置；未配置时前端按 /config 隐藏入口。
	if h.Marketing != nil {
		marketing := tenants.Group("/marketing", g.PathTenantMatch())
		marketing.GET("/config", h.Marketing.Config)
		marketing.POST("/prompt/enhance", g.Contributor(), h.Marketing.EnhancePrompt)
		marketing.POST("/images", g.Contributor(), h.Marketing.GenerateImage)

		// 品牌规范自动注入：KB 作用域端点，kb_id 只从路径取，
		// 由 KBAccessRead 统一校验「可见即可读/共享/审批」这套授权。
		kbMarketing := tenants.Group("/knowledge-bases/:kb_id/marketing", g.PathTenantMatch())
		kbMarketing.POST("/prompt/enhance",
			g.Contributor(), g.KBAccessRead("kb_id"), h.Marketing.EnhancePromptFromKB)
	}

	// 任务154/A80：三级提示词模板与首页场景卡。
	// 统一挂 Viewer() 作认证下限；真正的权限判定按 scope 在 service 内完成
	// （公司级→公司管理员、部门级→该部门管理员、个人级→本人），越权返回 403。
	if h.PromptTemplates != nil {
		templates := tenants.Group("/prompt-templates", g.PathTenantMatch())
		templates.GET("", g.Viewer(), h.PromptTemplates.ListPromptTemplates)
		templates.GET("/manage", g.Viewer(), h.PromptTemplates.ListPromptTemplatesForManage)
		templates.POST("", g.Viewer(), h.PromptTemplates.CreatePromptTemplate)
		// 参数名必须是 template_id 而不是 id：父组是 /tenants/:id，再挂 /:id 会
		// 与父组的 :id 撞名，gin 取值时拿到的是租户号（实测 DeleteCard 收到 id="1"）。
		templates.PUT("/:template_id", g.Viewer(), h.PromptTemplates.UpdatePromptTemplate)
		templates.DELETE("/:template_id", g.Viewer(), h.PromptTemplates.DeletePromptTemplate)
		templates.GET("/:template_id/versions", g.Viewer(), h.PromptTemplates.ListPromptTemplateVersions)
		templates.POST("/:template_id/versions/:version/rollback", g.Viewer(), h.PromptTemplates.RollbackPromptTemplate)

		cards := tenants.Group("/scenario-cards", g.PathTenantMatch())
		// 首页读：任何登录员工都要能拿到自己生效的那套卡（含 default 回退信号）。
		cards.GET("", g.Viewer(), h.PromptTemplates.ListScenarioCards)
		cards.GET("/manage", g.Viewer(), h.PromptTemplates.ListScenarioCardsForAdmin)
		cards.POST("", g.Viewer(), h.PromptTemplates.CreateScenarioCard)
		cards.PUT("/:card_id", g.Viewer(), h.PromptTemplates.UpdateScenarioCard)
		cards.DELETE("/:card_id", g.Viewer(), h.PromptTemplates.DeleteScenarioCard)
	}

	// 任务155/A81：FinOps 月度预算配额与「我的本月配额」。
	if h.BudgetQuotas != nil {
		quotas := tenants.Group("/budget-quotas", g.PathTenantMatch())
		quotas.GET("/my", g.Viewer(), h.BudgetQuotas.GetMyStatus)
		quotas.GET("/downgrade-pools", g.Viewer(), h.BudgetQuotas.ListDowngradePools)
		// 任务192/A103：管理视图要求 Admin（service 仍做 scope 收窄）；
		// 「我的配额」保持 Viewer 让每个员工都能看自己。
		quotas.GET("", g.Admin(), h.BudgetQuotas.List)
		quotas.POST("", g.Admin(), h.BudgetQuotas.Create)
		quotas.PUT("/:quota_id", g.Admin(), h.BudgetQuotas.Update)
		quotas.DELETE("/:quota_id", g.Admin(), h.BudgetQuotas.Delete)
	}
}
