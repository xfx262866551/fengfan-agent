package container

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
	"go.uber.org/dig"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	chatpipeline "github.com/Tencent/WeKnora/internal/application/service/chat_pipeline"
	"github.com/Tencent/WeKnora/internal/application/service/sandboxalloc"
	"github.com/Tencent/WeKnora/internal/authrevocation"
	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/mcp"
	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/router"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// registerGovernanceModule wires the PhaseGovernance lifecycle module: chat pipeline, data sources, governance, workflow, budget and approval wiring.
// The body was moved verbatim from BuildContainer (P3-03); statement order
// inside the module is significant because dig Invoke calls require every
// provider they reach to be registered earlier.
func registerGovernanceModule(container *dig.Container, env *buildEnv) {
	ctx := env.ctx
	// Chat pipeline components for processing chat requests
	logger.Debugf(ctx, "[Container] Registering chat pipeline plugins...")

	// Data source sync framework
	logger.Debugf(ctx, "[Container] Registering data source sync framework...")
	must(container.Provide(initConnectorRegistry))
	must(container.Provide(datasource.NewScheduler))
	must(container.Provide(service.NewDataSourceService))
	must(container.Invoke(startDataSourceScheduler))
	logger.Debugf(ctx, "[Container] Data source sync framework registered")
	must(container.Invoke(startAuditLogRetention))
	// 企业分层门接线（新增，见 design.md D1 修订三）
	must(container.Invoke(func(
		svc interfaces.KnowledgeBaseService,
		db *gorm.DB,
		kbShareService interfaces.KBShareService,
		audit interfaces.AuditLogService,
		settings interfaces.SystemSettingService,
		memberService interfaces.TenantMemberService,
	) {
		// 任务59/A60：第 5 参传入 memberService，供停用部门冻结的公司管理者例外判定。
		service.WireEnterpriseTierGate(svc, db, kbShareService, audit, memberService)
		// 任务60/A53：建库层级按身份白名单（design D4，enterprise.org_structure 开关控制）。
		service.WireEnterpriseKBHierarchyGate(svc, db, settings, memberService)
		// 任务35/A35：agent 检索范围由权限计算的开关（默认开，可回滚）。
		service.WireEnterpriseAgentScope(svc, settings)
		// 任务33/A32：层级写权限判定开关（默认开，关闭回到创建人 OR Admin+）。
		service.WireEnterpriseTierWriteGate(svc, settings)
	}))
	// 任务176/A87：把实体别名扩容器与 enterprise.graph_hybrid_retrieval 开关
	// 接到检索链路。开关默认关闭，关闭时检索行为与任务 175 基线一致。
	//
	// 直接调用导出的 wire 函数（内部是具体类型断言），不使用匿名接口断言，
	// 符合任务174 的容器装配契约。
	must(container.Invoke(func(
		svc interfaces.KnowledgeBaseService,
		aliases *service.EntityAliasService,
		settings interfaces.SystemSettingService,
	) {
		service.WireEntityAliasExpansion(svc, aliases, settings)
	}))
	// 任务36/A36：把个人额度台账接到知识库/知识服务（上传拦截 + 解析/删除记账）。
	must(container.Invoke(func(
		kbSvc interfaces.KnowledgeBaseService,
		knowledgeSvc interfaces.KnowledgeService,
		quota service.UserStorageQuotaService,
	) {
		service.WireUserStorageQuota(kbSvc, knowledgeSvc, quota)
	}))
	logger.Debugf(ctx, "[Container] Audit log retention runner registered")
	// 工具调用审计（任务20/A10）：把 audit 接到 agent 的工具注册表上。
	// agentService 的构造参数已达 24 个，故用 wire 函数注入而非再扩签名。
	must(container.Invoke(func(svc interfaces.AgentService, audit interfaces.AuditLogService) {
		service.WireAgentAudit(svc, audit)
	}))
	// P1-1：无沙箱或内置工具直接落盘产物时，确保 ResourceCatalog 接入以绑定消息归属。
	must(container.Invoke(func(svc interfaces.AgentService, catalog interfaces.ResourceCatalog) {
		service.WireAgentResourceCatalog(svc, catalog)
	}))
	must(container.Provide(service.NewHousekeepingService))
	must(container.Invoke(startHousekeepingService))
	logger.Debugf(ctx, "[Container] Knowledge housekeeping runner registered")
	// 企业计量/无答案登记（A9/A11）：在 chat pipeline 插件构造前注册端口，
	// 供 ChatCompletion/ChatCompletionStream 注入（见 service/chat_pipeline/recording.go）。
	must(container.Provide(service.NewChatRecordingService))
	must(container.Provide(func(s *service.ChatRecordingService) chatpipeline.RecordingPort {
		return s
	}))
	must(container.Invoke(func(s *service.ChatRecordingService, models interfaces.ModelService) {
		s.SetPricingSource(models)
	}))
	// 外部数据源（阶段3 任务31-35）：仓储 → 服务 → handler。
	// 服务层在未配 SYSTEM_AES_KEY 时会在创建时明确报错，而不是存明文。
	must(container.Provide(repository.NewExternalDataSourceRepository))
	must(container.Provide(repository.NewExternalDBSchemaRepository))
	must(container.Provide(service.NewExternalDataSourceService))
	must(container.Provide(handler.NewExternalDataSourceHandler))
	// 文档工作流（阶段2）：起草/人审/下发。「未审不得下发」由 service 强制。
	must(container.Provide(repository.NewDocumentWorkflowRepository))
	must(container.Provide(service.NewDocumentWorkflowServiceForContainer))
	must(container.Provide(handler.NewDocumentWorkflowHandler))
	// 任务116/A67①②：submit_document_workflow 工具接到 agent（服务为 nil
	// 或功能未注入时工具不注册）。
	must(container.Invoke(func(
		svc interfaces.AgentService,
		dw service.DocumentWorkflowService,
		dwWiring service.DocWorkflowWiringTarget,
		settingSvc interfaces.SystemSettingService,
	) {
		service.WireDocumentWorkflows(svc, dw)
		dwWiring.SetSystemSettings(settingSvc)
	}))
	// 营销工具组（阶段2）：提示词增强 + 出图（图像端点走环境变量）。
	// 品牌规范检索复用 KB 服务的混合检索（窄接口，省得 handler 依赖整个 KB 服务）。
	must(container.Provide(func(kb interfaces.KnowledgeBaseService) service.MarketingBrandSearcher {
		return kb
	}))
	must(container.Provide(func(
		models interfaces.ModelService,
		audit interfaces.AuditLogService,
		brand service.MarketingBrandSearcher,
		usageRecorder pool.UsageRecorder,
		pools repository.ModelPoolRepository,
		modelRepo interfaces.ModelRepository,
		tenants interfaces.TenantService,
		health pool.HealthStore,
		alerter pool.Alerter,
	) (service.MarketingService, service.WiredMarketingService) {
		svc := service.NewWiredMarketingService(models, audit, brand)
		// 任务149：出图计量（marketing_image，unit_count = 张数）复用同一个 recorder，
		// 因此单价源已经由 ModelService 回填过。
		svc.SetMetering(usageRecorder)
		// 任务152/P0-4：注入共享 HealthStore、Alerter 与实时池仓储，避免启动一次性快照后与库脱节。
		svc.SetImagePoolSupport(pools, modelRepo, tenants, health, alerter)
		return svc, svc
	}))
	must(container.Provide(handler.NewMarketingHandler))

	// S4: Prompt 版本管理与 A/B 测试（编译期强类型注入，零运行期类型断言）。
	must(container.Provide(repository.NewAgentPromptVersionRepository))
	must(container.Provide(service.NewDBAgentPromptStore))
	must(container.Provide(func(
		repo *repository.AgentPromptVersionRepository,
		store service.AgentServiceForPrompt,
		auditSvc interfaces.AuditLogService,
	) *service.AgentPromptVersionService {
		pvs := service.NewAgentPromptVersionService(repo, store)
		pvs.SetAuditService(auditSvc)
		return pvs
	}))
	must(container.Provide(handler.NewAgentPromptVersionHandler))

	// S3: Agent API 对外发布（OpenAI 兼容补全 + 用量统计 + 阶段 1c 安全护栏下沉 + 阶段C原生 Tool-Calling）
	must(container.Provide(repository.NewAPIKeyUsageRepository))
	must(container.Provide(func(
		sessionSvc interfaces.SessionService,
		messageSvc interfaces.MessageService,
		agentSvc interfaces.CustomAgentService,
		tenantSvc interfaces.TenantService,
		modelSvc interfaces.ModelService,
		pvs *service.AgentPromptVersionService,
		settingSvc interfaces.SystemSettingService,
		auditSvc interfaces.AuditLogService,
	) *service.SimpleChatService {
		scs := service.NewSimpleChatService(sessionSvc, messageSvc, agentSvc, tenantSvc)
		scs.SetGuardrails(settingSvc, auditSvc)
		scs.WithModelService(modelSvc)
		scs.WithPromptVersionService(pvs)
		return scs
	}))
	must(container.Invoke(func(auditSvc interfaces.AuditLogService, redisClient *redis.Client) {
		mcp.SetGovernanceAuditSink(auditSvc)
		mcp.SetGovernanceRedisClient(redisClient)
	}))
	// 任务218/A124：企业云文档增量连接器与文档级细粒度 ACL 镜像守卫。
	must(container.Provide(repository.NewCloudConnectorRepository))
	must(container.Provide(func(
		repo *repository.CloudConnectorRepository,
		kbRepo interfaces.KnowledgeBaseRepository,
		kgRepo interfaces.KnowledgeRepository,
		memberSvc interfaces.TenantMemberService,
		tenantSvc interfaces.TenantService,
		extRepo interfaces.ExternalIdentityRepository,
		kgSvc interfaces.KnowledgeService,
		auditSvc interfaces.AuditLogService,
	) *service.CloudConnectorService {
		svc := service.NewCloudConnectorService(repo, kbRepo, memberSvc, tenantSvc, auditSvc)
		svc.WithKnowledgeRepository(kgRepo)
		svc.WithExternalIdentityReader(extRepo)
		svc.WithDocumentWriter(kgSvc)
		return svc
	}))
	must(container.Provide(handler.NewCloudConnectorHandler))
	must(container.Provide(service.NewCloudConnectorSchedulerForContainer))
	must(container.Invoke(startCloudConnectorScheduler))
	must(container.Invoke(func(
		kbSvc interfaces.KnowledgeBaseService,
		kgSvc interfaces.KnowledgeService,
		chunkSvc interfaces.ChunkService,
		wikiSvc interfaces.WikiPageService,
		graphSvc interfaces.GraphSearchService,
		shareSvc interfaces.AgentShareService,
		tenantRepo interfaces.TenantRepository,
		cloudSvc *service.CloudConnectorService,
	) {
		service.WireKnowledgeBaseDocumentACL(kbSvc, cloudSvc)
		service.WireKnowledgeServiceDocumentACL(kgSvc, cloudSvc)
		service.WireChunkServiceDocumentACL(chunkSvc, cloudSvc)
		service.WireWikiPageServiceDocumentACL(wikiSvc, cloudSvc)
		service.WireGraphSearchDocumentACL(graphSvc, cloudSvc)
		service.WireAgentShareTenantRepository(shareSvc, tenantRepo)
	}))
	must(container.Provide(func(
		scs *service.SimpleChatService,
		usageRepo *repository.APIKeyUsageRepository,
		apiKeySvc interfaces.TenantAPIKeyService,
		agentSvc interfaces.CustomAgentService,
	) *handler.OpenAIChatHandler {
		return handler.NewOpenAIChatHandler(scs, usageRepo, apiKeySvc, agentSvc)
	}))

	// 营销出图 tool（阶段2a 任务77/A68①）：把出图服务接到 agent 工具注册表。
	// 未配 MARKETING_IMAGE_BASE_URL 的部署，agent 里勾了也不会注册。
	must(container.Invoke(func(svc interfaces.AgentService, m service.MarketingService) {
		service.WireMarketingImage(svc, m)
	}))
	// 钉钉扫码登录（M1 任务10 / A6）：此前 DingTalkSSOService 只被单测
	// 构造过，既没有容器装配也没有路由——功能从未上线。
	// 未配 DINGTALK_APP_KEY/SECRET 时返回 nil，路由不注册（fail-safe）。
	must(container.Provide(func(
		users interfaces.UserService,
		tenants interfaces.TenantService,
		identities interfaces.ExternalIdentityRepository,
		extSvc *service.ExternalIdentityService,
		audit interfaces.AuditLogService,
	) *handler.DingTalkSSOHandler {
		sso := service.NewDingTalkSSOServiceFromDeps(users, tenants, identities)
		if sso == nil {
			logger.Infof(context.Background(),
				"[dingtalk-sso] DINGTALK_APP_KEY/SECRET not configured; scan-code login disabled")
			return nil
		}
		sso.WithExternalIdentityService(extSvc)
		// 任务188 返工(P1-6②)：离职拒签发时写 auth.sso_denied_inactive 审计
		// （与飞书/企微同口径）。
		sso.WithIMSSOAuditSink(service.NewIMSSOAuditSink(audit))
		return handler.NewDingTalkSSOHandler(sso)
	}))
	// 飞书 / 企业微信扫码登录（任务188/A99）：与钉钉同一套账号解析与安全门禁，
	// 只把"换码"这一步换成对应渠道的 exchanger。
	//
	// **一个 provider 返回命名结果结构体**：两个渠道的 handler 是同一个类型，
	// dig 不允许同一类型有两个 provider（会 panic "already provided"）。
	// 用 `IMSSOHandlers` 聚合后，路由装配按字段取用，语义也更清楚。
	//
	// 未配凭据的渠道返回 nil handler：该渠道只注册 config（enabled:false），
	// 授权/回调端点 404（fail-safe），与钉钉的策略一致。
	// 审计 sink 用命名窄接口 service.NewIMSSOAuditSink 装配，
	// container.go 里不出现任何匿名接口断言（任务174 契约）。
	must(container.Provide(func(
		users interfaces.UserService,
		tenants interfaces.TenantService,
		identities interfaces.ExternalIdentityRepository,
		extSvc *service.ExternalIdentityService,
		audit interfaces.AuditLogService,
	) router.IMSSOHandlerSet {
		build := func(provider string) *handler.IMSSOHandler {
			var exchanger service.IMSSOExchanger
			switch provider {
			case service.IMProviderFeishu:
				exchanger = service.NewFeishuSSOClientFromEnv()
				if exchanger == nil {
					logger.Infof(context.Background(),
						"[feishu-sso] %s/%s not configured; feishu scan-code login disabled",
						service.FeishuAppIDEnv, service.FeishuAppSecretEnv)
				}
			case service.IMProviderWeCom:
				exchanger = service.NewWeComSSOClientFromEnv()
				if exchanger == nil {
					logger.Infof(context.Background(),
						"[wecom-sso] %s/%s/%s not configured; wecom scan-code login disabled",
						service.WeComCorpIDEnv, service.WeComAgentIDEnv, service.WeComAppSecretEnv)
				}
			}
			// 任务188 返工(P1-6①)：未配置时**不能返回 nil**。
			//
			// RegisterIMSSORoutes 用 `provider == ""` 判断"这个渠道不该注册"，
			// 而 nil handler 的 Provider() 恰好返回空串——于是未配置渠道连
			// `/config` 都不注册，前端拿到 404，无法区分"未启用"与"路由不存在"
			// （:18081 实测复现）。
			//
			// 传一个"带渠道名但没有 sso 实现"的 handler：Enabled() 为 false，
			// 路由层只注册 `GET /config` 并固定返回 200 {enabled:false}，
			// 授权/回调/绑定端点依旧 404（fail-safe 不变）。
			if exchanger == nil {
				return handler.NewIMSSOHandler(provider, nil)
			}
			sso := service.NewIMSSOServiceFromDeps(users, tenants, identities, exchanger)
			if sso == nil {
				return handler.NewIMSSOHandler(provider, nil)
			}
			sso.WithExternalIdentityService(extSvc)
			sso.WithAuditSink(service.NewIMSSOAuditSink(audit))
			return handler.NewIMSSOHandler(provider, sso)
		}
		return router.IMSSOHandlerSet{
			Feishu: build(service.IMProviderFeishu),
			WeCom:  build(service.IMProviderWeCom),
		}
	}))
	// 外部库 NL2SQL 查询（阶段3 任务40）：需要 chat 模型生成 SQL。
	// 没有可用 chat 模型时不注入 runner —— 工具就不出现，而不是出现后必失败。
	must(container.Provide(func(
		dsRepo repository.ExternalDataSourceRepository,
		schemaRepo repository.ExternalDBSchemaRepository,
		models interfaces.ModelService,
		audit interfaces.AuditLogService,
		tenants interfaces.TenantService,
	) *service.ExternalDBQueryService {
		// 模型在每次调用时按本次运行的 modelID 解析（见 NewTenantLLMSQLGenerator）：
		// 多租户下没有"全局默认模型"这回事。
		// 任务114/A25：tenants 用于把数据源/白名单解析到公司根租户名下。
		return service.NewExternalDBQueryService(
			dsRepo, schemaRepo, service.NewTenantLLMSQLGenerator(models), audit, tenants)
	}))
	must(container.Invoke(func(svc interfaces.AgentService, q *service.ExternalDBQueryService) {
		service.WireExternalDBQuery(svc, q)
	}))
	// 任务130/A72②：Agent 回合轨迹记录器（工具调用序列/耗时/重试）。
	// 与 audit_logs 分开，仅记录工具名与脱敏摘要，不落原文。
	must(container.Invoke(func(svc interfaces.AgentService, db *gorm.DB) {
		service.WireAgentTrajectory(
			svc, service.NewAgentTrajectoryRecorder(repository.NewAgentTrajectoryRepository(db)))
	}))
	// 任务124：Query Playground 端点复用同一条 NL2SQL 链路（nil 时端点 503）。
	must(container.Invoke(func(
		svc *handler.ExternalDataSourceHandler,
		q *service.ExternalDBQueryService,
		models interfaces.ModelService,
	) {
		svc.WireQuery(q)
		svc.WireModels(models)
	}))
	// 阶段3 任务42/43：自动化执行外部库查询 + IM 推送。
	// dig 不会把具体类型自动绑定到接口，这里显式做两个绑定；
	// pusher 的域名白名单/超时在 service 内部实现（见 automation_push.go）。
	must(container.Provide(func(q *service.ExternalDBQueryService) service.AutomationDBQueryRunner {
		return q
	}))
	must(container.Provide(func(q *service.ExternalDBQueryService) service.WorkflowExternalDBRunner {
		return q
	}))
	// S1: 可视化 Agent 工作流编排器（DAG 协调器 + 12 类节点执行器 + Cron 调度 + 内置工具）。
	must(container.Provide(repository.NewAgentWorkflowRepository))
	must(container.Provide(service.NewAgentWorkflowService))
	must(container.Provide(service.NewAgentWorkflowScheduler))
	must(container.Provide(handler.NewAgentWorkflowHandler))
	must(container.Invoke(func(svc interfaces.AgentService, wf *service.AgentWorkflowService) {
		service.WireAgentWorkflows(svc, wf)
	}))
	must(container.Provide(func() service.AutomationPusher {
		return service.NewAutomationWebhookPusher()
	}))
	// 会话级临时文件（A20）：store + docreader 解析适配 + 服务 + pipeline 上下文端口。
	must(container.Provide(repository.NewEphemeralFileStore))
	must(container.Provide(func(store *repository.EphemeralFileStore) service.EphemeralFileStore {
		return store
	}))
	must(container.Provide(func(reader interfaces.DocumentReader) service.FileContentParser {
		return service.NewDocReaderFileParser(reader)
	}))
	must(container.Provide(service.NewEphemeralFileService))
	must(container.Provide(func(s *service.EphemeralFileService) chatpipeline.EphemeralContextSource {
		return s
	}))
	// 留存清理 runner（A15 会话消息 180 天 + A20 临时文件 TTL + A3 授权过期
	// + 任务165/A56 借调/分享授权到期主动结算，每日一次）。
	must(container.Provide(service.NewSessionHistoryService))
	must(container.Provide(service.NewEnterpriseRetentionRunner))
	// 注意：wireEnterpriseRetentionGrantSettler 依赖 interfaces.KBBorrowService，
	// 而那一条 Provider 在本函数靠后（与 KBBorrowService 的其他消费者同处）。
	// Invoke 必须排在它之后，否则 dig 解析期直接 panic（missing type），服务起不来。
	// 因此 wire/start 两个 Invoke 都放在 NewKBBorrowService 注册之后。
	// 审批提醒 runner（任务5：24h 提醒 / 72h 升级；30 分钟一轮）。
	// 通知器会真的解析"KB 所属租户的 owner/admin"作为收件人；
	// 渠道投递暂用日志实现（IM 企业应用未接入），日志里标明 deliver=false，
	// 不假装已送达。接入渠道时只需替换 ChannelKBAccssNotifier 的 sender。
	//
	// 任务165/A56：该 runner 扫的 kb_access_requests 已按 PRD 8-47 停用，
	// 组织架构开启后每 30 分钟只会查到空表并打 deliver=false 的空转日志。
	// 注入 organization 开关后，组织架构模式下本轮直接跳过。
	must(container.Provide(func(
		repo interfaces.KBAccessRequestRepository,
		members interfaces.TenantMemberService,
		settings interfaces.SystemSettingService,
		rdb *redis.Client,
	) *service.KBAccssReminderRunner {
		notifier := service.NewChannelKBAccssNotifier(
			service.NewMemberApproverResolver(members),
			service.LogReminderSender{},
		)
		return service.NewKBAccssReminderRunner(repo, notifier).
			WithRedisClient(rdb).
			WithOrgStructureChecker(func(ctx context.Context) bool {
				return service.OrgStructureEnabled(ctx, settings)
			})
	}))
	must(container.Invoke(startKBAccessReminder))
	// 任务156/A82：文档有效期每日扫描（过期 + 7 天内到期，只提醒不删除）。
	// 注入真实 NotificationService 与可选 IM 告警通道（任务156 审计 P1-2）。
	must(container.Provide(repository.NewKnowledgeExpiryRepository))
	must(container.Provide(func(
		repo interfaces.KnowledgeExpiryRepository,
		members interfaces.TenantMemberService,
		notices *service.NotificationService,
		tenants interfaces.TenantRepository,
		rdb *redis.Client,
	) *service.KnowledgeExpiryRunner {
		resolver := service.NewMemberApproverResolver(members)
		notifier := service.NewNotificationExpiryNotifier(
			notices,
			resolver,
			tenants,
			service.NewDefaultExpiryIMAlerter(),
		)
		return service.NewKnowledgeExpiryRunner(repo, notifier, resolver).WithRedisClient(rdb)
	}))
	must(container.Invoke(startKnowledgeExpiryScan))
	// 任务184/A95：在任何目录 runner 启动前注入组织/成员变更通知面。
	// 全部走命名窄接口，零匿名接口断言；每个用户动作只由一个服务广播。
	must(container.Invoke(func(
		tenant service.TenantOfficeChangeTarget,
		member service.MemberOfficeChangeTarget,
		lifecycle service.LifecycleOfficeChangeTarget,
		org service.OrgOfficeChangeTarget,
		tenantRepo interfaces.TenantRepository,
		presence *service.TeamPresenceAggregator,
	) {
		tenant.SetOrgChangeNotifier(presence)
		member.SetOrgChangeNotifier(presence)
		member.SetCompanyRootTenantResolver(tenantRepo)
		lifecycle.SetOrgChangeNotifier(presence)
		org.SetOrgChangeNotifier(presence)
	}))
	// 钉钉通讯录同步（任务6）：只装配同步器与事件回调目标，**不再启动
	// 独立的 `DingTalkDirectorySyncRunner`**（任务189 返工 P1-5①）。
	//
	// 原因：泛化的 `IMDirectorySyncRunner` 已经把钉钉纳入自己的 syncers
	// （见下方的三端装配），两个 runner 同时跑会对同一份组织每小时/每日
	// 各做一次全量对账：写竞争 + 重复 org_changed 广播，而且旧 runner
	// **不具备**岗位回写与离职吊销，等于让钉钉走了一条弱化的同步路径。
	//
	// `NewDingTalkDirectorySyncRunner` 的函数与签名保留（既有单测与外部
	// 调用仍可用），只是容器不再实例化它。
	must(container.Provide(func(
		db *gorm.DB,
		users interfaces.UserService,
		identities interfaces.ExternalIdentityRepository,
		audit interfaces.AuditLogService,
		presence *service.TeamPresenceAggregator,
	) (service.DirectorySyncer, service.DirectoryOfficeChangeTarget) {
		client := service.NewDingTalkDirectoryClientFromEnv()
		if client == nil {
			return nil, nil
		}
		syncer, target := service.NewDingTalkDirectorySyncForContainer(db, client,
			service.NewDirectoryUserProvisioner(users, identities),
			service.NewDirectoryAuditSink(audit, nil))
		target.SetOrgChangeNotifier(presence)
		return syncer, target
	}))
	// 任务189/A100：三端 IM 组织同步（钉钉沿用上面的既有 runner；
	// 这里只装配飞书 / 企微，并把三者聚合给 status/trigger 与泛化 runner）。
	//
	// 装配纪律：
	//   - 每个渠道未配凭据时 syncer 为 nil（不放进 map），runner 与 status
	//     据此报告 configured=false；
	//   - 离职吊销用命名实现 NewIMDirectoryOffboardSink（容器零匿名断言）；
	//   - 岗位回写用 NewIMDirectoryProfileWriter（同一条 UPDATE 内做
	//     "仅在 general 时写分类"的判定）。
	must(container.Provide(func(
		db *gorm.DB,
		users interfaces.UserService,
		identities interfaces.ExternalIdentityRepository,
		audit interfaces.AuditLogService,
		presence *service.TeamPresenceAggregator,
		revocationStore *authrevocation.Store,
		rdb *redis.Client,
	) service.IMDirectorySyncers {
		provisioner := service.NewDirectoryUserProvisioner(users, identities)
		sink := service.NewDirectoryAuditSink(audit, nil)
		profileWriter := service.NewIMDirectoryProfileWriter(db)
		offboardSink := service.NewIMDirectoryOffboardSink(db, audit,
			func(ctx context.Context, userID string, revokedAt time.Time) error {
				if revocationStore == nil {
					return nil
				}
				return revocationStore.MarkRevoked(ctx, userID, revokedAt)
			})

		out := make(service.IMDirectorySyncers, 3)
		build := func(provider string, directory service.DingTalkDirectory) {
			if directory == nil {
				return
			}
			syncer, target, err := service.NewIMDirectorySyncForContainer(
				db, service.IMDirectorySource(provider), directory, provisioner, sink,
				profileWriter, offboardSink)
			if err != nil {
				logger.Warnf(context.Background(),
					"[im-directory] %s syncer not available: %v", provider, err)
				return
			}
			// target 与 syncer 是同一实例（构造函数返回两个视图），
			// 用 target 注入通知是为了避免 container.go 里出现匿名接口断言。
			syncer.WithRedisClient(rdb)
			target.SetOrgChangeNotifier(presence)
			out[provider] = syncer
		}
		if client := service.NewDingTalkDirectoryClientFromEnv(); client != nil {
			build(service.IMProviderDingTalk, client)
		}
		if client := service.NewFeishuDirectoryClientFromEnv(); client != nil {
			build(service.IMProviderFeishu, client)
		}
		if client := service.NewWeComDirectoryClientFromEnv(); client != nil {
			build(service.IMProviderWeCom, client)
		}
		logger.Infof(context.Background(),
			"[im-directory] configured providers: %d", len(out))
		return out
	}))
	// singleflight 必须先于 runner 注册：runner 在 runOnce 里与手动 trigger
	// 共用同一把渠道级互斥（返工 P1-5①），否则定时对账与"立即同步"会并发
	// 写同一批成员行、并把 org_changed 广播两次。
	must(container.Provide(func(syncers service.IMDirectorySyncers, rdb *redis.Client) *service.IMDirectorySyncSingleflight {
		return service.NewIMDirectorySyncSingleflight().WithRedisClient(rdb)
	}))
	must(container.Provide(func(
		syncers service.IMDirectorySyncers,
		singleflight *service.IMDirectorySyncSingleflight,
		rdb *redis.Client,
	) *service.IMDirectorySyncRunner {
		return service.NewIMDirectorySyncRunner(syncers).WithSingleflight(singleflight).WithRedisClient(rdb)
	}))
	must(container.Invoke(startIMDirectorySync))
	must(container.Provide(func(
		syncers service.IMDirectorySyncers,
		singleflight *service.IMDirectorySyncSingleflight,
		audit interfaces.AuditLogService,
		rdb *redis.Client,
	) *service.IMDirectorySyncTriggerService {
		return service.NewIMDirectorySyncTriggerService(
			syncers, singleflight, service.NewIMSSOAuditSink(audit)).WithRedisClient(rdb)
	}))
	must(container.Provide(func(
		syncers service.IMDirectorySyncers,
		trigger *service.IMDirectorySyncTriggerService,
		tenants interfaces.TenantRepository,
		rdb *redis.Client,
	) *handler.IMDirectorySyncHandler {
		reader := service.NewIMDirectorySyncStatusReader(
			func(provider string) service.IMOffboardAwareSyncer {
				if syncer, ok := syncers[provider]; ok {
					return syncer
				}
				return nil
			}).WithRedisClient(rdb)
		return handler.NewIMDirectorySyncHandler(reader, trigger, tenants)
	}))
	// 任务190/A101（R1.3）：统一待办聚合 GET /me/todos。
	//
	// 装配纪律（任务174 契约）：
	//   - 五路来源全部经**命名窄接口**注入，container.go 里不出现任何匿名
	//     接口断言；
	//   - Agent HITL 来源需要按 userID 查 pending 行，因此走一个薄适配器
	//     （`NewMyTodoAgentPromptAdapter`）把仓储方法收敛成窄接口；
	//   - 其余四路直接复用既有服务（SupervisorDirectiveService /
	//     DocumentWorkflowService / AutomationService / NotificationService），
	//     它们的方法签名已满足窄接口。
	must(container.Provide(func(
		directives *service.SupervisorDirectiveService,
		documents service.DocumentWorkflowService,
		automations *service.AutomationService,
		notifications *service.NotificationService,
		pendingPrompts service.PendingPromptLister,
		workflows *service.AgentWorkflowService,
	) *handler.MyTodoHandler {
		aggregator := service.NewMyTodoAggregator(
			directives,
			documents,
			service.NewMyTodoAgentPromptAdapter(pendingPrompts),
			automations,
			notifications,
		).WithWorkflowApprovals(workflows)
		return handler.NewMyTodoHandler(aggregator)
	}))
	// 任务190/A101：把「按 userID 查 pending Agent prompt」单独做成一个
	// 命名 provider。
	//
	// 为什么不能直接注入 `interfaces.AgentPromptRepository`：那是 hitl 的
	// Store 别名，**不含**本任务新增的 `ListPendingForUser`（扩它会牵动
	// broker/reaper 与全部测试替身）。这里返回一个只含该方法的窄接口，
	// 由具体仓储实现——容器中仍然零匿名断言（返回的是命名接口类型）。
	must(container.Provide(func(
		db *gorm.DB,
	) service.PendingPromptLister {
		return repository.NewAgentPromptPendingLister(db)
	}))
	// 事件订阅防抖器（30s 窗口内合并为一次对账）+ 回调处理器。
	// 优先走统一三端 IMDirectorySyncers[dingtalk]（含离职即时吊销与岗位回写），并挂单飞锁防与定时/手动同步写竞争。
	must(container.Provide(func(
		syncers service.IMDirectorySyncers,
		singleflight *service.IMDirectorySyncSingleflight,
		fallback service.DirectorySyncer,
	) *service.DirectorySyncDebouncer {
		var effective service.DirectorySyncer = fallback
		if unified, ok := syncers[service.IMProviderDingTalk]; ok && unified != nil {
			effective = service.NewSingleflightIMDirectorySyncer(service.IMProviderDingTalk, unified, singleflight)
		}
		return service.NewDirectorySyncDebouncer(effective, 30*time.Second)
	}))
	must(container.Provide(func(
		debouncer *service.DirectorySyncDebouncer, cleaner interfaces.ResourceCleaner,
	) *handler.DingTalkDirectoryWebhookHandler {
		cleaner.RegisterWithName("DingTalkDirectoryDebouncer", func() error {
			debouncer.Stop()
			return nil
		})
		return handler.NewDingTalkDirectoryWebhookHandler(service.NewDingTalkCallbackConfigFromEnv(), debouncer)
	}))
	must(container.Provide(chatpipeline.NewEventManager))
	must(container.Invoke(chatpipeline.NewPluginSearch))
	must(container.Invoke(chatpipeline.NewPluginRerank))
	must(container.Invoke(chatpipeline.NewPluginWebFetch))
	must(container.Invoke(chatpipeline.NewPluginMerge))
	must(container.Invoke(chatpipeline.NewPluginDataAnalysis))
	must(container.Invoke(chatpipeline.NewPluginIntoChatMessage))
	must(container.Invoke(chatpipeline.NewPluginChatCompletion))
	must(container.Invoke(chatpipeline.NewPluginChatCompletionStream))
	must(container.Invoke(chatpipeline.NewPluginFilterTopK))
	must(container.Invoke(chatpipeline.NewPluginQueryUnderstand))
	must(container.Invoke(chatpipeline.NewPluginLoadHistory))
	must(container.Invoke(chatpipeline.NewPluginMemoryRecall))
	must(container.Invoke(chatpipeline.NewPluginExtractEntity))
	must(container.Provide(chatpipeline.NewPluginSearchEntity))
	must(container.Provide(chatpipeline.NewPluginSearchParallel))
	must(container.Invoke(func(
		se *chatpipeline.PluginSearchEntity,
		sp *chatpipeline.PluginSearchParallel,
		cloudSvc *service.CloudConnectorService,
		kbRepo interfaces.KnowledgeBaseRepository,
	) {
		se.WithDocumentACLChecker(cloudSvc).WithKnowledgeBaseRepository(kbRepo)
		sp.WithDocumentACLChecker(cloudSvc).WithKnowledgeBaseRepository(kbRepo)
	}))
	must(container.Invoke(chatpipeline.NewPluginWikiBoost))
	must(container.Invoke(chatpipeline.NewPluginMemoryAffinity))
	logger.Debugf(ctx, "[Container] Chat pipeline plugins registered")

	// TenantSkillService is provided next to SessionService (handlers need
	// it), but Invoke constructs the whole chain. SessionService needs
	// *chatpipeline.EventManager, which only exists after the pipeline
	// block above — starting the reaper any earlier panics.
	// The allocation service itself is provided before the resolver: the
	// pipeline Invokes above construct SessionService, which needs it.
	must(container.Invoke(func(
		p *service.SessionSandboxPinner, skills *service.TenantSkillService, a *sandboxalloc.Service,
	) {
		p.WithPlacer(a)
		skills.WithPlacer(a)
	}))
	// 任务172/A67：把个人技能来源挂到 TenantSkillService。此后 @技能 选择器与
	// 运行期技能注入都会带上「当前调用者本人」启用中的个人技能；不挂则行为与
	// 本任务之前完全一致。
	// 参数用具体类型：wire 按 Provide 的返回类型（*service.personalSkillService）
	// 解析，写接口名它找不到。传给 WithPersonalSkills 时自动按 PersonalSkillLister
	// 接口接收。
	must(container.Invoke(func(skills *service.TenantSkillService, personal *service.PersonalSkillService) {
		skills.WithPersonalSkills(personal)
	}))
	// 任务172/A67：把个人技能来源挂到 SessionService。
	//
	// 这里必须是**直接调用**，不能是匿名接口 + 类型断言。Go 的类型断言要求方法
	// 签名逐字全等：断言写 WithPersonalSkills(*PersonalSkillService) 而方法收的
	// 是 PersonalSkillLister 时，ok 静默为 false——个人技能只进 @技能 选择器、
	// 进不了运行期，且运行期零报错。任务 172 正是踩了这个坑。
	// WithPersonalSkills 已声明在 interfaces.SessionService 上，签名不匹配时
	// 这一行直接编译失败。
	must(container.Invoke(func(sessions interfaces.SessionService, personal *service.PersonalSkillService) {
		sessions.WithPersonalSkills(personal)
	}))
	// Tombstones are allocation rows. Wire the cleaner only where a remote
	// sandbox config can be resolved. Lite and host stay unwired, so a delete
	// there does not write one.
	must(container.Provide(sandboxalloc.NewWorkspaceCleaner))
	must(container.Invoke(func(
		cleanerTarget service.SessionWorkspaceCleanerTarget,
		c *sandboxalloc.WorkspaceCleaner,
		resolver sandbox.TenantSandboxResolver,
	) {
		if handler.Edition == "lite" || resolver == nil {
			return
		}
		cleanerTarget.WithWorkspaceCleaner(c)
	}))
	// Deleting a Web account retires that account's sessions before the user
	// row goes. Lite and host stay unwired, same as session deletion, so a
	// delete there does not write allocation rows.
	must(container.Invoke(func(
		releaserTarget service.UserSandboxReleaserTarget,
		c *sandboxalloc.WorkspaceCleaner,
		resolver sandbox.TenantSandboxResolver,
	) {
		if handler.Edition == "lite" || resolver == nil {
			return
		}
		releaserTarget.WithSandboxReleaser(c)
	}))
	// Admin release uses the same cleaner. Lite and host stay unwired, so
	// those editions do not gain a path that writes allocation rows.
	must(container.Invoke(func(
		cfgSvc *service.TenantSandboxConfigService,
		cleaner *sandboxalloc.WorkspaceCleaner,
		resolver sandbox.TenantSandboxResolver,
	) {
		if handler.Edition == "lite" || resolver == nil {
			return
		}
		cfgSvc.WithUserMachineReleaser(cleaner)
	}))
	must(container.Invoke(startTenantSkillReaper))
	logger.Debugf(ctx, "[Container] Tenant skill reaper registered")
	must(
		container.Invoke(
			func(r *service.AgentCollaboration, s interfaces.SessionService, cleaner interfaces.ResourceCleaner) {
				r.Bind(s)
				cleaner.RegisterWithName("AgentCollaboration", func() error {
					ctx, cancel := context.WithTimeout(context.Background(), cleanupStepTimeout)
					defer cancel()
					return r.Runtime.Stop(ctx)
				})
			},
		),
	)
	must(container.Provide(func(
		sessions interfaces.SessionRepository,
		resolver sandbox.TenantSandboxResolver,
		mgr sandbox.Manager,
	) *service.ForkSnapshotReaper {
		return service.NewForkSnapshotReaperFromRepos(
			sessions, service.NewResolverForkSnapshotDeleter(resolver, mgr),
		)
	}))
	must(container.Invoke(startForkSnapshotReaper))
	logger.Debugf(ctx, "[Container] Fork snapshot reaper registered")
	must(container.Provide(func(
		svc *sandboxalloc.Service, cleaner *sandboxalloc.WorkspaceCleaner,
		configs repository.TenantSandboxConfigRepository, redisClient *redis.Client,
	) *sandboxalloc.UserMachineGC {
		var client redis.UniversalClient
		if redisClient != nil {
			client = redisClient
		}
		return sandboxalloc.NewUserMachineGC(svc, cleaner, configs, client)
	}))
	must(container.Invoke(startUserMachineGC))
	logger.Debugf(ctx, "[Container] User machine GC registered")

}
