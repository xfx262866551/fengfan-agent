package router

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
	"go.uber.org/dig"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/agent/operations"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/authrevocation"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/handler/session"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/mcpserver"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/observability"
	"github.com/Tencent/WeKnora/internal/tracing/langfuse"
	"github.com/Tencent/WeKnora/internal/types/interfaces"

	_ "github.com/Tencent/WeKnora/docs" // swagger docs
)

// RouterParams 路由参数
// IMSSOHandlerSet 是任务188/A99 的三端 IM SSO handler 聚合。
//
// 命名结构体而不是两个平铺字段：两个渠道的 handler 是同一个 Go 类型，
// dig 不允许同一类型有两个 provider，聚合后既满足装配约束，也让
// "这里注册了哪几个渠道"在类型层面可见。
type IMSSOHandlerSet struct {
	Feishu *handler.IMSSOHandler
	WeCom  *handler.IMSSOHandler
}

type RouterParams struct {
	dig.In

	Config                   *config.Config
	FileService              interfaces.FileService
	UserService              interfaces.UserService
	SystemSettingService     interfaces.SystemSettingService
	KBService                interfaces.KnowledgeBaseService
	KnowledgeService         interfaces.KnowledgeService
	ChunkService             interfaces.ChunkService
	SessionService           interfaces.SessionService
	MessageService           interfaces.MessageService
	ModelService             interfaces.ModelService
	EvaluationService        interfaces.EvaluationService
	KBShareService           interfaces.KBShareService
	AgentShareService        interfaces.AgentShareService
	KBHandler                *handler.KnowledgeBaseHandler
	GraphSearchHandler       *handler.GraphSearchHandler
	KnowledgeHandler         *handler.KnowledgeHandler
	TenantHandler            *handler.TenantHandler
	TenantService            interfaces.TenantService
	TenantAPIKeyService      interfaces.TenantAPIKeyService
	TenantMemberService      interfaces.TenantMemberService
	TenantMemberHandler      *handler.TenantMemberHandler
	TenantInvitationHandler  *handler.TenantInvitationHandler
	OrgStructureHandler      *handler.OrgStructureHandler
	OrgBorrowHandler         *handler.OrgBorrowHandler
	OrgLifecycleHandler      *handler.OrgLifecycleHandler
	SecurityWatermarkHandler *handler.SecurityWatermarkHandler
	TokenRevocationStore     *authrevocation.Store
	AuditLogHandler          *handler.AuditLogHandler
	AuditLogService          interfaces.AuditLogService
	ChunkHandler             *handler.ChunkHandler
	SessionHandler           *session.Handler
	MessageHandler           *handler.MessageHandler
	MessageSuggestionHandler *handler.MessageSuggestionHandler
	ModelHandler             *handler.ModelHandler
	ModelCredentialsHandler  *handler.ModelCredentialsHandler
	ModelPoolHandler         *handler.ModelPoolHandler
	SandboxConfigHandler     *handler.SandboxConfigHandler
	SandboxSkillHandler      *handler.SandboxSkillHandler
	MeEnvVarHandler          *handler.MeEnvVarHandler
	CredentialVaultHandler   *handler.CredentialVaultHandler
	EvaluationHandler        *handler.EvaluationHandler
	// EvalConsoleHandler 是评测中台接口（任务93）。可为 nil（未装配时跳过注册）。
	EvalConsoleHandler          *handler.EvalHandler
	AuthHandler                 *handler.AuthHandler
	InitializationHandler       *handler.InitializationHandler
	SystemHandler               *handler.SystemHandler
	MCPServiceHandler           *handler.MCPServiceHandler
	MCPCredentialsHandler       *handler.MCPCredentialsHandler
	MCPOAuthHandler             *handler.MCPOAuthHandler
	WebSearchHandler            *handler.WebSearchHandler
	WebSearchProviderHandler    *handler.WebSearchProviderHandler
	WebSearchCredentialsHandler *handler.WebSearchProviderCredentialsHandler
	VectorStoreHandler          *handler.VectorStoreHandler
	StorageBackendHandler       *handler.StorageBackendHandler
	StorageBackendResolver      interfaces.StorageBackendResolver
	ResourceCatalog             interfaces.ResourceCatalog
	FAQHandler                  *handler.FAQHandler
	TagHandler                  *handler.TagHandler
	CustomAgentHandler          *handler.CustomAgentHandler
	UserFavoriteHandler         *handler.UserResourceFavoriteHandler
	SkillHandler                *handler.SkillHandler
	// PersonalSkillHandler 任务172/A67：个人技能。nil 时路由不注册，
	// 保持未接线部署的既有行为。
	PersonalSkillHandler *handler.PersonalSkillHandler
	// EntityAliasHandler 任务176/A87：企业实体别名归一词表。nil 时路由不注册，
	// 保持未接线部署的既有行为。
	EntityAliasHandler *handler.EntityAliasHandler
	// ExpiryPolicyHandler 任务177/A88：文档过期检索策略。nil 时不注册路由。
	ExpiryPolicyHandler *handler.ExpiryPolicyHandler
	// WikiPortalHandler 任务179/A90：只读知识门户。nil 时不注册路由。
	WikiPortalHandler            *handler.WikiPortalHandler
	OrganizationHandler          *handler.OrganizationHandler
	IMHandler                    *handler.IMHandler
	EmbedChannelHandler          *handler.EmbedChannelHandler
	EmbedChannelService          interfaces.EmbedChannelService
	MCPEndpointHandler           *handler.MCPEndpointHandler
	MCPEndpointService           interfaces.MCPEndpointService
	MCPServer                    *mcpserver.Server
	DB                           *gorm.DB `optional:"true"`
	RedisClient                  *redis.Client
	DataSourceHandler            *handler.DataSourceHandler
	DataSourceCredentialsHandler *handler.DataSourceCredentialsHandler
	WeKnoraCloudHandler          *handler.WeKnoraCloudHandler
	WikiPageHandler              *handler.WikiPageHandler
	MemoryHandler                *handler.MemoryHandler
	AutomationHandler            *handler.AutomationHandler
	KBTierAdminHandler           *handler.KBTierAdminHandler
	OperationsStatsHandler       *handler.OperationsStatsHandler
	OpsHandler                   *handler.OpsHandler
	EphemeralFileHandler         *handler.EphemeralFileHandler
	MemoryArbitrationHandler     *handler.MemoryArbitrationHandler
	FeedbackHandler              *handler.FeedbackHandler
	ExternalIdentityHandler      *handler.ExternalIdentityHandler
	SessionHistoryHandler        *handler.SessionHistoryHandler
	ToolTierHandler              *handler.ToolTierHandler
	// ExternalDataSourceHandler 外部数据源管理（阶段3 任务34/35）。
	ExternalDataSourceHandler *handler.ExternalDataSourceHandler
	// DocumentWorkflowHandler 文档工作流（阶段2）。
	DocumentWorkflowHandler *handler.DocumentWorkflowHandler
	// MarketingHandler 营销工具组（阶段2）。
	MarketingHandler *handler.MarketingHandler
	// PromptTemplateHandler 三级提示词模板与首页场景卡（任务154/A80）。
	PromptTemplateHandler *handler.PromptTemplateHandler
	// BudgetQuotaHandler FinOps 月度预算配额与「我的本月配额」（任务155/A81）。
	BudgetQuotaHandler *handler.BudgetQuotaHandler
	// KnowledgeQualityHandler 知识质量运营治理：零命中巡检（任务156/A82）。
	KnowledgeQualityHandler *handler.KnowledgeQualityHandler
	// SupervisorDirectiveHandler 上级交互指令与追溯台账（任务181/A92）。
	SupervisorDirectiveHandler *handler.SupervisorDirectiveHandler
	// OfficeCollaborationHandler 团队实时态势与推进时间轴（任务180/A91）。
	// nil 时不注册该组路由，未接线部署保持既有行为。
	OfficeCollaborationHandler *handler.OfficeCollaborationHandler
	// OfficeConfigHandler 公司品牌与部门 AI 工位管理（任务185/A96）。
	OfficeConfigHandler *handler.OfficeConfigHandler
	// OfficePresence 任务184/A95：已鉴权请求的在线活跃窗口跟踪器。
	OfficePresence *service.TeamPresenceAggregator
	// DingTalkSSOHandler 钉钉扫码登录（M1 任务10）；未配凭据时为 nil。
	DingTalkSSOHandler *handler.DingTalkSSOHandler
	// IMSSOHandlers 任务188/A99：飞书与企业微信扫码登录 handler 的聚合。
	//
	// 用一个命名结构体而不是两个平铺字段，是因为两个渠道的 handler 是同一个
	// Go 类型——dig 不允许同一类型有两个 provider（会 panic "already provided"），
	// 聚合后既满足装配约束，也让路由注册点能一眼看出"这里注册的是哪几个渠道"。
	// 未配凭据的渠道字段为 nil：该渠道只注册 config（enabled:false），
	// 授权/回调/绑定端点不注册（404 fail-safe）。
	IMSSOHandlers IMSSOHandlerSet
	// IMDirectorySyncHandler 任务189/A100：三端 IM 组织同步状态与手动触发。
	IMDirectorySyncHandler *handler.IMDirectorySyncHandler
	// MyTodoHandler 任务190/A101：统一待办聚合 GET /me/todos。
	MyTodoHandler *handler.MyTodoHandler
	// DingTalkDirectoryWebhookHandler 钉钉通讯录事件回调（未配置凭据时为 nil）。
	DingTalkDirectoryWebhookHandler *handler.DingTalkDirectoryWebhookHandler
	// IMApprovalCallbackHandler 钉钉/飞书/企微交互式审批卡片回调（任务159/A85）。
	IMApprovalCallbackHandler *handler.IMApprovalCallbackHandler
	// HealthOverviewHandler 平台健康体检面板与探活接口（任务160/A86）。
	HealthOverviewHandler *handler.HealthOverviewHandler
	// EnterpriseGrants 企业审批放行判定（A3；由容器注入 kb_access_requests 仓储）。
	EnterpriseGrants    middleware.EnterpriseGrantChecker
	HostSandbox         service.HostSandboxManager
	OperationDispatcher *operations.HandlerDispatcher
	// S4: Prompt 版本管理与 A/B 测试 handler（nil 时不注册路由）。
	PromptVersionHandler *handler.AgentPromptVersionHandler
	// S3: OpenAI 兼容 Agent API 发布 handler（nil 时不注册路由）。
	OpenAIChatHandler *handler.OpenAIChatHandler
	// S1: 可视化 Agent 工作流编排器 handler（nil 时不注册路由）。
	AgentWorkflowHandler *handler.AgentWorkflowHandler
	// 任务218/A124：企业云文档连接器与文档级 ACL 管理 handler（nil 时不注册路由）。
	CloudConnectorHandler *handler.CloudConnectorHandler
}

