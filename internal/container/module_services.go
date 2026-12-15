package container

import (
	"context"
	"fmt"
	"os"

	"github.com/redis/go-redis/v9"
	"go.uber.org/dig"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/application/service/retriever"
	"github.com/Tencent/WeKnora/internal/authrevocation"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	infra_web_search "github.com/Tencent/WeKnora/internal/infrastructure/web_search"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/mcpserver"
	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/models/utils/ollama"
	"github.com/Tencent/WeKnora/internal/sandbox/admission"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

// registerServicesModule wires the PhaseServices lifecycle module: core business services, extractors, web search and the store registry.
// The body was moved verbatim from BuildContainer (P3-03); statement order
// inside the module is significant because dig Invoke calls require every
// provider they reach to be registered earlier.
func registerServicesModule(container *dig.Container, env *buildEnv) {
	ctx := env.ctx
	// Business service layer
	logger.Debugf(ctx, "[Container] Registering business services...")
	// The aggregator has no business dependencies and must exist before the
	// organization/member setters are invoked (well before directory runner start).
	must(container.Provide(service.NewTeamPresenceAggregatorForContainer))
	must(container.Provide(service.NewTenantServiceForContainer))
	must(container.Provide(service.NewTenantAPIKeyService))
	must(container.Provide(service.NewTenantMemberServiceForContainer))
	must(container.Provide(service.NewTenantInvitationService))
	must(container.Provide(service.NewOrgStructureServiceForContainer))
	must(container.Provide(authrevocation.NewStore))
	must(container.Provide(service.NewOrgLifecycleServiceForContainer))
	must(container.Provide(service.NewAuditLogService))
	must(container.Provide(service.NewAuditLogRetentionRunner))
	must(container.Provide(service.NewKnowledgeBaseService))
	// 任务176/A87：企业实体别名归一词表（仓库 + 服务）。
	// 只注册具体类型；装配到检索链路走 WireEntityAliasExpansion，
	// 全程不使用匿名接口断言（任务174 契约）。
	must(container.Provide(repository.NewEntityAliasRepository))
	// 适配工厂：读门方法在 interfaces.KnowledgeBaseService 上，层级写门
	// (CheckWritableForKB) 只在具体实现上，所以用服务侧导出的显式适配器把它们
	// 拼成同一个窄接口。全程没有匿名接口断言——签名漂移直接编译失败
	// （任务174 契约）。
	must(container.Provide(service.NewEntityAliasServiceForContainer))
	must(container.Provide(service.NewGraphSearchService))
	must(container.Provide(service.NewOrganizationService))
	must(
		container.Provide(service.NewKBShareService),
	) // KBShareService must be registered before KnowledgeService and KnowledgeTagService
	must(container.Provide(service.NewAgentShareService))
	must(container.Provide(service.NewKnowledgeService))
	must(container.Provide(service.NewSpanTracker))
	must(container.Provide(service.NewChunkService))
	must(container.Provide(service.NewKnowledgeTagService))
	// 任务36/A36：个人存储额度台账（个人库上传/删除记账，后台按人调控）。
	must(container.Provide(service.NewUserStorageQuotaService))
	must(container.Provide(embedding.NewBatchEmbedder))
	must(container.Provide(repository.NewModelPoolRepository))
	// 任务148：冷却状态必须全进程一份——发送路径与池管理面看到同一份健康态，
	// 否则会出现「切备已发生但面板全绿」（真机实测抓到）。
	// 多副本用 Redis 共享冷却；无 Redis（Lite）自动降级为进程内。
	// Redis 出错时 RedisHealth 内部再降级到内存，熔断不会成为新的故障点。
	must(container.Provide(func(redisClient *redis.Client) pool.HealthStore {
		return pool.NewRedisHealth(redisClient, "modelpool:health")
	}))
	must(container.Provide(handler.NewModelPoolHandler))
	// 任务149：全链路计量的唯一 recorder（有界队列 + 单写协程 + 单价快照冻结）。
	// 池内下沉计量、非聊天模型装饰器、出图计量全部复用它——一份队列、一个写
	// 协程，既避免并发灌库，也保证所有行的成本口径一致。
	must(container.Provide(func(
		usageRepo interfaces.LLMUsageRepository, cleaner interfaces.ResourceCleaner,
	) (pool.UsageRecorder, service.UsageRecordedHook) {
		rec := service.NewWiredPoolUsageRecorder(usageRepo, 1024)
		if cleaner != nil {
			cleaner.RegisterWithName("PoolUsageRecorder", func() error {
				rec.Close()
				return nil
			})
		}
		return rec, rec
	}))
	must(container.Provide(func(
		repo interfaces.ModelRepository,
		kbRepo interfaces.KnowledgeBaseRepository,
		agentRepo interfaces.CustomAgentRepository,
		ollamaSvc *ollama.OllamaService,
		pooler embedding.EmbedderPooler,
		tenants interfaces.TenantService,
		health pool.HealthStore,
		poolRepo repository.ModelPoolRepository,
		usageRecorder pool.UsageRecorder,
		alerter pool.Alerter,
	) (interfaces.ModelService, service.ModelBudgetTarget) {
		// 池内下沉计量与全链路计量共用**同一个** recorder（容器级单例）。
		// 分开 new 会变成两个写协程、两份队列，且营销那一份拿不到单价源，
		// 出图成本会永远记 0。
		svc, budgetTarget, pricingTarget := service.NewModelServiceWithHealthForContainer(
			repo, kbRepo, agentRepo, ollamaSvc, pooler, tenants, health, usageRecorder, alerter, poolRepo)
		// 构造完成后把自身作为单价源回填，避免 DI 图成环；直调编译期强约束接口。
		pricingTarget.SetPricingSource(svc)
		return svc, budgetTarget
	}))
	// 池告警：401/402/403 进入长冷却时推 IM（未配置环境变量时为 noop）。
	// 复用 automation_push 的 webhook 发送器：域名白名单 / https 强制 / SSRF
	// 安全 client 都已在那里做好，不为池再写一套。
	must(container.Provide(func() pool.Alerter {
		// 直接构造而不是从 DI 取：AutomationWebhookPusher 只在自动化链路里
		// 局部 new，未注册为 provider；这里独立实例也避免与自动化共享客户端。
		pusher := service.NewAutomationWebhookPusher()
		return pool.NewWebhookAlerter(
			func(ctx context.Context, channel, target, title, body string) error {
				return pusher.Push(ctx, channel, target, service.AutomationPushMessage{Title: title, Body: body})
			},
			os.Getenv("MODEL_POOL_ALERT_CHANNEL"),
			os.Getenv("MODEL_POOL_ALERT_WEBHOOK"),
		)
	}))
	must(container.Provide(service.NewDatasetService))
	must(container.Provide(service.NewEvaluationService))
	must(container.Provide(service.NewUserServiceForContainer))
	// 任务31/A30：新用户个人空间默认个人库（依赖 KnowledgeBaseService 与 DB）。
	must(container.Provide(service.NewPersonalKBProvisioner))
	must(container.Provide(service.NewSystemSettingService))
	must(container.Provide(service.NewModelCatalogService))
	must(container.Provide(func(
		repo repository.TenantSandboxConfigRepository,
		agents interfaces.CustomAgentRepository,
		skills repository.TenantSkillRepository,
		files interfaces.StorageBackendResolver,
	) *service.TenantSandboxConfigService {
		return service.NewTenantSandboxConfigService(repo, agents, buildGlobalSandboxConfig(), skills, files)
	}))
	must(container.Provide(func(s *service.TenantSandboxConfigService) service.WorkspaceSandboxPolicy {
		return s
	}))
	must(container.Provide(service.NewWeKnoraCloudService))

	// Extract services - register individual extracters with names
	must(container.Provide(service.NewChunkExtractService, dig.Name("chunkExtractor")))
	must(container.Provide(service.NewDataTableSummaryService, dig.Name("dataTableSummary")))
	must(container.Provide(service.NewImageMultimodalService, dig.Name("imageMultimodal")))
	must(container.Provide(service.NewKnowledgePostProcessService, dig.Name("knowledgePostProcess")))
	must(container.Provide(service.NewKnowledgeAutoTagService, dig.Name("knowledgeAutoTag")))
	must(container.Provide(service.NewKnowledgeBaseProfileService))
	must(container.Provide(func(s *service.KnowledgeBaseProfileService) interfaces.KnowledgeBaseProfileService {
		return s
	}))
	must(container.Provide(func(s *service.KnowledgeBaseProfileService) interfaces.TaskHandler { return s },
		dig.Name("knowledgeBaseProfile")))

	must(container.Provide(service.NewMessageService))
	must(container.Provide(service.NewMessageSuggestionService))
	must(container.Provide(service.NewMCPServiceService))
	must(container.Provide(service.NewMCPToolApprovalService))
	must(container.Provide(service.NewCustomAgentService))
	must(container.Provide(service.NewUserResourceFavoriteService))
	must(container.Provide(service.NewWikiPageService))
	must(container.Provide(service.NewWikiIngestService, dig.Name("wikiIngest")))
	must(container.Provide(service.NewWikiLintService))
	must(container.Provide(service.NewEmbedChannelService))
	must(container.Provide(service.NewMCPEndpointService))
	must(container.Provide(func(
		kbService interfaces.KnowledgeBaseService,
		knowledgeService interfaces.KnowledgeService,
		chunkService interfaces.ChunkService,
		wikiService interfaces.WikiPageService,
		sessionService interfaces.SessionService,
		messageService interfaces.MessageService,
		agentService interfaces.CustomAgentService,
		kbShareService interfaces.KBShareService,
		tenantService interfaces.TenantService,
		endpointRepo interfaces.MCPEndpointRepository,
		db *gorm.DB,
		cfg *config.Config,
		redisClient *redis.Client,
		resourceCatalog interfaces.ResourceCatalog,
		fileService interfaces.FileService,
		storageResolver interfaces.StorageBackendResolver,
		auditService interfaces.AuditLogService,
	) *mcpserver.Server {
		srv := mcpserver.NewServer(
			kbService, knowledgeService, chunkService, wikiService, sessionService, messageService,
			agentService, kbShareService, tenantService, endpointRepo, db, cfg, redisClient,
			resourceCatalog, fileService, storageResolver,
		)
		srv.SetAuditService(auditService)
		return srv
	}))

	// Web search service (needed by AgentService)
	logger.Debugf(ctx, "[Container] Registering web search registry and providers...")
	must(container.Provide(infra_web_search.NewRegistry))
	must(container.Invoke(registerWebSearchProviders))
	must(container.Provide(repository.NewWebSearchProviderRepository))
	must(container.Provide(repository.NewVectorStoreRepository))
	must(container.Provide(repository.NewStorageBackendRepository))
	must(container.Provide(repository.NewResourceRepository))
	must(container.Provide(repository.NewTemporaryDocumentRepository))
	must(container.Provide(service.NewResourceCatalogWithStorage))
	// TenantStoreOwnership adapter used by the retriever factory functions
	// to verify that a resolved VectorStore belongs to the caller's tenant.
	must(container.Provide(retriever.NewVectorStoreRepoOwnership))
	must(container.Provide(service.NewWebSearchService))
	must(container.Provide(service.NewWebSearchProviderService))
	must(container.Provide(NewEngineFactory))
	// StoreRegistry: same instance as RetrieveEngineRegistry, exposed as StoreRegistry interface.
	// NewRetrieveEngineRegistry always returns *retriever.RetrieveEngineRegistry which implements both.
	must(container.Provide(func(r interfaces.RetrieveEngineRegistry) (interfaces.StoreRegistry, error) {
		sr, ok := r.(*retriever.RetrieveEngineRegistry)
		if !ok {
			return nil, fmt.Errorf("registry does not implement StoreRegistry")
		}
		return sr, nil
	}))
	must(container.Provide(service.NewVectorStoreService))
	must(container.Provide(service.NewStorageBackendServiceWithResources))
	must(container.Provide(func(s *service.StorageBackendService) interfaces.StorageBackendService { return s }))
	must(container.Provide(func(s *service.StorageBackendService) interfaces.StorageBackendResolver { return s }))
	// Config deletion drains in-flight creates on the same admission registry
	// the resolver injects into managers, then drops that config's machines.
	must(container.Invoke(func(
		svc *service.TenantSandboxConfigService,
		repo interfaces.SandboxAllocationRepository,
		reg admission.Registry,
	) {
		svc.WithAllocationRepo(repo).WithAdmission(reg)
	}))

}
