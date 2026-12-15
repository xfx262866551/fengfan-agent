package container

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
	"go.uber.org/dig"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/agent/approval"
	"github.com/Tencent/WeKnora/internal/agent/hitl"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/application/service/credential"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/handler/session"
	imPkg "github.com/Tencent/WeKnora/internal/im"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/ratelimit"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// registerTransportModule wires the PhaseTransport lifecycle module: HTTP handlers, IM integration and the chat local image resolver.
// The body was moved verbatim from BuildContainer (P3-03); statement order
// inside the module is significant because dig Invoke calls require every
// provider they reach to be registered earlier.
func registerTransportModule(container *dig.Container, env *buildEnv) {
	ctx, role := env.ctx, env.role
	// HTTP handlers layer
	logger.Debugf(ctx, "[Container] Registering HTTP handlers...")
	must(container.Provide(handler.NewTenantHandler))
	must(container.Provide(handler.NewTenantMemberHandler))
	must(container.Provide(handler.NewOrgStructureHandler))
	must(container.Provide(handler.NewOrgBorrowHandler))
	must(container.Provide(handler.NewOrgLifecycleHandler))
	must(container.Provide(handler.NewSecurityWatermarkHandler))
	must(container.Provide(service.NewKBBorrowServiceForContainer))
	// 任务165/A56：留存清理 runner 的借调到期结算装配与启动。
	// 必须严格排在上面 NewKBBorrowService 之后（wire 依赖 interfaces.KBBorrowService），
	// 且 wire 在 start 之前——runner 先拿到 settler，首轮 sweep 才会结算到期授权。
	must(container.Invoke(wireEnterpriseRetentionGrantSettler))
	must(container.Invoke(startEnterpriseRetention))
	// 任务159/A85：钉钉/飞书/企微交互式审批卡片与零信任防重放回调。
	must(container.Provide(repository.NewIMApprovalCardRepository))
	must(container.Provide(service.NewIMApprovalCardService))
	must(container.Provide(handler.NewIMApprovalCallbackHandler))
	// 任务160/A86：平台健康体检面板与 7 大组件探活。
	must(container.Provide(service.NewHealthOverviewService))
	must(container.Provide(handler.NewHealthOverviewHandler))
	must(container.Provide(handler.NewTenantInvitationHandler))
	must(container.Provide(handler.NewAuditLogHandler))
	must(container.Provide(handler.NewKnowledgeBaseHandler))
	must(container.Provide(service.NewKnowledgeBaseDeletePreviewService))
	must(container.Invoke(func(h *handler.KnowledgeBaseHandler, preview *service.KnowledgeBaseDeletePreviewService) {
		h.SetDeletePreviewService(preview)
	}))
	must(container.Provide(handler.NewGraphSearchHandler))
	must(container.Provide(handler.NewKnowledgeHandler))
	must(container.Provide(handler.NewChunkHandler))
	must(container.Provide(handler.NewFAQHandler))
	must(container.Provide(handler.NewTagHandler))
	must(container.Provide(session.NewHandler))
	must(container.Provide(handler.NewMessageHandler))
	must(container.Provide(handler.NewMessageSuggestionHandler))
	must(container.Provide(handler.NewModelHandler))
	must(container.Provide(handler.NewSandboxConfigHandler))
	must(container.Provide(func(
		s *service.TenantSkillService, streams interfaces.StreamManager,
	) *handler.SandboxSkillHandler {
		return handler.NewSandboxSkillHandler(s, streams)
	}))
	must(container.Provide(handler.NewMeEnvVarHandler))
	must(container.Provide(handler.NewEvaluationHandler))
	// 评测中台（任务93/A72）：仓库 → 服务 → handler。
	// handler 的 PrepareCases / RunnerFactory 在这里装配，与 CLI 共用
	// service.SearchCitations 与 ResolveKBRefs，保证两个入口口径一致。
	must(container.Provide(repository.NewEvalRunRepository))
	must(container.Provide(repository.NewEvalS2Repository))
	must(container.Provide(service.NewReleaseGateChecker))
	must(container.Provide(func(repo *repository.EvalRunRepository) *service.EvalService {
		svc := service.NewEvalService(repo)
		svc.KeepRuns = 50
		return svc
	}))
	must(container.Provide(func(
		repo *repository.EvalS2Repository,
		promptSvc *service.AgentPromptVersionService,
		wfRepo *repository.AgentWorkflowRepository,
		tenantSvc interfaces.TenantService,
		gate *service.ReleaseGateChecker,
		modelSvc interfaces.ModelService,
		auditSvc interfaces.AuditLogService,
	) *service.EvalS2Service {
		svc := service.NewEvalS2Service(repo, promptSvc, modelSvc)
		svc.SetAuditService(auditSvc)
		svc.SetWorkflowRepository(wfRepo)
		svc.SetTenantService(tenantSvc)
		svc.SetReleaseGate(gate)
		return svc
	}))
	must(container.Provide(newEvalHandler))
	must(container.Provide(handler.NewInitializationHandler))
	must(container.Provide(handler.NewAuthHandler))
	must(container.Provide(service.NewDocumentProgressService))
	must(container.Provide(handler.NewSystemHandler))
	// Dig resolves exact types; adapt the registered service to the handler's
	// narrower SharedAgentLookup interface at the composition boundary.
	must(container.Provide(func(
		mcpService interfaces.MCPServiceService,
		toolApprovals interfaces.MCPToolApprovalService,
		gate *approval.Gate,
		models interfaces.ModelService,
		agents interfaces.AgentShareService,
		grants interfaces.AgentGrantRepository,
		secureForms *credential.Submitter,
	) *handler.MCPServiceHandler {
		return handler.NewMCPServiceHandler(mcpService, toolApprovals, gate, models, agents).
			WithGrants(grants).WithSecureForms(secureForms)
	}))
	must(container.Provide(handler.NewCredentialVaultHandler))
	must(container.Invoke(func(
		secretTarget service.AgentSecretHandlesTarget,
		handles *credential.HandleStore,
		noAnswerRepo interfaces.NoAnswerRecordRepository,
	) {
		if noAnswerRepo != nil {
			secretTarget.SetSearchZeroHitRecorder(service.NewSearchZeroHitRecorder(noAnswerRepo))
		}
		if handles == nil {
			return
		}
		secretTarget.SetSecretHandles(handles)
	}))
	must(container.Invoke(func(
		sessions *session.Handler, mcp *handler.MCPServiceHandler,
		broker *hitl.Broker, runs *service.SuspendedRunService, rewind *service.SessionRewindService,
		collaboration *service.AgentCollaboration, automations *service.AutomationService,
		sessionService interfaces.SessionService,
		messages *handler.MessageHandler, gate *approval.Gate, streams interfaces.StreamManager,
		orgSvc interfaces.OrgStructureService, cleaner interfaces.ResourceCleaner,
	) {
		sessions.SetOrgService(orgSvc)
		rewind.SetSuspendedRuns(runs)
		sessions.SetSuspendedRuns(broker, runs)
		sessions.SetCollaborationStopper(collaboration.Stop)
		// Automation runs resume under their automation, delegated ones
		// through the collaboration scheduler; neither as an ordinary chat.
		sessions.SetDelegatedPromptRouter(func(ctx context.Context, p *types.AgentPrompt) bool {
			return automations.HandlesPrompt(ctx, p) || collaboration.HandlesPrompt(ctx, p)
		})
		messages.DelegatedPrompts = collaboration.PendingPrompts
		messages.CollaborationStatuses = collaboration.HistoryStatuses
		collaboration.BindRecovery(broker, gate, streams)
		collaboration.ParentEvents = sessions.CollaborationEvents
		collaboration.ChildEvents = sessions.CollaborationEvents
		collaboration.ParentSteer = sessions.CollaborationSteer
		runs.RecoverAnswered = func(ctx context.Context, p *types.AgentPrompt) (bool, error) {
			if ok, err := automations.RecoverAnswered(ctx, p); ok || err != nil {
				return ok, err
			}
			return collaboration.RecoverAnswered(ctx, p)
		}
		automations.Bind(sessionService, broker, runs, streams)
		automations.Events = sessions.CollaborationEvents
		automations.StopDelegation = collaboration.StopOwned
		broker.SetRunHooks(runs.Hooks())
		runs.StopDelegation = func(ctx context.Context, p *types.AgentPrompt) error {
			return collaboration.StopPrompt(ctx, p)
		}
		mcp.SetRunResumer(sessions)
		mcp.SetScheduledPromptRouter(automations.HandlesPrompt)
		if role.RunSchedulers() {
			collaboration.Runtime.Start(context.Background())
			automations.Start(context.Background())
			if cleaner != nil {
				cleaner.RegisterWithName("AutomationService", func() error {
					automations.Stop()
					return nil
				})
			}
		}
	}))
	// 产物链路安全与一致性装配：公文产物下载人审 409 门禁 + 删图清 LastImageCache（含多副本 Redis 广播）。
	must(container.Invoke(func(
		sessions *session.Handler,
		dw service.DocumentWorkflowService,
		agentSvc interfaces.AgentService,
		redisClient *redis.Client,
	) {
		service.AttachAgentImageCacheRedis(agentSvc, redisClient)
		sessions.SetDocumentWorkflowGate(dw)
		sessions.SetImageCacheInvalidator(service.NewAgentImageCacheInvalidator(agentSvc))
	}))
	// Start only after the delegation close hook is installed.
	must(container.Invoke(startAgentPromptReaper))
	must(container.Provide(handler.NewMCPCredentialsHandler))
	must(container.Provide(handler.NewMCPOAuthHandler))
	must(container.Provide(handler.NewModelCredentialsHandler))
	must(container.Provide(handler.NewWebSearchProviderCredentialsHandler))
	must(container.Provide(handler.NewDataSourceCredentialsHandler))
	must(container.Provide(handler.NewWebSearchHandler))
	must(container.Provide(handler.NewWebSearchProviderHandler))
	must(container.Provide(handler.NewVectorStoreHandler))
	must(container.Provide(handler.NewStorageBackendHandler))
	must(container.Provide(handler.NewCustomAgentHandler))
	must(container.Provide(handler.NewUserResourceFavoriteHandler))
	must(container.Provide(func(
		s *service.TenantSkillService, agents interfaces.AgentShareService,
	) *handler.SkillHandler {
		return handler.NewSkillHandler(s, s, agents)
	}))
	// 任务172/A67：个人技能 handler。它只依赖 PersonalSkillService，
	// 而那个服务自己按认证上下文限定归属。
	//
	// 这里包一层适配工厂：NewPersonalSkillHandler 收的是接口
	// （service.PersonalSkillReader），而 wire 能提供的只有
	// service.NewPersonalSkillService 返回的具体类型。显式适配比改签名
	// 干净——handler 保持可测试（测试里塞 stub），容器也不用猜。
	must(container.Provide(func(s *service.PersonalSkillService) *handler.PersonalSkillHandler {
		return handler.NewPersonalSkillHandler(s)
	}))
	// 任务176/A87：实体别名 handler。同样包一层适配工厂：
	// NewEntityAliasHandler 收的是接口，wire 只能提供具体类型。
	must(container.Provide(func(s *service.EntityAliasService) *handler.EntityAliasHandler {
		return handler.NewEntityAliasHandler(s)
	}))
	// 任务177/A88：过期策略服务与 handler。服务放在这里（KB 服务已 Provide）。
	must(container.Provide(service.NewExpiryPolicyServiceForContainer))
	// 任务177/A88：过期策略 handler。同样包一层适配工厂（handler 收接口）。
	must(container.Provide(func(s *service.ExpiryPolicyService) *handler.ExpiryPolicyHandler {
		return handler.NewExpiryPolicyHandler(s)
	}))
	must(container.Invoke(func(kbs interfaces.KnowledgeBaseService, policy *service.ExpiryPolicyService) {
		service.WireExpiryPolicyWriteGate(kbs, policy)
	}))
	// 任务176b/A87⑤：把既有 GraphSearchService 接到别名扩展链路（图谱子图召回）。
	// 未配置图库时它返回 ServiceUnavailable，扩展链路按 continue 降级，不阻断主检索。
	must(container.Invoke(func(kbs interfaces.KnowledgeBaseService, graph interfaces.GraphSearchService) {
		service.WireGraphSubgraphRecaller(kbs, graph)
	}))
	// 任务179/A90：只读知识门户。服务 + handler + 层级写门装配。
	// 写门由 WirePortalScopeAuthorizer 从 *knowledgeBaseService 上取（与任务177 同法）。
	must(container.Provide(repository.NewWikiPortalRepository))
	must(container.Provide(service.NewWikiPortalServiceForContainer))
	must(container.Provide(func(s *service.WikiPortalService) *handler.WikiPortalHandler {
		return handler.NewWikiPortalHandler(s)
	}))
	must(container.Invoke(func(
		kbs interfaces.KnowledgeBaseService,
		portals *service.WikiPortalService,
		cloudSvc *service.CloudConnectorService,
	) {
		service.WirePortalScopeAuthorizer(kbs, portals)
		portals.WithDocumentACLChecker(cloudSvc)
	}))
	// 任务180/A91：团队实时工作态势。聚合器已在业务服务注册前提供并完成通知接线。
	// 服务收具体接口（容器按签名解析），handler 收「服务 + 订阅源」两个面。
	must(container.Provide(service.NewOfficeCollaborationServiceForContainer))
	must(container.Provide(service.NewOfficeAISeatReaderForContainer))
	// 任务187/A98：AI 工位只读脱敏运行摘要（只查元数据列，绝不读正文）。
	must(container.Provide(service.NewOfficeAIRunSummaryReaderForContainer))
	must(container.Invoke(func(
		svc *service.OfficeCollaborationService,
		reader *service.OfficeAISeatReaderDB,
		runs *service.OfficeAIRunSummaryDB,
	) {
		svc.WithOfficeAISeatReader(reader)
		svc.WithOfficeAIRunSummaryReader(runs)
	}))
	// 任务185/A96：公司品牌与部门 AI 工位管理面。
	must(container.Provide(service.NewOfficeBrandServiceWiredForContainer))
	must(container.Provide(service.NewOfficeAISeatServiceWiredForContainer))
	must(container.Provide(func(
		brand *service.OfficeBrandService, aiSeats *service.OfficeAISeatService,
	) *handler.OfficeConfigHandler {
		return handler.NewOfficeConfigHandler(brand, aiSeats)
	}))
	must(container.Invoke(func(
		brand service.BrandOfficeChangeTarget,
		aiSeats service.AISeatOfficeChangeTarget,
		presence *service.TeamPresenceAggregator,
	) {
		brand.SetOrgChangeNotifier(presence)
		aiSeats.SetOrgChangeNotifier(presence)
	}))
	must(container.Provide(service.NewOfficeWeatherService))
	must(container.Provide(func(
		users interfaces.UserRepository,
		tenants interfaces.TenantRepository,
		presence *service.TeamPresenceAggregator,
	) *service.OfficeAvatarService {
		return service.NewOfficeAvatarService(users, tenants, presence)
	}))
	must(container.Provide(func(
		svc *service.OfficeCollaborationService,
		members interfaces.TenantMemberService,
		users interfaces.UserService,
		kgRepo interfaces.KnowledgeRepository,
		kbSvc interfaces.KnowledgeBaseService,
		cloudSvc *service.CloudConnectorService,
		presence *service.TeamPresenceAggregator,
		audit interfaces.AuditLogService,
		redisClient *redis.Client,
	) *service.OfficeKnockService {
		return service.NewOfficeKnockService(
			svc,
			members,
			users,
			kgRepo,
			service.ResolveOfficeKBReadAuthorizer(kbSvc),
			cloudSvc,
			presence,
			audit,
		).WithRedis(redisClient)
	}))
	must(container.Provide(func(
		svc *service.OfficeCollaborationService,
		presence *service.TeamPresenceAggregator,
		weather *service.OfficeWeatherService,
		avatars *service.OfficeAvatarService,
		knocks *service.OfficeKnockService,
	) *handler.OfficeCollaborationHandler {
		return handler.NewOfficeCollaborationHandler(svc, presence).
			WithWeatherAndAvatar(weather, avatars).
			WithKnocks(knocks).
			WithFocus(svc)
	}))
	// 订阅 EventBus 上的检索/对话节点，把「谁在做什么」转成脱敏态势。
	// 只取身份与动作类型，事件载荷里的原文不进入聚合器。
	must(container.Invoke(func(bus *event.EventBus, presence *service.TeamPresenceAggregator) {
		service.WireOfficePresenceToEventBus(bus, presence)
	}))
	// 任务180/A91 返工 P1-2：EventBus 上的检索/对话事件在生产代码里**0 处发布**，
	// 只订阅等于挂死事件。真实业务入口必须显式接线：
	//   ① HybridSearch 起止 → search start/end
	//   ② 文档工作流起草/送审 → drafting / waiting_approval
	must(container.Invoke(func(
		kbs interfaces.KnowledgeBaseService, presence *service.TeamPresenceAggregator,
	) {
		service.WireOfficePresenceReporter(kbs, presence)
	}))
	must(container.Invoke(func(
		docSvc service.DocWorkflowWiringTarget, presence *service.TeamPresenceAggregator,
	) {
		service.WireDocWorkflowPresenceReporter(docSvc, presence)
	}))
	// 任务181/A92：上级交互指令。仓储只追加、服务无改删入口。
	must(container.Provide(repository.NewSupervisorDirectiveRepository))
	must(container.Provide(service.NewSupervisorDirectiveServiceForContainer))
	// handler 收接口：包一层适配工厂（与门户/过期策略同一写法）。
	must(container.Provide(func(s *service.SupervisorDirectiveService) *handler.SupervisorDirectiveHandler {
		return handler.NewSupervisorDirectiveHandler(s)
	}))
	// 限流复用既有 ratelimit 滑窗：单用户每分钟 20 条发令，超出 429。
	must(container.Invoke(func(
		svc *service.SupervisorDirectiveService, redisClient *redis.Client,
	) {
		svc.WithDirectiveRateLimiter(ratelimit.New(redisClient, "directive:send", time.Minute, ""))
	}))
	// 任务180↔181 联动：
	//   ① 态势里真实回填待确认批示数（否则 3D 角标永远是 0）；
	//   ② 指令流转触发 SSE 刷新（角标变琥珀/翻绿）。
	must(container.Invoke(func(
		office *service.OfficeCollaborationService, directives *service.SupervisorDirectiveService,
	) {
		office.WithOfficePendingDirectiveCounter(directives)
	}))
	// 任务181/A92 返工 P1-5②：IM 批示卡的**投递**通道 + 回调业务处理器。
	//   - 投递：composite = 站内 SSE + IM（无渠道/无凭据时 IM 侧静默跳过，
	//     不阻断发令主流程）；
	//   - 回调：IMApprovalCardService 拿到指令服务，把已验签回执推进状态机
	//     （验签/防重放仍由 HandleCallback 负责，不在指令服务里重写一遍）。
	must(container.Invoke(func(
		cardSvc *service.IMApprovalCardService,
		directives *service.SupervisorDirectiveService,
		presence *service.TeamPresenceAggregator,
	) {
		cardSvc.WithDirectiveService(directives)
		directives.WithDirectiveNotifier(service.NewCompositeDirectiveNotifier(
			service.NewSSEDirectiveNotifier(presence),
			service.NewDirectiveIMNotifier(cardSvc),
		))
	}))
	// 任务194/A105：AI 指令的在线校验、目标校验与执行器装配。
	// 全部走强类型窄接口：DirectiveOnlineChecker / DirectiveAITargetValidator / DirectiveAIExecutor。
	must(container.Provide(service.NewOfficeAITargetValidator))
	must(container.Provide(service.NewRealDirectiveAIExecutorForContainer))
	must(container.Invoke(func(
		directives *service.SupervisorDirectiveService,
		presence *service.TeamPresenceAggregator,
		validator *service.OfficeAITargetValidator,
		executor *service.RealDirectiveAIExecutor,
	) {
		directives.WithDirectiveOnlineChecker(presence)
		directives.WithDirectivePresenceNotifier(presence)
		directives.WithDirectiveAITargetValidator(validator)
		directives.WithDirectiveAIExecutor(executor)
	}))
	must(container.Provide(handler.NewOrganizationHandler))
	must(container.Provide(handler.NewMemoryHandler))
	must(container.Provide(handler.NewAutomationHandler))
	// 企业平台（TierSpec-ZCode 阶段1）：分层知识库管理后台（新增，见 docs/specs/）
	must(container.Provide(service.NewKBTierAdminService))
	must(container.Provide(service.NewMemoryArbitrationService))
	must(container.Provide(service.NewFeedbackService))
	must(container.Provide(service.NewExternalIdentityService))
	must(container.Invoke(func(
		svc *service.ExternalIdentityService,
		users interfaces.UserRepository,
		audit interfaces.AuditLogService,
	) {
		svc.WithUserRepository(users).WithAuditService(audit)
	}))
	must(container.Provide(service.NewUsageDepartmentService))
	must(container.Invoke(func(svc *service.UsageDepartmentService, tenants interfaces.TenantService) {
		svc.SetTenantService(tenants)
	}))
	must(container.Provide(handler.NewKBTierAdminHandler))
	must(container.Provide(handler.NewOperationsStatsHandler))
	// 任务149/A75 + 阶段10 任务201-202：运营看板（4 视图 + 跨表轨迹时间线 + 成果核算 + 知识盲区榜）。
	must(container.Provide(repository.NewOpsRepository))
	must(container.Provide(repository.NewOpsAnalyticsRepository))
	must(container.Provide(service.NewOpsService))
	must(container.Provide(handler.NewOpsHandler))
	must(container.Invoke(func(
		opsSvc *service.OpsService,
		analyticsRepo *repository.OpsAnalyticsRepository,
		db *gorm.DB,
		auditSvc interfaces.AuditLogService,
		statsHandler *handler.OperationsStatsHandler,
	) {
		if opsSvc != nil {
			opsSvc.SetAnalyticsRepository(analyticsRepo)
			if db != nil {
				opsSvc.SetKnowledgeQualityRepository(repository.NewKnowledgeQualityRepository(db))
			}
			opsSvc.SetAuditService(auditSvc)
			if statsHandler != nil {
				statsHandler.SetOpsService(opsSvc)
			}
		}
	}))
	must(container.Provide(handler.NewEphemeralFileHandler))
	must(container.Provide(handler.NewMemoryArbitrationHandler))
	must(container.Provide(handler.NewFeedbackHandler))
	must(container.Provide(handler.NewExternalIdentityHandler))
	must(container.Provide(handler.NewSessionHistoryHandler))
	must(container.Provide(handler.NewToolTierHandler))
	// 任务154/A80：三级提示词模板库与部门可配首页场景卡（双库迁移 000166/000072）。
	// 权限不能只靠路由层角色守卫：同一端点下公司级要公司管理员、部门级要该部门
	// 管理员、个人级任何员工都行，真正的 403 由 service 按 scope 判定。
	must(container.Provide(repository.NewPromptTemplateRepository))
	must(container.Provide(repository.NewWorkspaceScenarioCardRepository))
	must(container.Provide(service.NewPromptTemplateService))
	must(container.Provide(handler.NewPromptTemplateHandler))

	// 任务155/A81：FinOps 月度预算配额、80% 一次性预警与 100% 告警/降级/阻断（双库迁移 000168/000074）。
	must(container.Provide(repository.NewBudgetQuotaRepository))
	must(container.Provide(service.NewBudgetQuotaService))
	must(container.Provide(handler.NewBudgetQuotaHandler))
	must(container.Invoke(func(
		budgetSvc *service.BudgetQuotaService,
		redisClient *redis.Client,
		recorderHook service.UsageRecordedHook,
		chatRec *service.ChatRecordingService,
		modelBudget service.ModelBudgetTarget,
		sessionBudget service.SessionBudgetTarget,
		marketingTarget service.WiredMarketingService,
		sessHandler *session.Handler,
		cleaner interfaces.ResourceCleaner,
	) {
		if budgetSvc == nil {
			return
		}
		budgetSvc.SetRedisClient(redisClient)
		// 任务 174 批 1：全部改为编译期接口直调，签名不匹配即无法编译，
		// 彻底消除 SetBudgetService / SetOnRecorded 静默失效隐患。
		recorderHook.SetOnRecorded(budgetSvc.RecordUsageDelta)
		chatRec.SetOnRecorded(budgetSvc.RecordUsageDelta)
		modelBudget.SetBudgetService(budgetSvc)
		sessionBudget.SetBudgetService(budgetSvc)
		if marketingTarget != nil {
			marketingTarget.SetBudgetService(budgetSvc)
		}
		if sessHandler != nil {
			sessHandler.SetBudgetService(budgetSvc)
		}
		if cleaner != nil {
			cleaner.RegisterWithName("BudgetQuotaService", budgetSvc.Close)
		}
	}))

	// S4: 将 PromptVersionService 通过编译期窄接口注入 sessionService，启用 A/B 分割。
	must(container.Invoke(func(
		pvs *service.AgentPromptVersionService,
		sessionTarget service.SessionWorkspaceCleanerTarget,
		settingSvc interfaces.SystemSettingService,
		auditSvc interfaces.AuditLogService,
	) {
		sessionTarget.SetPromptVersionService(pvs)
		sessionTarget.SetGuardrailDependencies(settingSvc, auditSvc)
	}))
	// S3: 为 TenantHandler 注入 CustomAgentService，在创建/更新 API Key 时校验 agent_ids 归属。
	must(container.Invoke(func(th *handler.TenantHandler, agentSvc interfaces.CustomAgentService) {
		if th != nil {
			th.SetCustomAgentService(agentSvc)
		}
	}))
	// S1 + GAP-1/2/3: 在 BudgetQuotaService 等治理依赖注册完成后统一完成工作流依赖接线并启动调度器，防止 dig Invoke 顺序 panic。
	must(container.Invoke(func(
		wf *service.AgentWorkflowService,
		sched *service.AgentWorkflowScheduler,
		budgetSvc *service.BudgetQuotaService,
		pvs *service.AgentPromptVersionService,
		gate *service.ReleaseGateChecker,
		customAgentSvc interfaces.CustomAgentService,
		sessionSvc interfaces.SessionService,
		agentShareSvc interfaces.AgentShareService,
		evalS2 *service.EvalS2Service,
		tenantSvc interfaces.TenantService,
		userSvc interfaces.UserService,
		memberSvc interfaces.TenantMemberService,
		settingSvc interfaces.SystemSettingService,
		sandboxResolver sandbox.TenantSandboxResolver,
		sandboxCfgRepo repository.TenantSandboxConfigRepository,
		sandboxPolicy service.WorkspaceSandboxPolicy,
		hostSandbox service.HostSandboxManager,
		imCards *service.IMApprovalCardService,
		directives *service.SupervisorDirectiveService,
		redisClient *redis.Client,
	) {
		if budgetSvc != nil {
			wf.SetBudgetService(budgetSvc)
		}
		if pvs != nil {
			pvs.SetReleaseGate(gate)
			wf.SetPromptVersionService(pvs)
		}
		service.WireCustomAgentReleaseGate(customAgentSvc, gate)
		wf.SetReleaseGate(gate)
		wf.SetSubAgentRunner(service.NewSessionWorkflowSubAgentRunner(sessionSvc))
		wf.SetAgentShareService(agentShareSvc)
		if evalS2 != nil {
			evalS2.SetWorkflowRunner(wf)
		}
		wf.SetTenantService(tenantSvc)
		wf.SetIdentityValidators(userSvc, memberSvc)
		wf.SetSystemSettingService(settingSvc)
		wf.SetCodeRunner(service.NewTenantSandboxWorkflowCodeRunner(
			sandboxResolver, sandboxCfgRepo, sandboxPolicy, hostSandbox,
		))
		if imCards != nil {
			wf.SetIMApprovalDispatcher(imCards)
			imCards.WithAgentWorkflowService(wf)
		}
		if sched != nil {
			sched.SetRedisClient(redisClient)
			if directives != nil {
				sched.SetDirectiveReaper(directives)
			}
		}
	}))
	must(container.Invoke(startAgentWorkflowScheduler))

	// 任务156/A82：知识质量运营治理——零命中巡检与点踩转 FAQ 的依赖接线。
	must(container.Provide(repository.NewKnowledgeQualityRepository))
	must(container.Provide(service.NewKnowledgeQualityService))
	must(container.Provide(handler.NewKnowledgeQualityHandler))
	must(container.Invoke(func(
		h *handler.KnowledgeQualityHandler,
		runner *service.KnowledgeExpiryRunner,
	) {
		// 手动触发端点复用同一个 runner（每日 ticker 与手动触发共享去重标记）。
		h.WithExpiryRunner(runner)
	}))
	must(container.Invoke(func(
		feedbackSvc *service.FeedbackService,
		kbs interfaces.KnowledgeBaseService,
		knowledges interfaces.KnowledgeService,
		audit interfaces.AuditLogService,
		tenants interfaces.TenantRepository,
	) {
		// 写权限校验用知识库服务自己实现的 A32 层级判定（kb_write_tier.go），
		// 保证「转 FAQ」与 HTTP 写路由走同一把尺子。
		var writeTier service.KBTierWriteChecker
		if checker, ok := kbs.(service.KBTierWriteChecker); ok {
			writeTier = checker
		}
		// tenants 用于判定公司根管理员：治理队列/转 FAQ 只对公司管理员开放，
		// 部门管理员在自己的子租户里也是 admin，路由守卫挡不住。
		// grantWriter 让 CreateFAQEntry 的 RequireKBWrite 拿到写 grant（转 FAQ
		// 是服务层直调，不经过 KBAccess 中间件）。
		feedbackSvc.WithPromoteFaqDeps(kbs, knowledges, writeTier, audit, tenants,
			service.NewKBTaskWriteGranter())
	}))

	// Data source handler
	must(container.Provide(handler.NewDataSourceHandler))
	// Wiki page handler
	must(container.Provide(handler.NewWikiPageHandler))
	// IM integration
	// 任务204 P1-1 & P0-1：必须在 registerIMService（LoadAndStartChannels 启动长连接协程）之前
	// 装配零信任身份桥、审计日志与知识库层级写门，杜绝启动窗口期 Fail-Open 与并发竞态。
	logger.Debugf(ctx, "[Container] Registering IM integration...")
	must(container.Provide(imPkg.NewService))
	must(container.Invoke(func(
		svc *imPkg.Service,
		identities interfaces.ExternalIdentityRepository,
		users interfaces.UserRepository,
		members interfaces.TenantMemberRepository,
		tenants interfaces.TenantRepository,
		settings interfaces.SystemSettingService,
		audit interfaces.AuditLogService,
		kbs interfaces.KnowledgeBaseService,
	) {
		svc.SetIdentityBridge(imPkg.NewEnterpriseIdentityBridge(identities, users, members, tenants, settings))
		svc.SetAuditLogger(audit)
		if checker, ok := kbs.(service.KBTierWriteChecker); ok {
			svc.SetKBWriteChecker(checker)
		}
	}))
	must(container.Invoke(registerIMService))
	must(container.Provide(handler.NewIMHandler))
	must(container.Provide(handler.NewEmbedChannelHandler))
	must(container.Provide(handler.NewMCPEndpointHandler))
	must(container.Provide(handler.NewWeKnoraCloudHandler))
	logger.Debugf(ctx, "[Container] HTTP handlers registered")

	// Wire the chat package's local image resolver so multimodal chat can read
	// local:// images that live under a tenant's configured storage PathPrefix
	// (which is not encoded in the local:// URL).
	must(container.Invoke(registerChatLocalImageResolver))

}