// NewRouter 创建新的路由
func NewRouter(params RouterParams) *gin.Engine {
	r := gin.New()
	// #12：收紧 multipart 内存解析阈值，避免并发大文件上传推高内存峰值（超大文件另有 MaxBytesReader 拦截）。
	r.MaxMultipartMemory = 10 << 20 // 10 MiB
	r.ContextWithFallback = true
	// 清理 FormFile/MultipartForm 解析产生的 multipart 临时文件，避免容器 /tmp 持续增长。
	r.Use(middleware.MultipartFormCleanup())

	// Trusted proxies: gin defaults to trusting ALL proxies, which makes
	// c.ClientIP() honor a client-supplied X-Forwarded-For. Public, unauthed
	// embed endpoints rate-limit per (channel, ClientIP), so a spoofed XFF would
	// trivially bypass the limiter. Restrict to the fronting proxy network so
	// only the real client IP (appended by nginx) is returned. Configurable via
	// WEKNORA_TRUSTED_PROXIES (comma-separated CIDRs/IPs).
	if err := r.SetTrustedProxies(trustedProxies()); err != nil {
		logger.Errorf(context.Background(), "[Router] failed to set trusted proxies: %v", err)
	}

	// CORS 中间件应放在最前面（任务137/#10）：
	// 读取环境变量 CORS_ALLOWED_ORIGINS（逗号分隔的域名白名单）：
	//   - 当配置了非空且非 "*" 的白名单时，只允许白名单内的 Origin 并开启 AllowCredentials: true；
	//   - 当 GIN_MODE=release 且未配白名单时，采用同源/安全校验函数（不再将 AllowOrigins: ["*"]
	//     与 AllowCredentials: true 同时硬编码暴露在生产公网）。
	r.Use(cors.New(buildCORSConfigFromEnv(os.Getenv("CORS_ALLOWED_ORIGINS"), gin.Mode())))

	// 基础中间件（不需要认证）
	r.Use(baselineSecurityHeaders())
	r.Use(observability.DefaultCollector.Middleware())
	r.Use(middleware.RequestID())
	r.Use(middleware.Language())
	r.Use(middleware.Logger())
	r.Use(middleware.Recovery())
	r.Use(middleware.ErrorHandler())

	// 健康检查（不需要认证）：/health 保活探针，/health/ready 依赖就绪探针（#5，脱敏不暴露底层错误原文）
	r.GET("/health", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "ok"})
	})
	r.GET("/health/ready", func(c *gin.Context) {
		pingCtx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()

		checks := gin.H{}
		healthy := true
		if params.DB != nil {
			sqlDB, err := params.DB.DB()
			if err != nil || sqlDB.PingContext(pingCtx) != nil {
				checks["db"] = "error"
				healthy = false
			} else {
				checks["db"] = "ok"
			}
		}
		if params.RedisClient != nil {
			if err := params.RedisClient.Ping(pingCtx).Err(); err != nil {
				checks["redis"] = "error"
				healthy = false
			} else {
				checks["redis"] = "ok"
			}
		}
		if !healthy {
			c.JSON(503, gin.H{"status": "unavailable", "checks": checks})
			return
		}
		c.JSON(200, gin.H{"status": "ok", "checks": checks})
	})

	// 任务216/A122：Prometheus 生产观测指标端点（默认仅允许内网/Loopback 或凭 METRICS_BEARER_TOKEN 抓取）
	r.GET("/metrics", observability.DefaultCollector.Handler())

	// Swagger API 文档（仅在非生产环境下启用）
	// 通过 GIN_MODE 环境变量判断：release 模式下禁用 Swagger
	if gin.Mode() != gin.ReleaseMode {
		r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler,
			ginSwagger.DefaultModelsExpandDepth(-1), // 默认折叠 Models
			ginSwagger.DocExpansion("list"),         // 展开模式: "list"(展开标签), "full"(全部展开), "none"(全部折叠)
			ginSwagger.DeepLinking(true),            // 启用深度链接
			ginSwagger.PersistAuthorization(true),   // 持久化认证信息
		))
	}

	// Embed page framing policy: emit a per-channel `frame-ancestors` CSP so the
	// embed SPA page (/embed/:channelId) can only be iframed by the channel's
	// allowed origins. This is the page-level counterpart to the API Origin
	// allowlist enforced in EmbedAuth. Registered before the static handler so
	// it runs for the embed HTML response.
	if params.EmbedChannelService != nil {
		r.Use(embedFrameAncestorsMiddleware(params.EmbedChannelService))
	}

	// Lite bundles the frontend; other editions can explicitly opt in.
	if handler.Edition == "lite" || strings.TrimSpace(os.Getenv("WEKNORA_WEB_DIR")) != "" {
		serveFrontendStatic(r)
	}

	// IM 回调路由（在认证中间件之前注册，使用各平台自身的签名验证）
	RegisterIMRoutes(r, params.IMHandler)
	// 钉钉通讯录事件订阅（任务6 增量通道）：平台自校验签名，走认证前注册。
	RegisterDingTalkDirectoryRoutes(r, params.DingTalkDirectoryWebhookHandler)
	// 任务159/A85：钉钉/飞书/企微交互式审批卡片统一零信任回调（四步门禁，认证前注册 + 滑窗限流）。
	if params.IMApprovalCallbackHandler != nil {
		r.GET("/api/v1/im/callbacks/:channel/approval",
			middleware.IMApprovalCallbackRateLimit(),
			params.IMApprovalCallbackHandler.HandleApprovalCallback,
		)
		r.POST("/api/v1/im/callbacks/:channel/approval",
			middleware.IMApprovalCallbackRateLimit(),
			params.IMApprovalCallbackHandler.HandleApprovalCallback,
		)
	}

	// Web embed 公开路由（使用 publish token 鉴权，不走全局 Auth）
	RegisterEmbedPublicRoutes(
		r,
		params.EmbedChannelHandler,
		params.EmbedChannelService,
		params.TenantService,
		params.RedisClient,
		params.FileService,
		params.StorageBackendResolver,
		params.ResourceCatalog,
	)

	// Workspace MCP server surface (/mcp/:endpoint_id): bearer-token auth per
	// endpoint, so it must precede the global Auth middleware.
	RegisterMCPServerRoutes(r, params.MCPServer, params.MCPEndpointService, params.TenantService)

	// Short-lived capability URLs for IM and other clients that cannot attach
	// WeKnora authentication headers.
	serveResourceGrants(r, params.ResourceCatalog, params.TenantService, params.FileService, params.StorageBackendResolver)

	// Sandbox terminal WebSocket (self-authenticated via a short-lived
	// query ticket — see RegisterSandboxTerminalRoutes; browsers cannot set
	// auth headers on the WS handshake, so this must precede the global Auth
	// middleware). The ticket is minted by an authenticated POST.
	RegisterSandboxTerminalRoutes(r, params.SessionHandler)
	RegisterSandboxDesktopRoutes(r, params.SessionHandler)
	r.GET("/api/v1/local-browser/extension", params.SessionHandler.BrowserSkillExtension)
	r.POST("/api/v1/local-browser/extension/authorize", params.SessionHandler.BrowserSkillAuthorize)
	r.POST("/api/v1/local-browser/internal", params.SessionHandler.BrowserSkillInternal)

	// 任务179/A90：公开只读知识门户必须在**全局鉴权中间件之前**注册。
	// scoped_token 档的访问者通常没有登录态，挂上 AuthWithRevocation 会把它们
	// 一律拦成 401，三档门控全部失效。鉴权由服务层 ResolvePortalAccess 按
	// access_mode 完成（令牌常量时间比对 / 本部门成员 / 本公司成员）。
	if params.WikiPortalHandler != nil {
		RegisterPublicPortalRoutes(
			r.Group("/api/v1"),
			params.WikiPortalHandler,
			params.UserService,
			params.TenantService,
			params.TenantMemberService,
			PortalFileProxyDeps{
				FileService:     params.FileService,
				StorageResolver: params.StorageBackendResolver,
				ResourceCatalog: params.ResourceCatalog,
			},
		)
	}
	// S1: 外部 Webhook 触发端点走独立 X-Workflow-Secret 常量时间鉴权，必须在全局 Auth 之前挂载。
	if params.AgentWorkflowHandler != nil {
		RegisterAgentWorkflowPublicRoutesWithRedis(r, params.AgentWorkflowHandler, params.RedisClient)
	}

	// 认证中间件（任务157/A83：接入用户令牌吊销水位检查）
	if params.RedisClient != nil {
		middleware.SetDefaultRateLimitRedis(params.RedisClient)
	}
	if params.TokenRevocationStore != nil {
		middleware.SetDefaultTokenRevocationStore(params.TokenRevocationStore)
	}
	r.Use(middleware.AuthWithRevocation(
		params.TenantService,
		params.UserService,
		params.TenantMemberService,
		params.TenantAPIKeyService,
		params.SystemSettingService,
		params.Config,
		params.TokenRevocationStore,
	))
	// 任务184/A95：真实 web 用户请求驱动在线/离线窗口；机器身份不参与。
	r.Use(middleware.OfficeActivity(params.OfficePresence))

	// 文件服务：统一代理本地/MinIO/COS/TOS存储后端（需要认证）
	serveFilesWithResources(r, params.FileService, params.StorageBackendResolver, params.ResourceCatalog)

	// Presigned file access: no auth required, signature-verified.
	servePresignedFiles(r, params.TenantService, params.StorageBackendResolver)

	// Diagnostic preview of presigned URLs (Admin only, behind auth middleware).
	servePresignedPreview(r, params.Config, params.StorageBackendResolver, params.ResourceCatalog)

	// Langfuse observability — only active when LANGFUSE_* env vars are set.
	// The middleware is registered unconditionally; when disabled it's a no-op.
	r.Use(langfuse.GinMiddleware())

	// Audit log injection — middleware/rbac.go's reject paths and the
	// admin-only /tenants/:id/audit-log endpoint pull the service out
	// of the gin context. Provider is a no-op when AuditLogService is
	// nil (e.g. lite mode without DB), so the rbac path degrades to
	// "log to stderr only" instead of crashing.
	r.Use(middleware.AuditServiceProvider(params.AuditLogService))

	// 需要认证的API路由
	v1 := r.Group("/api/v1")
	{
		// rbacGuards bundles the role-gating middleware factories so each
		// Register* function below can attach the right guard without
		// taking a *config.Config dependency directly. The guards honour
		// cfg.Tenant.EnableRBAC: when false, they log but pass through,
		// preserving today's behaviour during the rollout window.
		rbacGuards := newRBACGuards(
			params.Config,
			params.KBHandler,
			params.CustomAgentHandler,
			params.KnowledgeHandler,
			params.ChunkHandler,
			params.WikiPageHandler,
			params.KBService,
			params.KnowledgeService,
			params.ChunkService,
			params.KBShareService,
			params.AgentShareService,
			params.EnterpriseGrants,
		)

		// API-key gate: single authority for X-API-Key principals. Runs
		// first on every /api/v1 route (JWT sessions pass straight
		// through) and denies any route not explicitly declared via the
		// apiKeyGroup helpers. Must be attached BEFORE the Register* calls
		// so that sub-groups inherit it.
		v1.Use(rbacGuards.apiKeyAuthorizer.Middleware())

		RegisterAuthRoutes(v1, params.AuthHandler, rbacGuards)
		// 钉钉扫码登录（M1 任务10 / A6）；未配凭据时 handler 为 nil，跳过。
		RegisterDingTalkSSORoutes(v1, params.DingTalkSSOHandler)
		// 飞书 / 企业微信扫码登录（任务188/A99）：与钉钉同一套安全模型，
		// 各自独立注册（未配凭据的渠道只保留 config，其余端点 404）。
		RegisterIMSSORoutes(v1, params.IMSSOHandlers.Feishu, params.IMSSOHandlers.WeCom)
		// 当前登录用户外部账号绑定自管理（任务132）
		RegisterMyExternalIdentityRoutes(v1, params.ExternalIdentityHandler)
		RegisterTenantRoutes(v1, params.TenantHandler, params.TenantMemberHandler, params.TenantInvitationHandler, params.AuditLogHandler, params.OrgStructureHandler, params.OrgBorrowHandler, rbacGuards)
		if params.OrgLifecycleHandler != nil {
			companyMembers := v1.Group("/company/members", rbacGuards.Viewer())
			companyMembers.POST("/:user_id/offboard", params.OrgLifecycleHandler.OffboardMember)
			companyMembers.POST("/:user_id/transfer-department", params.OrgLifecycleHandler.TransferDepartment)
		}
		if params.SecurityWatermarkHandler != nil {
			securityGroup := v1.Group("/security", rbacGuards.Viewer())
			securityGroup.GET("/watermark", params.SecurityWatermarkHandler.GetWatermarkSetting)
			securityGroup.PUT("/watermark", params.SecurityWatermarkHandler.UpdateWatermarkSetting)
		}
		if params.HealthOverviewHandler != nil {
			v1.GET("/system/health-overview", rbacGuards.Viewer(), middleware.HealthProbeRateLimit(), params.HealthOverviewHandler.GetHealthOverview)
			v1.POST("/system/health-overview/probe", rbacGuards.Viewer(), middleware.HealthProbeRateLimit(), params.HealthOverviewHandler.ProbeHealthOverview)
		}
		RegisterMyInvitationRoutes(v1, params.TenantInvitationHandler)
		// 任务190/A101（R1.3）：统一待办聚合。挂在 /me 下，语义是"我的"，
		// 服务层按调用者身份裁剪，无需额外角色门（Viewer 即可访问自己的待办）。
		if params.MyTodoHandler != nil {
			v1.GET("/me/todos", rbacGuards.Viewer(), params.MyTodoHandler.List)
		}
		// 任务209/A115：园区实时天气缓存代理与本人自助 3D 角色换装（含待入部新用户均可访问）。
		if params.OfficeCollaborationHandler != nil {
			v1.GET("/office/weather", params.OfficeCollaborationHandler.GetWeather)
			v1.PUT("/office/focus", params.OfficeCollaborationHandler.UpdateMyFocus)
			v1.PUT("/me/office-avatar", params.OfficeCollaborationHandler.UpdateMyAvatar)
		}
		RegisterKnowledgeBaseRoutesFull(v1, params.KBHandler, params.ExpiryPolicyHandler,
			params.WikiPortalHandler, rbacGuards)
		RegisterImageAttrRoutes(v1, params.KBHandler, rbacGuards)
		RegisterKnowledgeBaseActivityRoutes(v1, params.AuditLogHandler, rbacGuards)
		// KB-scoped image proxy: lets tenants render images embedded in
		// org-shared / agent-visible KB content, which the tenant-scoped
		// /files route cannot serve because it enforces same-tenant paths.
		serveKBScopedFiles(
			v1,
			rbacGuards,
			params.TenantService,
			params.FileService,
			params.StorageBackendResolver,
			params.ResourceCatalog,
		)
		// Message-scoped image proxy: shared-agent replies belong to the
		// caller's session but may reference resources stored in the agent's
		// source workspace. Authorization is derived from the persisted message,
		// never from a client-provided workspace ID. Replies produced by the
		// caller's own agent over an org-shared KB fall back to the KB share
		// relation instead (#3022).
		serveMessageScopedFiles(
			v1,
			rbacGuards,
			params.MessageService,
			params.AgentShareService,
			params.TenantService,
			params.FileService,
			params.StorageBackendResolver,
			params.ResourceCatalog,
			params.KBShareService,
			params.KBService,
			params.KnowledgeService,
		)
		RegisterKnowledgeTagRoutes(v1, params.TagHandler, rbacGuards)
		RegisterKnowledgeRoutes(v1, params.KnowledgeHandler, rbacGuards)
		RegisterGraphSearchRoutes(v1, params.GraphSearchHandler, rbacGuards)
		RegisterFAQRoutes(v1, params.FAQHandler, rbacGuards)
		RegisterChunkRoutes(v1, params.ChunkHandler, rbacGuards)
		RegisterSessionRoutes(v1, params.SessionHandler, params.MessageSuggestionHandler, rbacGuards)
		RegisterChatRoutes(v1, params.SessionHandler, rbacGuards)
		RegisterMessageRoutes(v1, params.MessageHandler, rbacGuards)
		RegisterModelRoutes(v1, params.ModelHandler, params.ModelCredentialsHandler, rbacGuards)
		RegisterModelPoolRoutes(v1, params.ModelPoolHandler, rbacGuards)
		RegisterSandboxConfigRoutes(v1, params.SandboxConfigHandler, params.SandboxSkillHandler, rbacGuards)
		RegisterMyEnvVarRoutes(v1, params.MeEnvVarHandler)
		RegisterMyCredentialVaultRoutes(v1, params.CredentialVaultHandler)
		v1.GET("/me/browser", params.SessionHandler.BrowserSkillAccount)
		v1.GET("/me/browser/extension", params.SessionHandler.BrowserSkillDownload)
		v1.POST("/me/browser", params.SessionHandler.BrowserSkillAccount)
		RegisterEvaluationRoutes(v1, params.EvaluationHandler, rbacGuards)
		// 评测中台（任务93/A72）：开关与公司管理员判定都在 handler 里做，
		// 关闭时返回 404 而不是 403（不暴露端点存在性）。
		RegisterEvalConsoleRoutes(v1, params.EvalConsoleHandler)
		RegisterInitializationRoutes(v1, params.InitializationHandler, rbacGuards)
		params.SystemHandler.BindDeploymentCapabilities(deploymentCapabilitiesFromRouter(params))
		RegisterSystemRoutes(v1, params.SystemHandler, rbacGuards)
		RegisterSystemAdminRoutes(v1, params.SystemHandler, params.AuditLogHandler, rbacGuards)
		RegisterMCPServiceRoutes(v1, params.MCPServiceHandler, params.MCPCredentialsHandler, params.MCPOAuthHandler, rbacGuards)
		RegisterWebSearchRoutes(v1, params.WebSearchHandler, rbacGuards)
		RegisterWebSearchProviderRoutes(v1, params.WebSearchProviderHandler, params.WebSearchCredentialsHandler, rbacGuards)
		RegisterVectorStoreRoutes(v1, params.VectorStoreHandler, rbacGuards)
		RegisterStorageBackendRoutes(v1, params.StorageBackendHandler, rbacGuards)
		RegisterCustomAgentRoutes(v1, params.CustomAgentHandler, rbacGuards)

		// S4 & S3-A8: Prompt 版本路由与 API 参考文档挂在 /agents 路径组下。
		if params.PromptVersionHandler != nil || params.OpenAIChatHandler != nil {
			agents := v1.Group("/agents")
			RegisterPromptVersionRoutes(agents, params.PromptVersionHandler, rbacGuards)
			RegisterAgentAPIReferenceRoutes(agents, params.OpenAIChatHandler, rbacGuards)
		}

		// S3: OpenAI 兼容 Agent API 发布端点（/api/v1/chat/completions 与 /v1/chat/completions）。
		if params.OpenAIChatHandler != nil {
			RegisterOpenAIChatRoutes(r, v1, params.OpenAIChatHandler, rbacGuards, middleware.OpenAIChatRateLimit())
		}

		RegisterUserFavoriteRoutes(v1, params.UserFavoriteHandler, rbacGuards)
		RegisterSkillRoutes(v1, params.SkillHandler, rbacGuards)
		if params.PersonalSkillHandler != nil {
			RegisterPersonalSkillRoutes(v1, params.PersonalSkillHandler, rbacGuards)
		}
		if params.EntityAliasHandler != nil {
			RegisterEntityAliasRoutes(v1, params.EntityAliasHandler, rbacGuards)
		}
		RegisterOrganizationRoutes(v1, params.OrganizationHandler, rbacGuards)
		RegisterIMChannelRoutes(v1, params.IMHandler, rbacGuards)
		RegisterEmbedChannelRoutes(v1, params.EmbedChannelHandler, rbacGuards)
		RegisterMCPEndpointRoutes(v1, params.MCPEndpointHandler, rbacGuards)
		RegisterDataSourceRoutes(v1, params.DataSourceHandler, params.DataSourceCredentialsHandler, rbacGuards)
		RegisterWeKnoraCloudRoutes(v1, params.WeKnoraCloudHandler, rbacGuards)
		RegisterWikiPageRoutes(v1, params.WikiPageHandler, rbacGuards)
		RegisterMemoryRoutes(v1, params.MemoryHandler, rbacGuards)
		RegisterAutomationRoutes(v1, params.AutomationHandler, rbacGuards)
		// S1: 可视化 Agent 工作流编排器（12 类节点 DAG + SSE + 人工审批 + 单节点 debug-run）。
		RegisterAgentWorkflowRoutes(v1, params.AgentWorkflowHandler, rbacGuards)
		if params.CloudConnectorHandler != nil {
			connGrp := v1.Group("/cloud-connectors")
			connGrp.GET("", rbacGuards.Viewer(), params.CloudConnectorHandler.ListConnectors)
			connGrp.POST("", rbacGuards.Contributor(), params.CloudConnectorHandler.CreateConnector)
			connGrp.PUT("/:id", rbacGuards.Contributor(), params.CloudConnectorHandler.UpdateConnector)
			connGrp.DELETE("/:id", rbacGuards.Contributor(), params.CloudConnectorHandler.DeleteConnector)
			connGrp.POST("/:id/sync", rbacGuards.Contributor(), params.CloudConnectorHandler.SyncConnector)

			v1.GET(
				"/knowledge-bases/:id/documents-acl",
				rbacGuards.Viewer(),
				rbacGuards.KBAccessRead("id"),
				params.CloudConnectorHandler.ListDocumentACLRules,
			)
			docACLGrp := v1.Group("/knowledge-bases/:id/documents/:doc_id")
			docACLGrp.GET("/acl", rbacGuards.OwnedKBOrAdmin(), rbacGuards.KBAccessWrite("id"), params.CloudConnectorHandler.GetDocumentACL)
			docACLGrp.PUT("/acl", rbacGuards.OwnedKBOrAdmin(), rbacGuards.KBAccessWrite("id"), params.CloudConnectorHandler.UpsertDocumentACL)
		}
		RegisterEnterpriseRoutes(v1, EnterpriseHandlers{
			KBTier:               params.KBTierAdminHandler,
			Stats:                params.OperationsStatsHandler,
			Ops:                  params.OpsHandler,
			Files:                params.EphemeralFileHandler,
			Memory:               params.MemoryArbitrationHandler,
			Feedback:             params.FeedbackHandler,
			Identities:           params.ExternalIdentityHandler,
			SessionHistory:       params.SessionHistoryHandler,
			ToolTiers:            params.ToolTierHandler,
			ExternalDB:           params.ExternalDataSourceHandler,
			DocWorkflows:         params.DocumentWorkflowHandler,
			Marketing:            params.MarketingHandler,
			PromptTemplates:      params.PromptTemplateHandler,
			BudgetQuotas:         params.BudgetQuotaHandler,
			KnowledgeQuality:     params.KnowledgeQualityHandler,
			Office:               params.OfficeCollaborationHandler,
			OfficeConfig:         params.OfficeConfigHandler,
			OrgStructure:         params.OrgStructureHandler,
			SupervisorDirectives: params.SupervisorDirectiveHandler,
			// 任务189/A100：三端 IM 组织同步状态与手动触发。
			IMDirectorySync: params.IMDirectorySyncHandler,
		}, rbacGuards)

		// S3: API Key 用量统计端点（企业管理后台内）。
		if params.OpenAIChatHandler != nil {
			tenants := v1.Group("/tenants/:id")
			RegisterAPIUsageRoutes(tenants, params.OpenAIChatHandler, rbacGuards)
		}

		RegisterChunkerDebugRoutes(v1, rbacGuards)

		// Fail fast if any declared API-key policy points at a route
		// template that does not actually exist (typo / path drift). A
		// stale template would silently 403 every API key on that route,
		// so we panic at startup instead of shipping a dead policy.
		rbacGuards.assertAPIKeyPoliciesMatchRoutes(r)
	}

	if params.OperationDispatcher != nil {
		assertOperationRoutesExist(r, operations.Builtin())
		params.OperationDispatcher.Bind(r)
	}

	return r
}

// baselineSecurityHeaders attaches transport-independent response hardening
// headers to all backend responses (including direct Helm Ingress /api, /v1,
// /files, and /r routes that bypass frontend Nginx). Frame-ancestors / CSP is
// intentionally left to reverse proxies and embedFrameAncestorsMiddleware.
func baselineSecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		if h.Get("X-Content-Type-Options") == "" {
			h.Set("X-Content-Type-Options", "nosniff")
		}
		if h.Get("Referrer-Policy") == "" {
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		}
		if (c.Request.TLS != nil || strings.EqualFold(strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")), "https")) &&
			h.Get("Strict-Transport-Security") == "" {
			h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
		}
		c.Next()
	}
}

// trustedProxies returns the proxy CIDRs/IPs whose X-Forwarded-For headers
// gin should trust when resolving the client IP. Defaults to loopback and
// private ranges (covers the bundled nginx in a container network); override
// with WEKNORA_TRUSTED_PROXIES (comma-separated). An explicit empty value
// disables proxy trust entirely so ClientIP() returns the direct peer.
func trustedProxies() []string {
	raw, ok := os.LookupEnv("WEKNORA_TRUSTED_PROXIES")
	if !ok {
		return []string{
			"127.0.0.0/8",
			"::1/128",
			"10.0.0.0/8",
			"172.16.0.0/12",
			"192.168.0.0/16",
			"fc00::/7",
		}
	}
	proxies := make([]string, 0)
	for _, p := range strings.Split(raw, ",") {
		if p = strings.TrimSpace(p); p != "" {
			proxies = append(proxies, p)
		}
	}
	return proxies
}

// parseCORSAllowedOrigins 解析逗号分隔的 CORS_ALLOWED_ORIGINS 域名白名单（任务137/#10）。
func parseCORSAllowedOrigins(raw string) (origins []string, hasWildcard bool) {
	seen := make(map[string]struct{})
	for _, item := range strings.Split(raw, ",") {
		origin := strings.TrimSpace(item)
		if origin == "" {
			continue
		}
		if origin == "*" {
			hasWildcard = true
			continue
		}
		origin = strings.TrimRight(origin, "/")
		if origin == "" {
			continue
		}
		if _, exists := seen[origin]; !exists {
			seen[origin] = struct{}{}
			origins = append(origins, origin)
		}
	}
	return origins, hasWildcard
}

// buildCORSConfigFromEnv 根据 CORS_ALLOWED_ORIGINS 与运行模式构造 gin-contrib/cors 配置（任务137/#10）：
//   - 配置了非空且不含 "*" 的白名单时，只放行白名单内的 Origin 并开启 AllowCredentials: true；
//   - GIN_MODE=release 且未配置白名单（或误配 "*"）时，使用安全校验函数（同源策略，不放行任意第三方跨域 Origin，
//     也不将 AllowOrigins: ["*"] 与 AllowCredentials: true 同时硬编码暴露）；
//   - 非 release 开发/测试模式且未配置白名单时，保持本地跨域调试兼容。
func buildCORSConfigFromEnv(rawOrigins, ginMode string) cors.Config {
	cfg := cors.Config{
		AllowMethods: []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders: []string{
			"Origin", "Content-Type", "Accept", "Authorization", "X-API-Key", "X-Request-ID", "X-Tenant-ID",
			"X-Embed-Session", "X-External-User-ID", "X-External-User-Token", "X-WeKnora-Desktop-Token",
			"X-Portal-Token", "X-Workflow-Secret",
			"MCP-Protocol-Version", "Mcp-Method", "Mcp-Name", "Mcp-Session-Id", "Last-Event-ID",
		},
		ExposeHeaders: []string{
			"Content-Length", "Access-Control-Allow-Origin", "Mcp-Session-Id",
			"Retry-After",
			"X-Budget-Action", "X-Budget-Warning", "X-Budget-Downgrade-Pool",
			"X-Budget-Scope", "X-Budget-Usage-Percent",
		},
		MaxAge: 12 * time.Hour,
	}

	origins, hasWildcard := parseCORSAllowedOrigins(rawOrigins)
	if len(origins) > 0 && !hasWildcard {
		cfg.AllowOrigins = origins
		cfg.AllowCredentials = true
		return cfg
	}

	isRelease := strings.EqualFold(strings.TrimSpace(ginMode), gin.ReleaseMode) ||
		strings.EqualFold(strings.TrimSpace(os.Getenv("GIN_MODE")), gin.ReleaseMode)
	if isRelease {
		// 生产模式未配有效白名单：采用同源/安全校验函数，拒绝跨站携带凭据。
		allowedSet := make(map[string]struct{}, len(origins))
		for _, o := range origins {
			allowedSet[strings.ToLower(o)] = struct{}{}
		}
		cfg.AllowCredentials = false
		cfg.AllowOriginFunc = func(origin string) bool {
			origin = strings.ToLower(strings.TrimRight(strings.TrimSpace(origin), "/"))
			if origin == "" {
				return false
			}
			_, ok := allowedSet[origin]
			return ok
		}
		return cfg
	}

	// 开发/测试模式默认回退（#4）：使用显式本地回环白名单替代 "*"+AllowCredentials，符合 CORS 规范。
	cfg.AllowOrigins = []string{
		"http://localhost:3000",
		"http://localhost:5173",
		"http://localhost:8080",
		"http://localhost:18080",
		"http://localhost:18081",
		"http://127.0.0.1:3000",
		"http://127.0.0.1:5173",
		"http://127.0.0.1:8080",
		"http://127.0.0.1:18080",
		"http://127.0.0.1:18081",
	}
	cfg.AllowCredentials = true
	return cfg
}
