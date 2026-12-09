// Package container implements dependency injection container setup
// Provides centralized configuration for services, repositories, and handlers
// This package is responsible for wiring up all dependencies and ensuring proper lifecycle management
package container

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"

	sqlite_vec "github.com/asg017/sqlite-vec-go-bindings/cgo"
	_ "github.com/duckdb/duckdb-go/v2"
	esv7 "github.com/elastic/go-elasticsearch/v7"
	"github.com/elastic/go-elasticsearch/v8"
	"github.com/gin-gonic/gin"
	_ "github.com/go-sql-driver/mysql" // 给 Doris (database/sql) 注册 MySQL 协议驱动
	"github.com/hibiken/asynq"
	"github.com/milvus-io/milvus/client/v2/milvusclient"
	"github.com/neo4j/neo4j-go-driver/v6/neo4j"
	"github.com/panjf2000/ants/v2"
	"github.com/qdrant/go-client/qdrant"
	"github.com/redis/go-redis/v9"
	"go.uber.org/dig"
	"google.golang.org/grpc"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/agent/approval"
	"github.com/Tencent/WeKnora/internal/agent/hitl"
	"github.com/Tencent/WeKnora/internal/agent/operations"
	"github.com/Tencent/WeKnora/internal/application/repository"
	dorisRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/doris"
	elasticsearchRepoV7 "github.com/Tencent/WeKnora/internal/application/repository/retriever/elasticsearch/v7"
	elasticsearchRepoV8 "github.com/Tencent/WeKnora/internal/application/repository/retriever/elasticsearch/v8"
	milvusRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/milvus"
	neo4jRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/neo4j"
	openSearchRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/opensearch"
	postgresRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/postgres"
	qdrantRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/qdrant"
	sqliteRetrieverRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/sqlite"
	tencentVectorDBRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/tencentvectordb"
	weaviateRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/weaviate"
	"github.com/Tencent/WeKnora/internal/application/service"
	chatpipeline "github.com/Tencent/WeKnora/internal/application/service/chat_pipeline"
	"github.com/Tencent/WeKnora/internal/application/service/credential"
	"github.com/Tencent/WeKnora/internal/application/service/file"
	"github.com/Tencent/WeKnora/internal/application/service/memory"
	"github.com/Tencent/WeKnora/internal/application/service/retriever"
	"github.com/Tencent/WeKnora/internal/application/service/sandboxalloc"
	"github.com/Tencent/WeKnora/internal/authrevocation"
	"github.com/Tencent/WeKnora/internal/browserskill"
	"github.com/Tencent/WeKnora/internal/common"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/database"
	"github.com/Tencent/WeKnora/internal/datasource"
	confluenceConnector "github.com/Tencent/WeKnora/internal/datasource/connector/confluence"
	dingtalkConnector "github.com/Tencent/WeKnora/internal/datasource/connector/dingtalk"
	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/core"
	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/drive"
	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/wiki"
	gitlabConnector "github.com/Tencent/WeKnora/internal/datasource/connector/gitlab"
	imaConnector "github.com/Tencent/WeKnora/internal/datasource/connector/ima"
	nextcloudConnector "github.com/Tencent/WeKnora/internal/datasource/connector/nextcloud"
	notionConnector "github.com/Tencent/WeKnora/internal/datasource/connector/notion"
	rssConnector "github.com/Tencent/WeKnora/internal/datasource/connector/rss"
	seafileConnector "github.com/Tencent/WeKnora/internal/datasource/connector/seafile"
	yuqueConnector "github.com/Tencent/WeKnora/internal/datasource/connector/yuque"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/handler/session"
	imPkg "github.com/Tencent/WeKnora/internal/im"
	"github.com/Tencent/WeKnora/internal/im/dingtalk"
	"github.com/Tencent/WeKnora/internal/im/feishu"
	"github.com/Tencent/WeKnora/internal/im/mattermost"
	"github.com/Tencent/WeKnora/internal/im/qqbot"
	"github.com/Tencent/WeKnora/internal/im/slack"
	"github.com/Tencent/WeKnora/internal/im/telegram"
	"github.com/Tencent/WeKnora/internal/im/wechat"
	"github.com/Tencent/WeKnora/internal/im/wecom"
	"github.com/Tencent/WeKnora/internal/im/yunzhijia"
	"github.com/Tencent/WeKnora/internal/infrastructure/docparser"
	infra_web_search "github.com/Tencent/WeKnora/internal/infrastructure/web_search"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/mcp"
	"github.com/Tencent/WeKnora/internal/mcpserver"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/models/limiter" // register built-in vendors
	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/models/utils/ollama"
	"github.com/Tencent/WeKnora/internal/ratelimit"
	"github.com/Tencent/WeKnora/internal/router"
	appruntime "github.com/Tencent/WeKnora/internal/runtime"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/sandbox/admission"
	"github.com/Tencent/WeKnora/internal/storageallowlist"
	"github.com/Tencent/WeKnora/internal/stream"
	"github.com/Tencent/WeKnora/internal/tracing/langfuse"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/tencent/vectordatabase-sdk-go/tcvectordb"
	"github.com/weaviate/weaviate-go-client/v5/weaviate"
	"github.com/weaviate/weaviate-go-client/v5/weaviate/auth"
	wgrpc "github.com/weaviate/weaviate-go-client/v5/weaviate/grpc"
)

// BuildContainer constructs the dependency injection container
// Registers all components, services, repositories and handlers needed by the application
// Creates a fully configured application container with proper dependency resolution
// Parameters:
//   - container: Base dig container to add dependencies to
//
// Returns:
//   - Configured container with all application dependencies registered
func BuildContainer(container *dig.Container) *dig.Container {
	ctx := context.Background()
	role := appruntime.ActiveProcessRole()
	if err := ValidateStartupSecurityFromEnv(); err != nil {
		logger.Fatalf(ctx, "Production security baseline check failed: %v", err)
	}
	// Deployment-level model catalog overlay (config/models.json, optional).
	// Register providers explicitly, then validate and publish one catalog generation.
	if err := modelruntime.Initialize(config.ConfigDir()); err != nil {
		logger.Warnf(context.Background(), "Load models catalog overlay failed: %v", err)
	}
	logger.Infof(ctx, "[Container] Starting container initialization (role=%s)...", role)

	// Register resource cleaner for proper cleanup of resources
	must(container.Provide(NewResourceCleaner, dig.As(new(interfaces.ResourceCleaner))))

	// Core infrastructure configuration
	logger.Debugf(ctx, "[Container] Registering core infrastructure...")
	must(container.Provide(config.LoadConfig))
	must(container.Provide(initLangfuse))
	must(container.Provide(initDatabase))
	must(container.Provide(initFileService))
	must(container.Provide(initRedisClient))
	must(container.Provide(initAntsPool))

	must(container.Invoke(registerLangfuseCleanup))

	// Register goroutine pool cleanup handler
	must(container.Invoke(registerPoolCleanup))

	// Initialize retrieval engine registry for search capabilities
	logger.Debugf(ctx, "[Container] Registering retrieval engine registry...")
	must(container.Provide(initRetrieveEngineRegistry))

	// External service clients
	logger.Debugf(ctx, "[Container] Registering external service clients...")
	must(container.Provide(initDocReaderClient))
	must(container.Provide(docparser.NewImageResolver))
	must(container.Provide(initOllamaService))
	must(container.Provide(initNeo4jClient))
	must(container.Provide(func(cleaner interfaces.ResourceCleaner, rdb *redis.Client) (interfaces.StreamManager, error) {
		mgr, err := stream.NewStreamManagerWithRedis(rdb)
		if err != nil {
			return nil, err
		}
		if closer, ok := mgr.(io.Closer); ok {
			registerFinalStageCleanup(cleaner, "StreamManager", closer.Close)
		}
		return mgr, nil
	}))
	logger.Debugf(ctx, "[Container] Initializing DuckDB...")
	must(container.Provide(func(cleaner interfaces.ResourceCleaner) (*sql.DB, error) {
		db, err := NewDuckDB()
		if err != nil {
			return nil, err
		}
		if db != nil {
			registerFinalStageCleanup(cleaner, "DuckDB", db.Close)
		}
		return db, nil
	}))
	logger.Debugf(ctx, "[Container] DuckDB registered")

	// Data repositories layer
	logger.Debugf(ctx, "[Container] Registering repositories...")
	must(container.Provide(repository.NewTenantRepository))
	must(container.Provide(repository.NewTenantAPIKeyRepository))
	must(container.Provide(repository.NewTenantMemberRepository))
	must(container.Provide(repository.NewTenantInvitationRepository))
	must(container.Provide(repository.NewAuditLogRepository))
	must(container.Provide(repository.NewKnowledgeBaseRepository))
	must(container.Provide(repository.NewKnowledgeRepository))
	must(container.Provide(repository.NewKnowledgeSpanRepository))
	must(container.Provide(repository.NewChunkRepository))
	must(container.Provide(repository.NewKnowledgeTagRepository))
	must(container.Provide(repository.NewSessionRepository))
	must(container.Provide(repository.NewMessageRepository))
	must(container.Provide(repository.NewMessageSuggestionRepository))
	must(container.Provide(repository.NewModelRepository))
	must(container.Provide(repository.NewUserRepository))
	// 企业平台（TierSpec-ZCode 阶段1）新增仓储
	must(container.Provide(repository.NewEnterpriseTierMetaRepository))
	must(container.Provide(repository.NewKBAccessRequestRepository))
	// A3：审批授权判定暴露为中间件端口（KB 访问守卫的跨租户放行）。
	must(container.Provide(func(repo interfaces.KBAccessRequestRepository) middleware.EnterpriseGrantChecker {
		return repo
	}))
	must(container.Provide(repository.NewLLMUsageRepository))
	must(container.Provide(repository.NewNoAnswerRecordRepository))
	must(container.Provide(repository.NewMessageFeedbackRepository))
	must(container.Provide(repository.NewExternalOrgNodeRepository))
	must(container.Provide(repository.NewExternalIdentityRepository))
	must(container.Provide(repository.NewAuthTokenRepository))
	must(container.Provide(repository.NewSystemSettingRepository))
	must(container.Provide(repository.NewModelCatalogRepository))
	must(container.Provide(neo4jRepo.NewNeo4jRepository))
	must(container.Provide(neo4jRepo.NewGraphSearchRepository))
	must(container.Provide(repository.NewGraphSearchEvidenceRepository))
	must(container.Provide(repository.NewMCPServiceRepository))
	must(container.Provide(repository.NewMCPToolApprovalRepository))
	must(container.Provide(repository.NewAgentPromptRepository))
	must(container.Provide(repository.NewAgentGrantRepository))
	must(container.Provide(repository.NewCredentialVaultRepository))
	must(container.Provide(repository.NewAgentRunSuspensionRepository))
	must(container.Provide(repository.NewMCPOAuthRepository))
	must(container.Provide(repository.NewTenantSandboxConfigRepository))
	must(container.Provide(repository.NewTenantSkillRepository))
	must(container.Provide(repository.NewCustomAgentRepository))
	must(container.Provide(repository.NewOrganizationRepository))
	must(container.Provide(repository.NewKBShareRepository))
	must(container.Provide(repository.NewAgentShareRepository))
	must(container.Provide(repository.NewEmbedChannelRepository))
	must(container.Provide(repository.NewMCPEndpointRepository))
	must(container.Provide(repository.NewTenantDisabledSharedAgentRepository))
	must(container.Provide(repository.NewUserResourceFavoriteRepository))
	must(container.Provide(service.NewWebSearchStateService))
	must(container.Provide(repository.NewDataSourceRepository))
	must(container.Provide(repository.NewSyncLogRepository))
	must(container.Provide(repository.NewWikiPageRepository))
	must(container.Provide(repository.NewMemoryRepository))
	must(container.Provide(repository.NewTaskPendingOpsRepository))
	must(container.Provide(repository.NewTaskDeadLetterRepository))
	must(container.Provide(repository.NewSandboxAllocationRepository))

	// MCP manager for managing MCP client connections
	logger.Debugf(ctx, "[Container] Registering MCP manager...")
	must(container.Provide(mcp.NewMCPManager))
	must(container.Invoke(registerMCPCleanup))
	must(container.Provide(mcp.NewOAuthManager))

	// Sandbox manager fallback is disabled; executable backends are resolved
	// from named workspace configurations. Lite additionally provides a host
	// manager that resolveSandboxForExecution uses only when the process is
	// Lite and the session has no named remote config. Web never gets one.
	logger.Debugf(ctx, "[Container] Registering sandbox manager...")
	must(container.Provide(newSandboxManager))
	must(container.Provide(provideHostApprovalModeLoader))
	must(container.Provide(provideHostProjectDirsLoader))
	must(container.Provide(provideHostApprovalModes))
	must(container.Provide(hostProjectLookup))
	must(container.Provide(hostModeLookup))
	must(container.Provide(provideHostSandboxManager))
	// Per-tenant sandbox backends: the resolver builds a manager per request
	// from the tenant's own configuration, falling back to the singleton above
	// for tenants that configured nothing.
	must(container.Provide(service.NewTenantSandboxConfigLoader))
	must(container.Provide(service.NewForkBootstrapperFromRepos))
	must(container.Provide(func(b *service.ForkBootstrapper) sandbox.SessionBootstrapper {
		if b == nil {
			return nil
		}
		return b
	}))
	must(container.Provide(newAdmissionRegistry))
	must(container.Provide(newSessionBindingStore))
	must(container.Provide(newTenantSandboxResolver))
	// The resolver admits user-mode sessions, so the allocation service has to
	// exist before the first Invoke that builds a TenantSandboxResolver
	// (the chat pipeline plugins construct SessionService, which does).
	must(container.Provide(func(
		repo interfaces.SandboxAllocationRepository,
		configs repository.TenantSandboxConfigRepository,
		sessions interfaces.SessionRepository,
	) *sandboxalloc.Service {
		return sandboxalloc.New(repo, configs, sessions, sandboxRedisNamespace())
	}))
	must(container.Provide(newBackgroundActivityRegistry))
	must(container.Provide(newBackgroundNoticeInbox))
	must(container.Provide(service.NewBackgroundWork))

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
	must(container.Provide(mcpserver.NewServer))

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

	// Agent service layer (requires event bus, web search service)
	// SessionService is passed as parameter to CreateAgentEngine method when creating AgentService
	logger.Debugf(ctx, "[Container] Registering event bus and agent service...")
	must(container.Provide(event.NewEventBus))
	must(container.Provide(service.NewSessionSandboxPinner))
	must(container.Provide(func(
		cfg *config.Config,
		prompts interfaces.AgentPromptRepository,
		suspensions interfaces.AgentRunSuspensionRepository,
		rdb *redis.Client,
	) *hitl.Broker {
		opts := []hitl.Option{hitl.WithSuspensionStore(suspensions)}
		if cfg != nil && cfg.Agent != nil {
			opts = append(opts, hitl.WithSuspendExpiry(cfg.Agent.PromptExpiry()))
		}
		return hitl.NewBroker(prompts, rdb, opts...)
	}))
	must(container.Provide(service.NewSuspendedRunService))
	must(container.Provide(func(
		cfg *config.Config, s interfaces.MCPToolApprovalService, broker *hitl.Broker,
		grants interfaces.AgentGrantRepository,
	) *approval.Gate {
		return approval.NewGate(cfg, &approval.Adapter{Svc: s}, broker).WithGrants(grants)
	}))
	// Expose Gate as MCPApproval interface so AgentService and others can depend on the abstraction.
	must(container.Provide(func(g *approval.Gate) approval.MCPApproval { return g }))
	must(container.Provide(credential.NewVault))
	must(container.Provide(credential.NewHandleStore))
	must(container.Provide(func(
		g *approval.Gate, v *credential.Vault, h *credential.HandleStore,
	) *credential.Submitter {
		return credential.NewSubmitter(g, v, h)
	}))
	must(container.Provide(func(cleaner interfaces.ResourceCleaner, db *gorm.DB) (*browserskill.Manager, error) {
		manager := browserskill.NewManager(browserskill.NewStore(db))
		if err := manager.ValidateConfiguration(); err != nil {
			return nil, err
		}
		cleaner.RegisterWithName("BrowserSkill", func() error { manager.Close(); return nil })
		return manager, nil
	}))
	// Agent catalog operations dispatch into the router, which is built later
	// and binds itself to this dispatcher.
	must(container.Provide(operations.NewHandlerDispatcher))
	// Collaboration workers bind SessionService after the dependency graph is built.
	must(container.Provide(service.NewAgentCollaboration))
	must(container.Provide(service.NewNotificationService))
	must(container.Provide(service.NewAutomationService))
	must(container.Provide(service.NewAgentServiceForContainer))

	// Session service (depends on agent service)
	// SessionService is created after AgentService and passes itself to AgentService.CreateAgentEngine when needed
	logger.Debugf(ctx, "[Container] Registering memory service...")
	must(container.Provide(memory.NewMemoryService))

	logger.Debugf(ctx, "[Container] Registering session service...")
	must(container.Provide(service.NewSessionServiceForContainer))
	must(container.Provide(service.NewTenantSkillService))
	// 任务172/A67：纯指令型个人 Skill。仓储按 (tenant_id, user_id) 限定，
	// 服务层从认证上下文取这两个值，因此它天然只能读写调用者自己的行。
	must(container.Provide(repository.NewPersonalSkillRepository))
	must(container.Provide(service.NewPersonalSkillService))
	// The member-facing half of env vars is its own service because its
	// authority is different in kind: it derives the identity from the context
	// and touches only that identity's rows.
	must(container.Provide(service.NewUserEnvService))

	// ArtifactCollector drains skill-generated files from the sandbox on
	// each agent turn. The factory returns nil when the sandbox backend does
	// not support per-session file inspection; downstream code guards on nil.
	must(container.Provide(service.NewArtifactCollectorFromSandboxManager))

	// WorkspaceCheckpointer commits the sandbox /workspace after each agent
	// turn so session fork can roll a forked sandbox back to a given message.
	// The process-wide Manager is DisabledManager, so the runner and ID lookup
	// go through the session pin + per-tenant resolver — the same path
	// ArtifactCollector already uses. Direct Manager type-asserts still win
	// when a deployment injects a SessionBoundManager as the process default.
	must(container.Provide(func(
		pinner *service.SessionSandboxPinner,
		host service.HostSandboxManager,
	) *service.HostSessionResolver {
		return service.NewHostSessionResolver(pinner, host.Manager, host.Desktop)
	}))
	must(container.Provide(func(
		mgr sandbox.Manager,
		resolver sandbox.TenantSandboxResolver,
		pinner *service.SessionSandboxPinner,
		host *service.HostSessionResolver,
	) *service.PinnedSessionSandbox {
		return service.NewPinnedSessionSandbox(pinner, resolver, mgr, host)
	}))
	must(container.Provide(newShellJobService))
	must(container.Provide(func(
		mgr sandbox.Manager,
		pinned *service.PinnedSessionSandbox,
		activity interfaces.ActivityRegistry,
	) *service.WorkspaceCheckpointer {
		if runner, ok := mgr.(service.SandboxShellRunner); ok {
			return service.NewWorkspaceCheckpointer(runner).WithActivityRegistry(activity)
		}
		return service.NewWorkspaceCheckpointer(pinned).WithActivityRegistry(activity)
	}))
	must(container.Provide(func(
		mgr sandbox.Manager,
		pinned *service.PinnedSessionSandbox,
	) session.SandboxIDLookup {
		if lookup, ok := mgr.(session.SandboxIDLookup); ok {
			return lookup
		}
		if pinned == nil {
			return nil
		}
		return pinned
	}))
	must(container.Provide(func(
		mgr sandbox.Manager,
		pinned *service.PinnedSessionSandbox,
	) service.SessionForkSandboxPort {
		if port, ok := mgr.(service.SessionForkSandboxPort); ok {
			return port
		}
		if pinned == nil {
			return nil
		}
		return pinned
	}))
	must(container.Provide(service.NewSessionForkServiceFromRepos))
	must(container.Invoke(func(f *service.SessionForkService, a *sandboxalloc.Service) {
		f.WithAllocations(a)
	}))
	must(container.Provide(func(
		mgr sandbox.Manager,
		pinned *service.PinnedSessionSandbox,
	) service.SessionRewindSandboxPort {
		if port, ok := mgr.(service.SessionRewindSandboxPort); ok {
			return port
		}
		if pinned == nil {
			return nil
		}
		return pinned
	}))
	must(container.Provide(service.NewSessionBusyGate))
	must(container.Provide(service.NewSessionRewindServiceFromRepos))

	// SandboxTerminalService opens interactive PTYs on session sandboxes for
	// the frontend terminal panel. First-use provisioning takes a sandbox
	// config ID already resolved by the WebSocket handler (own or shared agent).
	must(container.Provide(service.NewSandboxTerminalService))
	// One-shot desktop handshake tickets. Falls back to an in-process store
	// when Redis is absent (Lite mode), same as the binding store.
	must(container.Provide(service.NewSandboxDesktopTicketStore))
	must(container.Provide(service.NewSandboxDesktopLastStore))
	// Desktop relay. It rides SandboxTerminalService's resolution path so the
	// desktop always lands on the session's existing sandbox.
	must(container.Provide(service.NewSandboxDesktopService))

	logger.Debugf(ctx, "[Container] Registering task enqueuer...")
	redisAvailable := common.ParseRedisClientConfigFromEnv().Enabled()
	if redisAvailable {
		must(container.Provide(func(cleaner interfaces.ResourceCleaner) (*asynq.Client, error) {
			client, err := router.NewAsyncqClient()
			if err != nil {
				return nil, err
			}
			if client != nil {
				registerFinalStageCleanup(cleaner, "AsynqClient", client.Close)
			}
			return client, nil
		}, dig.As(new(interfaces.TaskEnqueuer))))
		// Dedicated pools guarantee capacity for each stage. The shared pool
		// additionally subscribes to core/enrichment queues to provide elastic
		// borrowing while post-process and maintenance remain hard-isolated.
		must(container.Provide(router.NewCoreAsynqServer, dig.Name("coreAsynqServer")))
		must(container.Provide(router.NewPostProcessAsynqServer, dig.Name("postProcessAsynqServer")))
		must(container.Provide(router.NewEnrichmentAsynqServer, dig.Name("enrichmentAsynqServer")))
		must(container.Provide(router.NewMaintenanceAsynqServer, dig.Name("maintenanceAsynqServer")))
		must(container.Provide(router.NewSharedAsynqServer, dig.Name("sharedAsynqServer")))
		must(container.Provide(router.NewWikiAsynqServer, dig.Name("wikiAsynqServer")))
		// Asynq inspector for cancel-by-knowledge-id (best-effort
		// dequeue of pending/scheduled/retry tasks + active-task cancel).
		// Note: NewAsynqInspector uses NewInspectorFromRedisClient(shared), whose Close()
		// intentionally returns an error because lifecycle is owned by the shared RedisClient hook.
		must(container.Provide(router.NewAsynqInspector))
		must(container.Provide(router.NewAsynqTaskInspector))
		// Install the distributed per-model chat concurrency governor. Only
		// available with Redis (the shared semaphore backend); Lite mode is
		// single-process and low-volume, so it runs ungated.
		must(container.Invoke(registerModelConcurrencyLimiter))
	} else {
		syncExec := router.NewSyncTaskExecutor()
		must(container.Provide(func() interfaces.TaskEnqueuer { return syncExec }))
		must(container.Provide(func() *router.SyncTaskExecutor { return syncExec }))
		// Lite mode: no Redis means no asynq inspector. SyncTaskExecutor
		// dispatches inline goroutines that the checkpoint-based abort
		// already handles.
		must(container.Provide(router.NewNoopTaskInspector))
		// Even without Redis, background ingestion/enrichment can burst the
		// worker pool against one provider, so install an in-process governor.
		must(container.Invoke(registerLiteModelConcurrencyLimiter))
	}
	must(container.Provide(service.NewTemporaryDocumentService))
	must(container.Invoke(startTemporaryDocumentCleanup))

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

	// Router & worker configuration (scoped by WEKNORA_ROLE: all|api|worker|scheduler)
	logger.Debugf(ctx, "[Container] Registering router and task server for role=%s...", role)
	if role.RunHTTPAPI() {
		must(container.Provide(router.NewRouter))
	} else {
		must(container.Provide(func(db *gorm.DB, rdb *redis.Client) *gin.Engine {
			return router.NewHealthOnlyRouter(db, rdb, string(role))
		}))
	}
	if redisAvailable {
		if role.RunWorkers() {
			must(container.Invoke(router.RunAsynqServer))
			must(container.Invoke(func(cleaner interfaces.ResourceCleaner) {
				if cleaner != nil {
					cleaner.RegisterWithName("AsynqServers", router.ShutdownAsynqServers)
				}
			}))
		} else {
			logger.Infof(ctx, "[Container] Skipping Asynq worker pools (role=%s)", role)
		}
	} else if role.RunWorkers() || role.RunHTTPAPI() {
		must(container.Invoke(router.RegisterSyncHandlers))
		must(container.Invoke(func(exec *router.SyncTaskExecutor, cleaner interfaces.ResourceCleaner) {
			if cleaner != nil && exec != nil {
				cleaner.RegisterWithName("SyncTaskExecutor", func() error {
					shutdownCtx, cancel := context.WithTimeout(context.Background(), cleanupStepTimeout)
					defer cancel()
					return exec.Shutdown(shutdownCtx)
				})
			}
		}))
	}
	// Wiki operation rows are durable, while their wake-up triggers may be
	// lost across a process restart (always in Lite mode, and in Redis mode if
	// persistence succeeded immediately before trigger enqueue failed). Re-arm
	// them only on worker-capable roles after the matching handlers are ready.
	if role.RunWorkers() || (!redisAvailable && role.RunHTTPAPI()) {
		must(container.Invoke(recoverPendingWikiTasks))
	}

	// BrowserSkill is registered when its manager is constructed, which is
	// early, so reverse-order cleanup would run it last. Force the manager
	// to exist, then run that hook first so a slow cron stop cannot leave
	// the daemon alive until the process is killed.
	must(container.Invoke(func(cleaner interfaces.ResourceCleaner, _ *browserskill.Manager) {
		cleaner.Promote("BrowserSkill")
	}))
	must(container.Invoke(startShellJobSweeper))
	// Background shell jobs shut down before the database and streams: their
	// watchers write terminal state locally and must not race the cleanup that
	// follows. Cleanup runs in reverse, so promote runs them first. A missing
	// name is a no-op, so the web build can invoke this without a local hook.
	must(container.Invoke(func(cleaner interfaces.ResourceCleaner, _ *service.ShellJobService) {
		cleaner.Promote("LocalShellJobs")
	}))

	// 账号系统 P0/P2：登录失败锁定 + 登录审计。
	// 放在最后：UserService 的依赖链很深（TenantService → 存储后端仓储等），
	// 只有全部 Provider 注册完才能构建；过早 Invoke 会报 missing type。
	// Redis 可用时跨实例一致（多副本部署必须）；nil 时退化为进程内计数。
	// 账号系统 P0/P2 + 阶段 B 多副本 Redis Pub/Sub 总线装配
	must(container.Invoke(func(
		svc interfaces.UserService, rdb *redis.Client, audit interfaces.AuditLogService,
		personalKB service.PersonalKBProvisioner, revocationStore *authrevocation.Store,
		auditHandler *handler.AuditLogHandler, orgSvc interfaces.OrgStructureService,
		retentionRunner *service.AuditLogRetentionRunner,
		presence *service.TeamPresenceAggregator, wfSvc *service.AgentWorkflowService,
	) {
		service.WireUserLoginGuard(svc, service.NewLoginGuard(rdb))
		service.WireUserLoginAudit(svc, audit)
		service.WireUserPersonalKBProvisioner(svc, personalKB)
		service.WireUserTokenRevocationStore(svc, revocationStore)
		auditHandler.SetOrgService(orgSvc)
		auditHandler.SetRetentionRunner(retentionRunner)
		if rdb != nil {
			presence.SetRedisClient(rdb)
			wfSvc.SetRedisClient(rdb)
		}
	}))

	// 延后挂载 IM 审批卡片分发器：等待全部服务 Provider 注册完毕后再 Invoke，避免 missing type。
	must(container.Invoke(func(
		cardSvc *service.IMApprovalCardService,
		orgCards service.OrgApprovalCardTarget,
		borrowCards service.BorrowApprovalCardTarget,
		docWiring service.DocWorkflowWiringTarget,
		userRepo interfaces.UserRepository,
	) {
		if cardSvc == nil {
			return
		}
		orgCards.SetApprovalCardDispatcher(cardSvc)
		borrowCards.SetApprovalCardDispatcher(cardSvc)
		if userRepo != nil {
			docWiring.SetUserRepository(userRepo)
		}
		docWiring.SetApprovalCardDispatcher(cardSvc)
	}))

	must(container.Invoke(orderProductionCleanups))

	logger.Infof(ctx, "[Container] Container initialization completed successfully")
	return container
}

// orderProductionCleanups establishes deterministic LIFO shutdown ordering:
// active workers/automations drain first, then background schedulers/services,
// then PoolUsageRecorder flushes buffered usage rows into BudgetQuotaService
// before BudgetQuotaService closes its Redis release workers, and finally
// underlying storage/transport clients (DocReader/Neo4j/Redis/Database) close last.
func orderProductionCleanups(cleaner interfaces.ResourceCleaner) {
	if cleaner == nil {
		return
	}
	cleaner.Promote("AutomationService")
	cleaner.Promote("AsynqServers")
	cleaner.Promote("SyncTaskExecutor")
	demoteFinalStageCleanups(cleaner,
		"PoolUsageRecorder",
		"BudgetQuotaService",
		"DocReader",
		"Neo4j",
		"DuckDB",
		"StreamManager",
		"AsynqInspector",
		"AsynqClient",
		"Redis",
		"Database",
	)
}

// registerChatLocalImageResolver wires the chat package's LocalImageResolver
// hook. Stored local:// URLs are relative to the resolved storage base dir and
// do NOT encode the owning tenant's configured PathPrefix, so resolving them to
// disk bytes requires rebuilding the FileService from that tenant's storage
// config. The owning tenant is parsed from the URL's first path segment, which
// correctly handles cross-tenant shared resources (e.g. shared KB images).
func registerChatLocalImageResolver(
	tenantRepo interfaces.TenantRepository,
	storageResolver interfaces.StorageBackendResolver,
	resourceCatalog interfaces.ResourceCatalog,
) {
	api.LocalImageResolver = func(storageURL string) ([]byte, bool) {
		// The object storage clients bound connection setup but leave the
		// transfer to this context, so give it a deadline: a chat turn must
		// not hang on one image whose download stalls.
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		physicalPath, resource, err := resourceCatalog.ResolvePath(ctx, storageURL)
		if err != nil {
			return nil, false
		}
		tenantID := secutils.ParseTenantIDFromStoragePath(physicalPath)
		if resource != nil {
			tenantID = resource.TenantID
		}
		if tenantID == 0 {
			return nil, false
		}
		tenant, err := tenantRepo.GetTenantByID(ctx, tenantID)
		if err != nil || tenant == nil {
			return nil, false
		}
		baseDir := strings.TrimSpace(os.Getenv("LOCAL_STORAGE_BASE_DIR"))
		backendID, inner, scoped := types.ParseStorageBackendPath(physicalPath)
		if resource != nil && resource.StorageBackendID != "" {
			backendID = resource.StorageBackendID
		}
		providerPath := physicalPath
		if scoped {
			providerPath = inner
		}
		provider := types.ParseProviderScheme(providerPath)
		if provider == "" {
			provider = "local"
		}
		fileSvc, _, err := storageResolver.ResolveFileService(ctx, tenant, backendID, provider, baseDir)
		if err != nil {
			return nil, false
		}
		rc, err := fileSvc.GetFile(ctx, physicalPath)
		if err != nil {
			return nil, false
		}
		defer rc.Close()
		const maxLocalChatImageBytes = 64 << 20
		data, err := io.ReadAll(io.LimitReader(rc, maxLocalChatImageBytes+1))
		if err != nil || int64(len(data)) > maxLocalChatImageBytes {
			return nil, false
		}
		return data, true
	}
}

// must is a helper function for error handling
// Panics if the error is not nil, useful for configuration steps that must succeed
// Parameters:
//   - err: Error to check
func must(err error) {
	if err != nil {
		panic(err)
	}
}

// initLangfuse initializes the Langfuse ingestion client.
// Configuration is read from LANGFUSE_* environment variables (see
// website-docs/03-features/16-observability.md). Returns a disabled manager if credentials are absent —
// never an error — so deployments that don't use Langfuse are unaffected.
func initLangfuse() (*langfuse.Manager, error) {
	cfg := langfuse.LoadConfigFromEnv()
	return langfuse.Init(cfg)
}

// defaultModelMaxConcurrency is the per-model cap on concurrent background
// (ingestion/enrichment) chat calls when WEKNORA_MODEL_MAX_CONCURRENCY /
// model.max_concurrency is unset. summary / question / graph enrichment all
// share the same model, so this bounds their combined pressure on one provider
// across every replica. Interactive chat is never gated.
const defaultModelMaxConcurrency = 32

// resolveModelMaxConcurrency reads the per-model background concurrency limit
// from system settings / env, defaulting to defaultModelMaxConcurrency when
// unset. A configured value of 0 (or negative) is honoured and disables the
// governor — that is the supported way to turn throttling off via config/env.
func resolveModelMaxConcurrency(ss interfaces.SystemSettingService) int {
	if ss == nil {
		return defaultModelMaxConcurrency
	}
	return int(ss.GetInt(context.Background(), "model.max_concurrency",
		"WEKNORA_MODEL_MAX_CONCURRENCY", int64(defaultModelMaxConcurrency)))
}

// registerModelConcurrencyLimiter builds the Redis-backed per-model background
// concurrency governor (chat + vlm) and installs it. Only available with Redis
// (the shared semaphore backend); Lite mode uses registerLiteModelConcurrencyLimiter.
func registerModelConcurrencyLimiter(rdb *redis.Client, ss interfaces.SystemSettingService) {
	limit := resolveModelMaxConcurrency(ss)
	limiter.SetGovernor(limiter.NewRedisLimiter(rdb), limit)
	if limit <= 0 {
		logger.Infof(context.Background(),
			"[ModelLimiter] background concurrency governor DISABLED (model.max_concurrency<=0)")
		return
	}
	logger.Infof(context.Background(),
		"[ModelLimiter] background model concurrency governed per-model, limit=%d (distributed via redis)", limit)
}

// registerLiteModelConcurrencyLimiter installs an in-process per-model governor
// for Lite mode (no Redis). Lite runs a single process, so an in-process
// semaphore is sufficient to keep a background ingestion storm from bursting
// the whole worker pool against one provider.
func registerLiteModelConcurrencyLimiter(ss interfaces.SystemSettingService) {
	limit := resolveModelMaxConcurrency(ss)
	limiter.SetGovernor(limiter.NewLocalLimiter(), limit)
	if limit <= 0 {
		logger.Infof(context.Background(),
			"[ModelLimiter] background concurrency governor DISABLED (model.max_concurrency<=0)")
		return
	}
	logger.Infof(context.Background(),
		"[ModelLimiter] background model concurrency governed per-model, limit=%d (in-process, lite mode)", limit)
}

func initRedisClient(cleaner interfaces.ResourceCleaner) (*redis.Client, error) {
	cfg := common.ParseRedisClientConfigFromEnv()
	if !cfg.Enabled() {
		logger.Infof(context.Background(), "[Redis] No REDIS_ADDR or REDIS_SENTINEL_ADDRS configured, Redis disabled (Lite mode)")
		return nil, nil
	}
	client, err := common.NewRedisClientFromEnv(context.Background())
	if err != nil {
		return nil, fmt.Errorf("连接Redis失败: %w", err)
	}
	if cfg.IsSentinel() {
		logger.Infof(context.Background(), "[Redis] Connected via Sentinel HA (master=%s, sentinels=%d)", cfg.MasterName, len(cfg.SentinelAddrs))
	}
	registerFinalStageCleanup(cleaner, "Redis", client.Close)
	return client, nil
}

// ValidateStartupSecurity 校验生产模式（GIN_MODE=release）启动期必填安全密钥与对象存储凭据（任务137/#6）：
//   - JWT_SECRET 不能为空、不能是示例占位弱口令，且长度 >= 16 字节；
//   - SYSTEM_AES_KEY 必须配置且长度严格等于 32 字节（AES-256 要求）；
//   - 当 STORAGE_TYPE=minio 时，禁止空或默认 minioadmin 凭据。
func ValidateStartupSecurity(ginMode, jwtSecret, aesKey string) error {
	return service.ValidateProductionSecrets(ginMode, jwtSecret, aesKey)
}

// ValidateStartupSecurityFromEnv 从当前进程环境变量执行启动安全基线校验。
func ValidateStartupSecurityFromEnv() error {
	return ValidateStartupSecurity(
		os.Getenv("GIN_MODE"),
		os.Getenv("JWT_SECRET"),
		os.Getenv("SYSTEM_AES_KEY"),
	)
}

// resolvePostgresSSLMode 读取 DB_SSLMODE 环境变量，未设置或为空时默认 disable（兼容本地容器），
// 云托管 PostgreSQL（阿里云/腾讯云 RDS）可配置 require / verify-ca / verify-full（任务137/#4）。
func resolvePostgresSSLMode() string {
	if mode := strings.TrimSpace(os.Getenv("DB_SSLMODE")); mode != "" {
		return mode
	}
	return "disable"
}

// quoteLibpqDSNValue quotes a libpq keyword-value token whenever it is empty or
// contains characters significant to libpq key-value parsing (whitespace, `'`, `\`, `=`).
// Simple alphanumeric values remain unquoted for readability and test stability.
func quoteLibpqDSNValue(val string) string {
	needsQuote := val == ""
	if !needsQuote {
		for _, r := range val {
			if r <= ' ' || r == '\'' || r == '\\' || r == '=' {
				needsQuote = true
				break
			}
		}
	}
	if !needsQuote {
		return val
	}
	escaped := strings.ReplaceAll(val, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `'`, `\'`)
	return "'" + escaped + "'"
}

// buildPostgresGormDSN 构建 GORM PostgreSQL 连接串（key-value 格式，支持含空格/引号/反斜杠的强口令）。
func buildPostgresGormDSN(host, port, user, password, dbName, sslMode string) string {
	sslMode = strings.TrimSpace(sslMode)
	if sslMode == "" {
		sslMode = "disable"
	}
	return fmt.Sprintf(
		"host=%s port=%s user=%s password=%s dbname=%s sslmode=%s TimeZone=UTC",
		quoteLibpqDSNValue(host),
		quoteLibpqDSNValue(port),
		quoteLibpqDSNValue(user),
		quoteLibpqDSNValue(password),
		quoteLibpqDSNValue(dbName),
		quoteLibpqDSNValue(sslMode),
	)
}

// buildPostgresMigrateDSN 构建 golang-migrate PostgreSQL URL 连接串（对用户名、密码、库名与 sslmode 做 URL 安全转义）。
func buildPostgresMigrateDSN(
	host, port, user, password, dbName, sslMode, retrieveDriverRaw string,
) (migrateDSN string, skipEmbedding string) {
	sslMode = strings.TrimSpace(sslMode)
	if sslMode == "" {
		sslMode = "disable"
	}
	userInfo := url.UserPassword(user, password).String()
	encodedDBName := url.PathEscape(dbName)
	encodedSSLMode := url.QueryEscape(sslMode)

	retrieveDriver := strings.Split(retrieveDriverRaw, ",")
	skipEmbedding = "true"
	if slices.Contains(retrieveDriver, "postgres") {
		skipEmbedding = "false"
	}

	migrateDSN = fmt.Sprintf(
		"postgres://%s@%s:%s/%s?sslmode=%s&options=-c%%20app.skip_embedding=%s",
		userInfo,
		host,
		port,
		encodedDBName,
		encodedSSLMode,
		skipEmbedding,
	)
	return migrateDSN, skipEmbedding
}

// resolveAutoRecoverDirty decides whether dirty migration state triggers automatic
// Force(N-1)+retry recovery. In production (GIN_MODE=release), auto-recovery defaults
// to false so operators inspect partial DDL failures instead of blindly re-running;
// non-release dev/lite environments default to true unless explicitly set to "false".
func resolveAutoRecoverDirty(ginMode, rawEnv string) bool {
	trimmed := strings.TrimSpace(rawEnv)
	if trimmed != "" {
		return strings.EqualFold(trimmed, "true")
	}
	return !strings.EqualFold(strings.TrimSpace(ginMode), "release")
}

// isStrictAutoMigrate 判断自动迁移失败时是否应当 fail-fast 终止启动（任务137/#3）：
// 当 GIN_MODE=release 或 AUTO_MIGRATE_STRICT=true 时启用严格模式。
func isStrictAutoMigrate() bool {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("AUTO_MIGRATE_STRICT")), "true") {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(os.Getenv("GIN_MODE")), "release")
}

// handleAutoMigrateError 根据 strict 标志决定迁移失败时返回致命错误还是仅打印警告。
func handleAutoMigrateError(ctx context.Context, err error, strict bool) error {
	if err == nil {
		return nil
	}
	if strict {
		return fmt.Errorf("database migration failed in strict/release mode: %w", err)
	}
	logger.Warnf(ctx, "Database migration failed: %v", err)
	logger.Warnf(
		ctx,
		"Continuing with application startup. Please run migrations manually if needed.",
	)
	return nil
}

// initDatabase initializes database connection
// Creates and configures database connection based on environment configuration
// Supports multiple database backends (PostgreSQL)
// Parameters:
//   - cfg: Application configuration
//
// Returns:
//   - Configured database connection
//   - Error if connection fails
func initDatabase(cfg *config.Config, cleaner interfaces.ResourceCleaner) (*gorm.DB, error) {
	var dialector gorm.Dialector
	var migrateDSN string
	var sqliteDBPath string
	switch os.Getenv("DB_DRIVER") {
	case "postgres":
		sslMode := resolvePostgresSSLMode()
		gormDSN := buildPostgresGormDSN(
			os.Getenv("DB_HOST"),
			os.Getenv("DB_PORT"),
			os.Getenv("DB_USER"),
			os.Getenv("DB_PASSWORD"),
			os.Getenv("DB_NAME"),
			sslMode,
		)
		pgBouncerMode := isPgBouncerTransactionMode()
		if pgBouncerMode {
			dialector = postgres.New(postgres.Config{
				DSN:                  gormDSN,
				PreferSimpleProtocol: true,
			})
		} else {
			dialector = postgres.Open(gormDSN)
		}

		migrateHost, migratePort := resolveDirectMigrateHostPort()
		var skipEmbedding string
		migrateDSN, skipEmbedding = buildPostgresMigrateDSN(
			migrateHost,
			migratePort,
			os.Getenv("DB_USER"),
			os.Getenv("DB_PASSWORD"),
			os.Getenv("DB_NAME"),
			sslMode,
			os.Getenv("RETRIEVE_DRIVER"),
		)
		logger.Infof(context.Background(), "Skip embedding: %s", skipEmbedding)

		// Debug log (don't log password)
		logger.Infof(context.Background(), "DB Config: user=%s host=%s port=%s dbname=%s sslmode=%s pgbouncer=%v",
			os.Getenv("DB_USER"),
			os.Getenv("DB_HOST"),
			os.Getenv("DB_PORT"),
			os.Getenv("DB_NAME"),
			sslMode,
			pgBouncerMode,
		)
	case "sqlite":
		dbPath := os.Getenv("DB_PATH")
		if dbPath == "" {
			dbPath = "./data/weknora.db"
		}
		if dir := filepath.Dir(dbPath); dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("failed to create SQLite data directory %s: %w", dir, err)
			}
		}
		sqlite_vec.Auto()
		// #14：将 _busy_timeout 提升至 10s 缓冲并发等待，同时主写池保持 MaxOpenConns(1) 避免事务升级死锁。
		dsn := dbPath + "?_journal_mode=WAL&_busy_timeout=10000&_foreign_keys=on"
		dialector = sqlite.Open(dsn)
		sqliteDBPath = dbPath
		migrateDSN = "sqlite3://" + dbPath
		logger.Infof(context.Background(), "DB Config: driver=sqlite path=%s", dbPath)
	default:
		return nil, fmt.Errorf("unsupported database driver: %s", os.Getenv("DB_DRIVER"))
	}
	db, err := gorm.Open(dialector, &gorm.Config{
		NowFunc: func() time.Time {
			return time.Now().UTC()
		},
		Logger: newGormLogger(os.Stdout),
	})
	if err != nil {
		return nil, err
	}

	// Sanity check: dialect-specific code in services (notably the
	// vector_stores delete guard) compares Dialector.Name() to "postgres" /
	// "sqlite" string literals. A future driver swap that produces a
	// different name (e.g., a wrapper dialect for managed PG) would silently
	// fall back to the SQLite path, dropping the row-level X-lock. Catching
	// the mismatch at startup is loud and inexpensive.
	if name := db.Dialector.Name(); name != "postgres" && name != "sqlite" {
		return nil, fmt.Errorf(
			"unsupported gorm dialector %q; expected postgres or sqlite "+
				"(see vectorStoreService.isPostgres for impact)", name)
	}

	if os.Getenv("DB_DRIVER") == "sqlite" {
		sqlDB, err := db.DB()
		if err != nil {
			return nil, fmt.Errorf("failed to get underlying sql.DB: %w", err)
		}
		if err := sqlDB.Ping(); err != nil {
			return nil, fmt.Errorf("failed to ping SQLite database: %w", err)
		}
	}

	// Wire model parameter validation unconditionally (even when SQL schema
	// migrations run in an external Helm pre-install/pre-upgrade migrationJob
	// with AUTO_MIGRATE=false on App pods).
	types.ValidateModelParameters = modelruntime.ValidateRow

	// Run database migrations automatically (optional, can be disabled via env var)
	// To disable auto-migration, set AUTO_MIGRATE=false
	// To enable auto-recovery from dirty state in release mode, set AUTO_RECOVER_DIRTY=true
	if os.Getenv("AUTO_MIGRATE") != "false" {
		logger.Infof(context.Background(), "Running database migrations...")

		autoRecover := resolveAutoRecoverDirty(os.Getenv("GIN_MODE"), os.Getenv("AUTO_RECOVER_DIRTY"))
		migrationOpts := database.MigrationOptions{
			AutoRecoverDirty: autoRecover,
			SQLiteDBPath:     sqliteDBPath,
		}

		// Run base migrations (all versioned migrations including embeddings)
		// The embeddings migration will be conditionally executed based on skip_embedding parameter in DSN
		if err := database.RunMigrationsWithOptions(migrateDSN, migrationOpts); err != nil {
			if fatalErr := handleAutoMigrateError(context.Background(), err, isStrictAutoMigrate()); fatalErr != nil {
				return nil, fatalErr
			}
		}
	} else {
		logger.Infof(context.Background(), "Auto-migration is disabled (AUTO_MIGRATE=false)")
	}

	// Run idempotent post-migration bootstrap hooks even when AUTO_MIGRATE=false
	// (e.g. Kubernetes Helm deployments using migrationJob + external PostgreSQL).
	runPostMigrationBootstrap(context.Background(), db, config.ConfigDir())

	// Get underlying SQL DB object
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}

	// Configure connection pool parameters
	if os.Getenv("DB_DRIVER") == "sqlite" {
		// SQLite only supports one concurrent writer even in WAL mode.
		// Limiting to a single open connection serialises all DB access and
		// prevents "database is locked" errors from concurrent goroutines.
		sqlDB.SetMaxOpenConns(1)
	} else {
		sqlDB.SetMaxIdleConns(10)
		// 兜底最大连接数（#13）与空闲回收（#34）；若配置了 DB_MAX_OPEN_CONNS / DB_MAX_IDLE_CONNS / 生命周期则覆盖。
		sqlDB.SetMaxOpenConns(50)
		sqlDB.SetConnMaxIdleTime(5 * time.Minute)
		sqlDB.SetConnMaxLifetime(10 * time.Minute)
		applyDBPoolConfig(context.Background(), sqlDB)
	}
	if os.Getenv("DB_DRIVER") == "sqlite" {
		sqlDB.SetConnMaxLifetime(time.Duration(10) * time.Minute)
	}
	registerFinalStageCleanup(cleaner, "Database", sqlDB.Close)

	return db, nil
}

// runPostMigrationBootstrap executes idempotent post-migration hooks (pending storage
// backfill, sequence alignment, legacy storage backend registration, and declarative
// builtin_models.yaml loading). Extracted so external migration jobs (AUTO_MIGRATE=false)
// still execute these startup invariants.
func runPostMigrationBootstrap(ctx context.Context, db *gorm.DB, configDir string) {
	types.ValidateModelParameters = modelruntime.ValidateRow
	if db == nil {
		return
	}
	resolveStorageProviderPending(db)
	migrateLegacyStorageBackends(db)
	if err := types.LoadBuiltinModelsConfig(ctx, db, configDir); err != nil {
		logger.Warnf(ctx, "Load builtin models config failed: %v", err)
	}
}

// resolveStorageProviderPending replaces the "__pending_env__" sentinel in
// knowledge_bases.storage_provider_config with the actual STORAGE_TYPE from the environment.
// This runs once after SQL migrations to bind historical KBs to their real storage provider.
func resolveStorageProviderPending(db *gorm.DB) {
	storageType := strings.TrimSpace(os.Getenv("STORAGE_TYPE"))
	if storageType == "" {
		storageType = "local"
	}
	storageType = strings.ToLower(storageType)

	updateQuery := "UPDATE knowledge_bases SET storage_provider_config = ? WHERE " +
		"storage_provider_config IS NOT NULL AND json_valid(CAST(storage_provider_config AS TEXT)) AND " +
		"json_extract(CAST(storage_provider_config AS TEXT), '$.provider') = '__pending_env__'"
	if db.Dialector.Name() == "postgres" {
		updateQuery = "UPDATE knowledge_bases SET storage_provider_config = ? WHERE " +
			"storage_provider_config IS NOT NULL AND storage_provider_config->>'provider' = '__pending_env__'"
	}
	result := db.Exec(updateQuery, fmt.Sprintf(`{"provider":"%s"}`, storageType))
	if result.Error != nil {
		logger.Warnf(context.Background(), "Failed to resolve __pending_env__ storage providers: %v", result.Error)
	} else if result.RowsAffected > 0 {
		logger.Infof(context.Background(), "Resolved %d knowledge bases with __pending_env__ storage provider → %s", result.RowsAffected, storageType)
	}

	// Sync PostgreSQL sequences with actual MAX values to prevent duplicate key
	// errors. The old code assigned seq_id via SELECT MAX()+1 in application
	// code, which could push values past the DB sequence counter.
	syncSequences(db)

	// Reset any pending tasks left over from previous aborted runs (Lite App mode)
	resetPendingTasks(db)
}

// migrateLegacyStorageBackends backfills the storage_backends table from each
// workspace's legacy StorageEngineConfig (or environment defaults) and binds
// existing knowledge bases to the resulting backend.
//
// The table, columns and indexes are created by the SQL migrations
// (migrations/versioned/000068 for Postgres, migrations/sqlite/000000_init for
// SQLite); this step only handles data that cannot be expressed portably in
// SQL: environment snapshots, JSON→config mapping, AES-encrypted credentials,
// UUID generation and the per-startup refresh of env-backed aliases.
// The migration is idempotent: one legacy_alias row per tenant/provider.
func migrateLegacyStorageBackends(db *gorm.DB) {
	var tenants []*types.Tenant
	if err := db.Find(&tenants).Error; err != nil {
		logger.Warnf(context.Background(), "Failed to load workspaces for storage backend migration: %v", err)
		return
	}
	if len(tenants) == 0 {
		return
	}

	// Load every alias in a single query. Probing each tenant/provider pair with
	// First() makes GORM log "record not found" for every miss, which floods the
	// startup log with workspaces × providers lines on fresh installs.
	var aliases []*types.StorageBackend
	if err := db.Where("legacy_alias = ?", true).Find(&aliases).Error; err != nil {
		logger.Warnf(context.Background(), "Failed to load legacy storage aliases: %v", err)
		return
	}
	existingAliases := make(map[uint64]map[string]*types.StorageBackend, len(aliases))
	for _, alias := range aliases {
		byProvider := existingAliases[alias.TenantID]
		if byProvider == nil {
			byProvider = make(map[string]*types.StorageBackend)
			existingAliases[alias.TenantID] = byProvider
		}
		byProvider[alias.Provider] = alias
	}

	for _, tenant := range tenants {
		legacy := tenant.StorageEngineConfig
		defaultProvider := ""
		if legacy != nil {
			defaultProvider = strings.ToLower(strings.TrimSpace(legacy.DefaultProvider))
		}
		if defaultProvider == "" {
			defaultProvider = strings.ToLower(strings.TrimSpace(os.Getenv("STORAGE_TYPE")))
		}
		if defaultProvider == "" {
			defaultProvider = "local"
		}

		backendIDs := make(map[string]string)
		for _, provider := range storageallowlist.Supported() {
			if existing := existingAliases[tenant.ID][provider]; existing != nil {
				// Environment-backed aliases are snapshots, not user-owned config.
				// Refresh them at every startup so credential rotation does not
				// leave the persisted resolver on stale values. If the workspace
				// later gains an explicit legacy config, promote the alias to user
				// source and stop automatic refreshes.
				if existing.Source == types.StorageBackendSourceEnv {
					desired := types.StorageBackendFromLegacy(tenant.ID, provider, legacy)
					if desired == nil && provider == defaultProvider {
						desired = types.StorageBackendFromEnvironment(tenant.ID)
					}
					if desired != nil && desired.Provider == provider {
						_ = db.Model(&types.StorageBackend{}).
							Where("id = ?", existing.ID).
							Updates(map[string]interface{}{
								"name":       desired.Name,
								"config":     desired.Config,
								"source":     desired.Source,
								"status":     desired.Status,
								"updated_at": time.Now(),
							}).
							Error
					}
				}
				backendIDs[provider] = existing.ID
				continue
			}
			backend := types.StorageBackendFromLegacy(tenant.ID, provider, legacy)
			if backend == nil && provider == defaultProvider {
				backend = types.StorageBackendFromEnvironment(tenant.ID)
			}
			if backend == nil {
				continue
			}
			if err := db.Create(backend).Error; err != nil {
				logger.Warnf(
					context.Background(),
					"Failed to migrate %s storage for workspace %d: %v",
					provider,
					tenant.ID,
					err,
				)
				continue
			}
			backendIDs[provider] = backend.ID
		}
		if tenant.DefaultStorageBackendID == nil {
			if id := backendIDs[defaultProvider]; id != "" {
				if err := db.Model(&types.Tenant{}).Where("id = ?", tenant.ID).Update("default_storage_backend_id", id).Error; err != nil {
					logger.Warnf(
						context.Background(),
						"Failed to set default storage backend for workspace %d: %v",
						tenant.ID,
						err,
					)
				}
			}
		}

		var kbs []*types.KnowledgeBase
		if err := db.Where("tenant_id = ? AND storage_backend_id IS NULL", tenant.ID).Find(&kbs).Error; err != nil {
			continue
		}
		for _, kb := range kbs {
			provider := kb.GetStorageProvider()
			if provider == "" {
				provider = defaultProvider
			}
			if id := backendIDs[provider]; id != "" {
				_ = db.Model(&types.KnowledgeBase{}).
					Where("id = ? AND storage_backend_id IS NULL", kb.ID).
					Update("storage_backend_id", id).
					Error
			}
		}
	}
}

// syncSequences ensures PostgreSQL sequences for auto-increment columns (seq_id)
// are at least as high as the current MAX value in each table. This is needed
// because older code assigned seq_id via application-level MAX()+1, which could
// advance values past the DB sequence counter and cause duplicate key errors.
func syncSequences(db *gorm.DB) {
	if db.Dialector.Name() != "postgres" {
		return
	}
	pairs := [][2]string{
		{"chunks", "chunks_seq_id_seq"},
		{"knowledge_tags", "knowledge_tags_seq_id_seq"},
	}
	for _, p := range pairs {
		table, seq := p[0], p[1]
		sql := fmt.Sprintf(
			`SELECT setval('%s', GREATEST(nextval('%s'), (SELECT COALESCE(MAX(seq_id), 0) FROM %s)))`,
			seq, seq, table,
		)
		if err := db.Exec(sql).Error; err != nil {
			logger.Warnf(context.Background(), "Failed to sync sequence %s: %v", seq, err)
		} else {
			logger.Infof(context.Background(), "Synced sequence %s with table %s", seq, table)
		}
	}
}

// initFileService initializes file storage service
// Creates the appropriate file storage service based on configuration
// Supports multiple storage backends (MinIO, COS, local filesystem)
// Parameters:
//   - cfg: Application configuration
//
// Returns:
//   - Configured file service implementation
//   - Error if initialization fails
func initFileService(cfg *config.Config, catalog interfaces.ResourceCatalog) (interfaces.FileService, error) {
	inner, err := initRawFileService(cfg)
	if err != nil {
		return nil, err
	}
	if _, dummy := inner.(*file.DummyFileService); dummy {
		return file.NewResourceCatalogFileService(inner, catalog), nil
	}
	return file.NewGlobalResourceCatalogFileService(inner, catalog), nil
}

func initRawFileService(_ *config.Config) (interfaces.FileService, error) {
	storageType := strings.TrimSpace(os.Getenv("STORAGE_TYPE"))
	if storageType == "" {
		storageType = "local"
	}
	switch storageType {
	case "minio":
		if os.Getenv("MINIO_ENDPOINT") == "" ||
			os.Getenv("MINIO_ACCESS_KEY_ID") == "" ||
			os.Getenv("MINIO_SECRET_ACCESS_KEY") == "" ||
			os.Getenv("MINIO_BUCKET_NAME") == "" {
			return nil, fmt.Errorf("missing MinIO configuration")
		}
		return file.NewMinioFileService(
			os.Getenv("MINIO_ENDPOINT"),
			os.Getenv("MINIO_ACCESS_KEY_ID"),
			os.Getenv("MINIO_SECRET_ACCESS_KEY"),
			os.Getenv("MINIO_BUCKET_NAME"),
			strings.EqualFold(os.Getenv("MINIO_USE_SSL"), "true"),
		)
	case "cos":
		if os.Getenv("COS_BUCKET_NAME") == "" ||
			os.Getenv("COS_REGION") == "" ||
			os.Getenv("COS_SECRET_ID") == "" ||
			os.Getenv("COS_SECRET_KEY") == "" ||
			os.Getenv("COS_PATH_PREFIX") == "" {
			return nil, fmt.Errorf("missing COS configuration")
		}
		return file.NewCosFileServiceWithTempBucket(
			os.Getenv("COS_BUCKET_NAME"),
			os.Getenv("COS_REGION"),
			os.Getenv("COS_SECRET_ID"),
			os.Getenv("COS_SECRET_KEY"),
			os.Getenv("COS_PATH_PREFIX"),
			os.Getenv("COS_TEMP_BUCKET_NAME"),
			os.Getenv("COS_TEMP_REGION"),
		)
	case "tos":
		if os.Getenv("TOS_ENDPOINT") == "" ||
			os.Getenv("TOS_REGION") == "" ||
			os.Getenv("TOS_ACCESS_KEY") == "" ||
			os.Getenv("TOS_SECRET_KEY") == "" ||
			os.Getenv("TOS_BUCKET_NAME") == "" {
			return nil, fmt.Errorf("missing TOS configuration")
		}
		return file.NewTosFileServiceWithTempBucket(
			os.Getenv("TOS_ENDPOINT"),
			os.Getenv("TOS_REGION"),
			os.Getenv("TOS_ACCESS_KEY"),
			os.Getenv("TOS_SECRET_KEY"),
			os.Getenv("TOS_BUCKET_NAME"),
			os.Getenv("TOS_PATH_PREFIX"),
			os.Getenv("TOS_TEMP_BUCKET_NAME"), // 可选：临时桶名称（桶需配置生命周期规则自动过期）
			os.Getenv("TOS_TEMP_REGION"),      // 可选：临时桶 region，默认与主桶相同
		)
	case "s3":
		accessKey, secretKey := os.Getenv("S3_ACCESS_KEY"), os.Getenv("S3_SECRET_KEY")
		if os.Getenv("S3_REGION") == "" ||
			os.Getenv("S3_BUCKET_NAME") == "" ||
			(accessKey == "") != (secretKey == "") {
			return nil, fmt.Errorf("missing S3 configuration")
		}
		pathPrefix := os.Getenv("S3_PATH_PREFIX")
		if pathPrefix == "" {
			pathPrefix = "weknora/"
		}
		return file.NewS3FileService(
			os.Getenv("S3_ENDPOINT"),
			accessKey,
			secretKey,
			os.Getenv("S3_BUCKET_NAME"),
			os.Getenv("S3_REGION"),
			pathPrefix,
		)
	case "obs":
		if os.Getenv("OBS_ENDPOINT") == "" ||
			os.Getenv("OBS_ACCESS_KEY") == "" ||
			os.Getenv("OBS_SECRET_KEY") == "" ||
			os.Getenv("OBS_BUCKET_NAME") == "" {
			return nil, fmt.Errorf("missing OBS configuration")
		}
		obsRegion := os.Getenv("OBS_REGION")
		obsPathPrefix := os.Getenv("OBS_PATH_PREFIX")
		if obsPathPrefix == "" {
			obsPathPrefix = "weknora/"
		}
		return file.NewObsFileService(
			os.Getenv("OBS_ENDPOINT"),
			obsRegion,
			os.Getenv("OBS_ACCESS_KEY"),
			os.Getenv("OBS_SECRET_KEY"),
			os.Getenv("OBS_BUCKET_NAME"),
			obsPathPrefix,
		)
	case "oss":
		if os.Getenv("OSS_ENDPOINT") == "" ||
			os.Getenv("OSS_REGION") == "" ||
			os.Getenv("OSS_ACCESS_KEY") == "" ||
			os.Getenv("OSS_SECRET_KEY") == "" ||
			os.Getenv("OSS_BUCKET_NAME") == "" {
			return nil, fmt.Errorf("missing OSS configuration")
		}
		pathPrefix := os.Getenv("OSS_PATH_PREFIX")
		if pathPrefix == "" {
			pathPrefix = "weknora/"
		}
		return file.NewOssFileServiceWithTempBucket(
			os.Getenv("OSS_ENDPOINT"),
			os.Getenv("OSS_REGION"),
			os.Getenv("OSS_ACCESS_KEY"),
			os.Getenv("OSS_SECRET_KEY"),
			os.Getenv("OSS_BUCKET_NAME"),
			pathPrefix,
			os.Getenv("OSS_TEMP_BUCKET_NAME"),
			os.Getenv("OSS_TEMP_REGION"),
		)
	case "local":
		baseDir := os.Getenv("LOCAL_STORAGE_BASE_DIR")
		if baseDir == "" {
			baseDir = "/data/files"
		}
		externalURL := strings.TrimSpace(os.Getenv("APP_EXTERNAL_URL"))
		return file.NewLocalFileService(baseDir, externalURL), nil
	case "dummy":
		return file.NewDummyFileService(), nil
	default:
		return nil, fmt.Errorf("unsupported storage type: %s", storageType)
	}
}

// initRetrieveEngineRegistry initializes the retrieval engine registry
// Sets up and configures various search engine backends based on configuration
// Supports multiple retrieval engines (PostgreSQL, ElasticsearchV7, ElasticsearchV8)
// Parameters:
//   - db: Database connection
//   - cfg: Application configuration
//
// Returns:
//   - Configured retrieval engine registry
//   - Error if initialization fails
//
// newEnvQdrantClient builds the env-configured qdrant client, refusing a host
// whitelist-only mode does not admit before the client exists.
//
// These two clients are the one outbound path the dial-time guard cannot
// cover: gRPC resolves its own target through its dns resolver before calling
// any dialer, so by the time a dialer sees the address the name is gone and
// the query has already happened. Judging the configured name here is what
// keeps a non-whitelisted vector store host from ever being resolved (#3378).
func newEnvQdrantClient(host string, port int, apiKey string, useTLS bool) (*qdrant.Client, error) {
	if err := secutils.CheckSSRFWhitelistOnly(host); err != nil {
		return nil, err
	}
	return qdrant.NewClient(&qdrant.Config{Host: host, Port: port, APIKey: apiKey, UseTLS: useTLS})
}

// newEnvMilvusClient is newEnvQdrantClient's twin for the env-configured
// milvus client; its address carries the port, which the whitelist never
// matches on.
func newEnvMilvusClient(ctx context.Context, cfg *milvusclient.ClientConfig) (*milvusclient.Client, error) {
	host := cfg.Address
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if err := secutils.CheckSSRFWhitelistOnly(host); err != nil {
		return nil, err
	}
	return milvusclient.New(ctx, cfg)
}

type optionalRetrieveCleaner struct {
	dig.In
	Cleaner interfaces.ResourceCleaner `optional:"true"`
}

func initRetrieveEngineRegistry(
	db *gorm.DB, cfg *config.Config, auditSvc interfaces.AuditLogService,
	storeRepo interfaces.VectorStoreRepository, engineFactory interfaces.EngineFactory,
	opt optionalRetrieveCleaner,
) (interfaces.RetrieveEngineRegistry, error) {
	// storeRepo and engineFactory let the registry rebuild a store engine that
	// is absent from this process, which happens when startup skipped it after
	// a construction failure or when another instance registered it.
	registry := retriever.NewRetrieveEngineRegistry(storeRepo, engineFactory)
	retrieveDriver := strings.Split(os.Getenv("RETRIEVE_DRIVER"), ",")
	log := logger.GetLogger(context.Background())
	// Audit sink for OpenSearch driver events (index created / reindex). Driver
	// events fire under a tenant-scoped ctx at indexing time; the env-path
	// registration ctx below has no tenant, so those emits self-skip.
	auditSink := newAuditSinkAdapter(auditSvc)

	if slices.Contains(retrieveDriver, "postgres") {
		postgresRepo := postgresRepo.NewPostgresRetrieveEngineRepository(db)
		if err := registry.Register(
			retriever.NewKVHybridRetrieveEngine(postgresRepo, types.PostgresRetrieverEngineType),
		); err != nil {
			log.Errorf("Register postgres retrieve engine failed: %v", err)
		} else {
			log.Infof("Register postgres retrieve engine success")
		}
	}
	if slices.Contains(retrieveDriver, "sqlite") {
		sqliteRepo := sqliteRetrieverRepo.NewSQLiteRetrieveEngineRepository(db)
		if closer, ok := sqliteRepo.(io.Closer); ok && opt.Cleaner != nil {
			opt.Cleaner.RegisterWithName("SQLiteFTS5Optimizer", closer.Close)
		}
		if err := registry.Register(
			retriever.NewKVHybridRetrieveEngine(sqliteRepo, types.SQLiteRetrieverEngineType),
		); err != nil {
			log.Errorf("Register sqlite retrieve engine failed: %v", err)
		} else {
			log.Infof("Register sqlite retrieve engine success")
		}
	}
	if slices.Contains(retrieveDriver, "elasticsearch_v8") {
		client, err := elasticsearch.NewTypedClient(elasticsearch.Config{
			Addresses: []string{os.Getenv("ELASTICSEARCH_ADDR")},
			Username:  os.Getenv("ELASTICSEARCH_USERNAME"),
			Password:  os.Getenv("ELASTICSEARCH_PASSWORD"),
		})
		if err != nil {
			log.Errorf("Create elasticsearch_v8 client failed: %v", err)
		} else {
			elasticsearchRepo := elasticsearchRepoV8.NewElasticsearchEngineRepository(client, cfg, nil)
			if err := registry.Register(
				retriever.NewKVHybridRetrieveEngine(
					elasticsearchRepo, types.ElasticsearchRetrieverEngineType,
				),
			); err != nil {
				log.Errorf("Register elasticsearch_v8 retrieve engine failed: %v", err)
			} else {
				log.Infof("Register elasticsearch_v8 retrieve engine success")
			}
		}
	}

	if slices.Contains(retrieveDriver, "elasticsearch_v7") {
		client, err := esv7.NewClient(esv7.Config{
			Addresses: []string{os.Getenv("ELASTICSEARCH_ADDR")},
			Username:  os.Getenv("ELASTICSEARCH_USERNAME"),
			Password:  os.Getenv("ELASTICSEARCH_PASSWORD"),
		})
		if err != nil {
			log.Errorf("Create elasticsearch_v7 client failed: %v", err)
		} else {
			elasticsearchRepo := elasticsearchRepoV7.NewElasticsearchEngineRepository(client, cfg, nil)
			if err := registry.Register(
				retriever.NewKVHybridRetrieveEngine(
					elasticsearchRepo, types.ElasticsearchRetrieverEngineType,
				),
			); err != nil {
				log.Errorf("Register elasticsearch_v7 retrieve engine failed: %v", err)
			} else {
				log.Infof("Register elasticsearch_v7 retrieve engine success")
			}
		}
	}

	if slices.Contains(retrieveDriver, "opensearch") {
		cc := &types.ConnectionConfig{
			Addr:               os.Getenv("OPENSEARCH_ADDR"),
			Username:           os.Getenv("OPENSEARCH_USERNAME"),
			Password:           os.Getenv("OPENSEARCH_PASSWORD"),
			InsecureSkipVerify: strings.EqualFold(os.Getenv("OPENSEARCH_INSECURE_SKIP_VERIFY"), "true"),
		}
		client, err := openSearchRepo.NewOpenSearchClient(cc)
		if err != nil {
			log.Errorf("Create opensearch client failed: %v", err)
		} else if repo, err := openSearchRepo.NewRepository(
			context.Background(), client, "", nil, openSearchRepo.WithAuditSink(auditSink),
		); err != nil {
			log.Errorf("Create opensearch repository failed: %v", err)
		} else if err := registry.Register(
			retriever.NewKVHybridRetrieveEngine(repo, types.OpenSearchRetrieverEngineType),
		); err != nil {
			log.Errorf("Register opensearch retrieve engine failed: %v", err)
		} else {
			log.Infof("Register opensearch retrieve engine success")
		}
	}

	if slices.Contains(retrieveDriver, "qdrant") {
		store := types.FindEnvVectorStore("qdrant", os.Getenv, "__env_qdrant__")
		cc := store.ConnectionConfig

		log.Infof("Connecting to Qdrant at %s:%d (TLS: %v)", cc.Host, cc.Port, cc.UseTLS)

		client, err := newEnvQdrantClient(cc.Host, cc.Port, cc.APIKey, cc.UseTLS)
		if err != nil {
			log.Errorf("Create qdrant client failed: %v", err)
		} else {
			qdrantRepository := qdrantRepo.NewQdrantRetrieveEngineRepository(client, &store.IndexConfig)
			if err := registry.Register(
				retriever.NewKVHybridRetrieveEngine(
					qdrantRepository, types.QdrantRetrieverEngineType,
				),
			); err != nil {
				log.Errorf("Register qdrant retrieve engine failed: %v", err)
			} else {
				log.Infof("Register qdrant retrieve engine success")
			}
		}
	}
	if slices.Contains(retrieveDriver, "weaviate") {
		weaviateHost := os.Getenv("WEAVIATE_HOST")
		if weaviateHost == "" {
			// Docker compose default (service name inside network)
			weaviateHost = "weaviate:8080"
		}
		weaviateGrpcAddress := os.Getenv("WEAVIATE_GRPC_ADDRESS")
		if weaviateGrpcAddress == "" {
			weaviateGrpcAddress = "weaviate:50051"
		}
		weaviateScheme := os.Getenv("WEAVIATE_SCHEME")
		if weaviateScheme == "" {
			weaviateScheme = "http"
		}
		var authConfig auth.Config
		if strings.EqualFold(strings.TrimSpace(os.Getenv("WEAVIATE_AUTH_ENABLED")), "true") {
			if apiKey := strings.TrimSpace(os.Getenv("WEAVIATE_API_KEY")); apiKey != "" {
				authConfig = auth.ApiKey{Value: apiKey}
			}
		}
		weaviateClient, err := weaviate.NewClient(weaviate.Config{
			Host: weaviateHost,
			GrpcConfig: &wgrpc.Config{
				Host: weaviateGrpcAddress,
			},
			Scheme:     weaviateScheme,
			AuthConfig: authConfig,
		})
		if err != nil {
			log.Errorf("Create weaviate client failed: %v", err)
		} else {
			weaviateRepository := weaviateRepo.NewWeaviateRetrieveEngineRepository(weaviateClient, nil)
			if err := registry.Register(
				retriever.NewKVHybridRetrieveEngine(
					weaviateRepository, types.WeaviateRetrieverEngineType,
				),
			); err != nil {
				log.Errorf("Register weaviate retrieve engine failed: %v", err)
			} else {
				log.Infof("Register weaviate retrieve engine success")
			}
		}
	}
	if slices.Contains(retrieveDriver, "milvus") {
		milvusCfg := milvusclient.ClientConfig{
			DialOptions: []grpc.DialOption{grpc.WithTimeout(5 * time.Second)},
		}
		milvusAddress := os.Getenv("MILVUS_ADDRESS")
		if milvusAddress == "" {
			milvusAddress = "localhost:19530"
		}
		milvusCfg.Address = milvusAddress
		milvusUsername := os.Getenv("MILVUS_USERNAME")
		if milvusUsername != "" {
			milvusCfg.Username = milvusUsername
		}
		milvusPassword := os.Getenv("MILVUS_PASSWORD")
		if milvusPassword != "" {
			milvusCfg.Password = milvusPassword
		}
		milvusDBName := os.Getenv("MILVUS_DB_NAME")
		if milvusDBName != "" {
			milvusCfg.DBName = milvusDBName
		}
		milvusCli, err := newEnvMilvusClient(context.Background(), &milvusCfg)
		if err != nil {
			log.Errorf("Create milvus client failed: %v", err)
		} else {
			milvusRepository := milvusRepo.NewMilvusRetrieveEngineRepository(milvusCli, nil)
			if err := registry.Register(
				retriever.NewKVHybridRetrieveEngine(
					milvusRepository, types.MilvusRetrieverEngineType,
				),
			); err != nil {
				log.Errorf("Register milvus retrieve engine failed: %v", err)
			} else {
				log.Infof("Register milvus retrieve engine success")
			}
		}
	}
	if slices.Contains(retrieveDriver, "doris") {
		dorisAddr := os.Getenv("DORIS_ADDR")
		if dorisAddr == "" {
			// docker-compose 默认服务名 + Doris FE MySQL 端口
			dorisAddr = "doris-fe:9030"
		}
		dorisDatabase := os.Getenv("DORIS_DATABASE")
		if dorisDatabase == "" {
			dorisDatabase = "weknora"
		}
		dorisUsername := os.Getenv("DORIS_USERNAME")
		if dorisUsername == "" {
			dorisUsername = "root"
		}
		dorisPassword := os.Getenv("DORIS_PASSWORD")
		dorisHTTPPort := 8030
		if portStr := os.Getenv("DORIS_HTTP_PORT"); portStr != "" {
			if port, err := strconv.Atoi(portStr); err == nil {
				dorisHTTPPort = port
			}
		}

		dsn := fmt.Sprintf("%s:%s@tcp(%s)/%s?charset=utf8mb4&parseTime=true&loc=Local&interpolateParams=true",
			dorisUsername, dorisPassword, dorisAddr, dorisDatabase)
		dorisDB, err := sql.Open("mysql", dsn)
		if err != nil {
			log.Errorf("Create doris client failed: %v", err)
		} else {
			dorisDB.SetMaxOpenConns(20)
			dorisDB.SetMaxIdleConns(5)
			dorisDB.SetConnMaxLifetime(time.Hour)

			httpBase := "http://" + hostFromAddr(dorisAddr) + ":" + strconv.Itoa(dorisHTTPPort)
			dorisRepository := dorisRepo.NewDorisRetrieveEngineRepository(
				dorisDB, httpBase, dorisUsername, dorisPassword, dorisDatabase, nil,
			)
			if err := registry.Register(
				retriever.NewKVHybridRetrieveEngine(
					dorisRepository, types.DorisRetrieverEngineType,
				),
			); err != nil {
				log.Errorf("Register doris retrieve engine failed: %v", err)
			} else {
				log.Infof("Register doris retrieve engine success: %s db=%s", dorisAddr, dorisDatabase)
			}
		}
	}
	if slices.Contains(retrieveDriver, "tencent_vectordb") {
		addr := os.Getenv("TENCENT_VECTORDB_ADDR")
		username := os.Getenv("TENCENT_VECTORDB_USERNAME")
		apiKey := os.Getenv("TENCENT_VECTORDB_API_KEY")
		if addr == "" || username == "" || apiKey == "" {
			log.Errorf("Missing Tencent VectorDB configuration")
		} else {
			client, err := tcvectordb.NewRpcClient(addr, username, apiKey, &tcvectordb.ClientOption{
				ReadConsistency: tcvectordb.EventualConsistency,
				Timeout:         10 * time.Second,
			})
			if err != nil {
				log.Errorf("Create tencent_vectordb client failed: %v", err)
			} else {
				tencentRepository := tencentVectorDBRepo.NewTencentVectorDBRetrieveEngineRepository(
					client,
					os.Getenv("TENCENT_VECTORDB_DATABASE"),
					nil,
				)
				if err := registry.Register(
					retriever.NewKVHybridRetrieveEngine(
						tencentRepository, types.TencentVectorDBRetrieverEngineType,
					),
				); err != nil {
					log.Errorf("Register tencent_vectordb retrieve engine failed: %v", err)
				} else {
					log.Infof("Register tencent_vectordb retrieve engine success")
				}
			}
		}
	}
	// ─── DB store registration (byStoreID) ───
	if storeReg, ok := registry.(*retriever.RetrieveEngineRegistry); ok {
		loadDBStoresIntoRegistry(storeReg, db, cfg, auditSink)
	}

	return registry, nil
}

// loadDBStoresIntoRegistry loads VectorStore records from DB and registers them
// in the registry's byStoreID map. Failures are logged and skipped (non-fatal).
func loadDBStoresIntoRegistry(
	storeRegistry interfaces.StoreRegistry, db *gorm.DB, cfg *config.Config, auditSink openSearchRepo.AuditSink,
) {
	ctx := context.Background()
	log := logger.GetLogger(ctx)

	var stores []types.VectorStore
	// GORM soft delete automatically adds "deleted_at IS NULL" condition
	if err := db.Find(&stores).Error; err != nil {
		log.Warnf("Failed to load vector stores from DB: %v", err)
		return
	}

	if len(stores) == 0 {
		return
	}

	log.Infof("Loading %d vector store(s) from database", len(stores))
	for _, store := range stores {
		svc, err := createEngineServiceFromStore(ctx, store, db, cfg, auditSink)
		if err != nil {
			log.Errorf("Failed to create engine for store %s (%s): %v", store.ID, store.Name, err)
			continue
		}
		storeRegistry.RegisterWithStoreID(store.ID, svc)
		log.Infof("Registered DB vector store: id=%s, name=%s, engine=%s", store.ID, store.Name, store.EngineType)
	}
}

// initAntsPool initializes the goroutine pool
// Creates a managed goroutine pool for concurrent task execution
// Parameters:
//   - cfg: Application configuration
//
// Returns:
//   - Configured goroutine pool
//   - Error if initialization fails
func initAntsPool(cfg *config.Config) (*ants.Pool, error) {
	// Default to 5 if not specified in config
	poolSize := os.Getenv("CONCURRENCY_POOL_SIZE")
	if poolSize == "" {
		poolSize = "5"
	}
	poolSizeInt, err := strconv.Atoi(poolSize)
	if err != nil {
		return nil, err
	}
	// Set up the pool with pre-allocation for better performance
	return ants.NewPool(poolSizeInt, ants.WithPreAlloc(true))
}

// registerPoolCleanup registers the goroutine pool for cleanup
// Ensures proper cleanup of the goroutine pool when application shuts down
// Parameters:
//   - pool: Goroutine pool
//   - cleaner: Resource cleaner
func registerPoolCleanup(pool *ants.Pool, cleaner interfaces.ResourceCleaner) {
	cleaner.RegisterWithName("AntsPool", func() error {
		pool.Release()
		return nil
	})
}

// registerLangfuseCleanup ensures buffered Langfuse events are flushed on
// shutdown. A 5-second timeout matches other external-service cleanups and
// balances data durability against a slow remote endpoint holding up exit.
func registerLangfuseCleanup(mgr *langfuse.Manager, cleaner interfaces.ResourceCleaner) {
	if mgr == nil {
		return
	}
	cleaner.RegisterWithName("Langfuse", func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return mgr.Shutdown(ctx)
	})
}

// registerMCPCleanup closes MCP connections on shutdown, so remote servers see
// their sessions end instead of waiting for them to time out.
func registerMCPCleanup(mgr *mcp.MCPManager, cleaner interfaces.ResourceCleaner) {
	cleaner.RegisterWithName("MCPManager", func() error {
		mgr.Shutdown()
		return nil
	})
}

// initDocReaderClient initializes the DocumentReader client (lightweight API).
func initDocReaderClient(cfg *config.Config, cleaner interfaces.ResourceCleaner) (interfaces.DocumentReader, error) {
	addr := strings.TrimSpace(os.Getenv("DOCREADER_ADDR"))
	transport := strings.TrimSpace(os.Getenv("DOCREADER_TRANSPORT"))
	if transport == "" {
		transport = "grpc"
	}
	if addr == "" {
		logger.Infof(context.Background(), "[DocConverter] No DOCREADER_ADDR configured, starting disconnected")
	}
	transport = strings.ToLower(transport)
	switch transport {
	case "http", "https":
		if addr != "" && !strings.HasPrefix(addr, "http://") && !strings.HasPrefix(addr, "https://") {
			addr = "http://" + addr
		}
		return docparser.NewHTTPDocumentReader(addr)
	default:
		reader, err := docparser.NewGRPCDocumentReader(addr)
		if err != nil {
			return nil, err
		}
		if reader != nil {
			registerFinalStageCleanup(cleaner, "DocReader", reader.Close)
		}
		return reader, nil
	}
}

// initOllamaService initializes the Ollama service client
// Creates a client for interacting with Ollama API for model inference
// Parameters:
//   - None
//
// Returns:
//   - Configured Ollama service client
//   - Error if initialization fails
func initOllamaService() (*ollama.OllamaService, error) {
	// Get Ollama service from existing factory function
	return ollama.GetOllamaService()
}

func initNeo4jClient(cleaner interfaces.ResourceCleaner) (neo4j.Driver, error) {
	ctx := context.Background()
	if strings.ToLower(os.Getenv("NEO4J_ENABLE")) != "true" {
		logger.Debugf(ctx, "NOT SUPPORT RETRIEVE GRAPH")
		return nil, nil
	}
	uri := os.Getenv("NEO4J_URI")
	username := os.Getenv("NEO4J_USERNAME")
	password := os.Getenv("NEO4J_PASSWORD")

	// Retry configuration
	maxRetries := 30                 // Max retry attempts
	retryInterval := 2 * time.Second // Wait between retries

	var driver neo4j.Driver
	var err error

	for attempt := 1; attempt <= maxRetries; attempt++ {
		driver, err = neo4j.NewDriver(uri, neo4j.BasicAuth(username, password, ""))
		if err != nil {
			logger.Warnf(ctx, "Failed to create Neo4j driver (attempt %d/%d): %v", attempt, maxRetries, err)
			time.Sleep(retryInterval)
			continue
		}

		err = driver.VerifyAuthentication(ctx, nil)
		if err == nil {
			if attempt > 1 {
				logger.Infof(ctx, "Successfully connected to Neo4j after %d attempts", attempt)
			}
			registerFinalStageCleanup(cleaner, "Neo4j", func() error {
				closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				return driver.Close(closeCtx)
			})
			return driver, nil
		}

		logger.Warnf(ctx, "Failed to verify Neo4j authentication (attempt %d/%d): %v", attempt, maxRetries, err)
		driver.Close(ctx)
		time.Sleep(retryInterval)
	}

	return nil, fmt.Errorf("failed to connect to Neo4j after %d attempts: %w", maxRetries, err)
}

func NewDuckDB() (*sql.DB, error) {
	sqlDB, err := sql.Open("duckdb", ":memory:")
	if err != nil {
		return nil, fmt.Errorf("failed to open duckdb: %w", err)
	}

	// Try to install and load required extensions unless explicitly disabled.
	//   - spatial: used for st_read_meta() to enumerate layer (sheet) names from .xlsx/.xls
	//   - excel:   used for read_xlsx() which gives proper type inference per sheet
	//
	// INSTALL hits extensions.duckdb.org (public internet). In locked-down
	// runtimes with no egress, set DUCKDB_SKIP_EXTENSION_LOAD=1 to avoid a
	// startup hang; xlsx/xls ingest may fail later without these extensions.
	if strings.EqualFold(os.Getenv("DUCKDB_SKIP_EXTENSION_LOAD"), "true") ||
		os.Getenv("DUCKDB_SKIP_EXTENSION_LOAD") == "1" {
		logger.Infof(context.Background(),
			"[DuckDB] Skipping spatial/excel extension install/load "+
				"(DUCKDB_SKIP_EXTENSION_LOAD is set; xlsx ingest may fail without them)")
	} else {
		for _, ext := range []string{"spatial", "excel"} {
			loadCtx, loadCancel := context.WithTimeout(context.Background(), 10*time.Second)
			_, loadErr := sqlDB.ExecContext(loadCtx, fmt.Sprintf("LOAD %s;", ext))
			loadCancel()
			if loadErr == nil {
				continue
			}
			installCtx, installCancel := context.WithTimeout(context.Background(), 10*time.Second)
			if _, err := sqlDB.ExecContext(installCtx, fmt.Sprintf("INSTALL %s;", ext)); err != nil {
				logger.Warnf(installCtx, "[DuckDB] Failed to install %s extension: %v", ext, err)
			}
			if _, err := sqlDB.ExecContext(installCtx, fmt.Sprintf("LOAD %s;", ext)); err != nil {
				logger.Warnf(installCtx, "[DuckDB] Failed to load %s extension: %v", ext, err)
			}
			installCancel()
		}
	}

	return sqlDB, nil
}

// registerWebSearchProviders registers all web search provider types to the registry.
// Each provider type is registered with its factory function that accepts parameters.
// Provider instances are created on-demand when tenants configure them.
func registerWebSearchProviders(registry *infra_web_search.Registry) {
	for _, spec := range []infra_web_search.Spec{
		{Type: "duckduckgo", Search: infra_web_search.NewDuckDuckGoProvider},
		{Type: "google", Search: infra_web_search.NewGoogleProvider},
		{Type: "bing", Search: infra_web_search.NewBingProvider},
		{Type: "tavily", Search: infra_web_search.NewTavilyProvider},
		{Type: "ollama", Search: infra_web_search.NewOllamaProvider},
		{Type: "baidu", Search: infra_web_search.NewBaiduProvider},
		{Type: "searxng", Search: infra_web_search.NewSearxngProvider},
		{Type: "keenable", Search: infra_web_search.NewKeenableProvider},
		{Type: "zhipu", Search: infra_web_search.NewZhipuProvider},
		{Type: "exa", Search: infra_web_search.NewExaProvider},
		{Type: "metaso", Search: infra_web_search.NewMetasoProvider},
		{Type: "bocha", Search: infra_web_search.NewBochaProvider},
	} {
		registry.Add(spec)
	}
	registry.Add(infra_web_search.Spec{Type: "brave", Filters: true, Search: infra_web_search.NewBraveProvider})
	registry.Add(infra_web_search.Spec{Type: "serply", Filters: true, Search: infra_web_search.NewSerplyProvider})
	registry.Add(infra_web_search.Spec{
		Type: "deepseek", Search: infra_web_search.NewDeepSeekProvider, Fetch: infra_web_search.NewDeepSeekFetch,
	})
	registry.Add(infra_web_search.Spec{Type: "searchapi", Filters: true, Search: infra_web_search.NewSearchAPIProvider})
}

// registerIMService registers adapter factories, loads enabled channels, and
// wires the process-lifetime shutdown hook. Each platform's factory lives in
// its own subpackage to keep this file focused on wiring.
func registerIMService(imService *imPkg.Service, cleaner interfaces.ResourceCleaner) {
	imService.RegisterAdapterFactory("wecom", wecom.NewFactory())
	imService.RegisterAdapterFactory("feishu", feishu.NewFactory(feishu.RegionFeishu))
	// Lark is Feishu's international cloud: same adapter, different host/tenant.
	imService.RegisterAdapterFactory("lark", feishu.NewFactory(feishu.RegionLark))
	imService.RegisterAdapterFactory("slack", slack.NewFactory())
	imService.RegisterAdapterFactory("telegram", telegram.NewFactory())
	imService.RegisterAdapterFactory("dingtalk", dingtalk.NewFactory())
	imService.RegisterAdapterFactory("mattermost", mattermost.NewFactory())
	imService.RegisterAdapterFactory("wechat", wechat.NewFactory())
	imService.RegisterAdapterFactory("qqbot", qqbot.NewFactory())
	imService.RegisterAdapterFactory("yunzhijia", yunzhijia.NewFactory())

	// Load and start all enabled channels from database only on IM-gateway roles (all|scheduler).
	if !appruntime.ActiveProcessRole().RunIMGateway() {
		logger.Infof(context.Background(), "[IM] Adapter factories registered; skipping gateway channel connections (role=%s)", appruntime.ActiveProcessRole())
		return
	}
	if err := imService.LoadAndStartChannels(); err != nil {
		logger.Warnf(context.Background(), "[IM] Failed to load channels from database: %v", err)
	}

	cleaner.RegisterWithName("IMService", func() error {
		imService.Stop()
		return nil
	})
}

// initConnectorRegistry creates and populates the connector registry with all available connectors.
// Aggregates registration errors via errors.Join so a misconfigured or duplicated connector fails
// container initialization loudly instead of silently disabling the feature at runtime.
func initConnectorRegistry() (*datasource.ConnectorRegistry, error) {
	registry := datasource.NewConnectorRegistry()

	var errs error
	if err := registry.Register(wiki.NewConnector(core.RegionFeishu)); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register feishu connector: %w", err))
	}
	// Lark is Feishu's international cloud: same connector, different host/tenant.
	if err := registry.Register(wiki.NewConnector(core.RegionLark)); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register lark connector: %w", err))
	}
	// Feishu/Lark Drive (云盘) mode: different connector type so the registry
	// dispatches to the Drive connector. Shares core.Client/Region/export logic
	// with the wiki connector. See 飞书云盘数据源设计.md / ADR-0001.
	if err := registry.Register(drive.NewDriveConnector(core.RegionFeishuDrive)); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register feishu_drive connector: %w", err))
	}
	if err := registry.Register(drive.NewDriveConnector(core.RegionLarkDrive)); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register lark_drive connector: %w", err))
	}
	if err := registry.Register(notionConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register notion connector: %w", err))
	}
	if err := registry.Register(confluenceConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register confluence connector: %w", err))
	}
	if err := registry.Register(yuqueConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register yuque connector: %w", err))
	}
	if err := registry.Register(dingtalkConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register dingtalk connector: %w", err))
	}
	if err := registry.Register(imaConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register ima connector: %w", err))
	}
	if err := registry.Register(rssConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register rss connector: %w", err))
	}
	if err := registry.Register(gitlabConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register gitlab connector: %w", err))
	}
	if err := registry.Register(seafileConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register seafile connector: %w", err))
	}
	if err := registry.Register(nextcloudConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register nextcloud connector: %w", err))
	}

	// Future connectors will be registered here:
	// if err := registry.Register(githubConnector.NewConnector()); err != nil { ... }

	if errs != nil {
		return nil, errs
	}
	return registry, nil
}

// startDataSourceScheduler starts the data source cron scheduler and registers cleanup.
func startDataSourceScheduler(scheduler *datasource.Scheduler, cleaner interfaces.ResourceCleaner) {
	if !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	if err := scheduler.Start(context.Background()); err != nil {
		logger.Warnf(context.Background(), "[Container] data source scheduler start failed: %v", err)
	}

	cleaner.RegisterWithName("DataSourceScheduler", func() error {
		scheduler.StopWithin(cleanupStepTimeout)
		return nil
	})
}

// startHousekeepingService starts the knowledge housekeeping cron and registers
// cleanup. This is the safety net that recovers any knowledge stuck in
// "processing" past a configurable threshold (see HousekeepingService for
// rationale). Best-effort: a startup error is logged but does NOT abort the
// container — the rest of the system stays usable.
func startHousekeepingService(svc *service.HousekeepingService, cleaner interfaces.ResourceCleaner) {
	if svc == nil || !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	if err := svc.Start(context.Background()); err != nil {
		logger.Warnf(context.Background(), "[Container] housekeeping start failed: %v", err)
	}
	cleaner.RegisterWithName("KnowledgeHousekeeping", func() error {
		svc.StopWithin(cleanupStepTimeout)
		return nil
	})
}

func startAgentWorkflowScheduler(sched *service.AgentWorkflowScheduler, cleaner interfaces.ResourceCleaner) {
	if sched == nil || !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	sched.Start(context.Background())
	cleaner.RegisterWithName("AgentWorkflowScheduler", func() error {
		sched.Stop()
		return nil
	})
}

// startTenantSkillReaper starts the stuck-install / orphan-snapshot cron and
// registers cleanup. Best-effort: a startup error is logged but does NOT abort
// the container — the rest of the system stays usable.
func startTenantSkillReaper(svc *service.TenantSkillService, cleaner interfaces.ResourceCleaner) {
	if svc == nil || !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	if err := svc.Start(context.Background()); err != nil {
		logger.Warnf(context.Background(), "[Container] tenant skill reaper start failed: %v", err)
	}
	cleaner.RegisterWithName("TenantSkillReaper", func() error {
		svc.StopWithin(cleanupStepTimeout)
		return nil
	})
}

// startForkSnapshotReaper collects snapshots of forks that were never opened.
// Best-effort: a wiring gap is logged but does NOT abort the container.
func startForkSnapshotReaper(reaper *service.ForkSnapshotReaper, cleaner interfaces.ResourceCleaner) {
	if !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	if reaper == nil {
		logger.Warnf(context.Background(), "[Container] fork snapshot reaper unavailable")
		return
	}
	if cleaner == nil {
		logger.Warnf(context.Background(), "[Container] fork snapshot reaper start failed: resource cleaner missing")
		return
	}
	stop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if _, err := reaper.ReapOnce(context.Background()); err != nil {
					logger.Warnf(context.Background(), "[ForkSnapshotReaper] reap failed: %v", err)
				}
			case <-stop:
				return
			}
		}
	}()
	cleaner.RegisterWithName("ForkSnapshotReaper", func() error {
		close(stop)
		return nil
	})
}

// startAgentPromptReaper takes over prompts whose owner stopped renewing its
// lease and suspended prompts past their expiry, so a crash never leaves a
// prompt or its run open forever.
func startAgentPromptReaper(runs *service.SuspendedRunService, cleaner interfaces.ResourceCleaner) {
	if !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	stop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if _, err := runs.Reap(context.Background(), time.Now()); err != nil {
					logger.Warnf(context.Background(), "[AgentPromptReaper] reap failed: %v", err)
				}
			case <-stop:
				return
			}
		}
	}()
	cleaner.RegisterWithName("AgentPromptReaper", func() error {
		close(stop)
		return nil
	})
}

// startUserMachineGC reclaims empty user machines hourly. Every replica runs
// the ticker; the Redis lock inside RunOnce lets one of them scan.
func startUserMachineGC(gc *sandboxalloc.UserMachineGC, cleaner interfaces.ResourceCleaner) {
	if !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	if gc == nil || cleaner == nil {
		logger.Warnf(context.Background(), "[Container] user machine GC unavailable")
		return
	}
	stop := make(chan struct{})
	go func() {
		timer := time.NewTimer(2 * time.Minute)
		defer timer.Stop()
		for {
			select {
			case <-timer.C:
				if _, err := gc.RunOnce(context.Background()); err != nil {
					logger.Warnf(context.Background(), "[UserMachineGC] run failed: %v", err)
				}
				timer.Reset(sandboxalloc.UserMachineGCInterval)
			case <-stop:
				return
			}
		}
	}()
	cleaner.RegisterWithName("UserMachineGC", func() error {
		close(stop)
		return nil
	})
}

// startTemporaryDocumentCleanup removes expired session attachments and their
// extracted images. The durable expiry timestamp is the source of truth; the
// ticker only controls how quickly storage is reclaimed.
func startTemporaryDocumentCleanup(svc interfaces.TemporaryDocumentService, cleaner interfaces.ResourceCleaner) {
	if !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	stop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(10 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if err := svc.CleanupExpired(context.Background()); err != nil {
					logger.Warnf(context.Background(), "[TemporaryDocument] cleanup failed: %v", err)
				}
			case <-stop:
				return
			}
		}
	}()
	cleaner.RegisterWithName("TemporaryDocumentCleanup", func() error {
		close(stop)
		return nil
	})
}

// startAuditLogRetention spins up the daily audit_logs purge sweep
// and registers shutdown cleanup. Mirrors the data-source-scheduler
// pattern: container init kicks the goroutine, ResourceCleaner stops
// it during graceful shutdown so a SIGTERM during a sweep doesn't
// orphan the goroutine.
//
// retention_days <= 0 is the configured way to disable retention;
// the runner short-circuits Start() on that path so we don't need
// to gate the wiring here.
func startAuditLogRetention(
	runner *service.AuditLogRetentionRunner,
	redisClient *redis.Client,
	cleaner interfaces.ResourceCleaner,
) {
	runner.WithRedisClient(redisClient)
	if !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	runner.Start(context.Background())
	cleaner.RegisterWithName("AuditLogRetentionRunner", func() error {
		runner.StopWithin(cleanupStepTimeout)
		return nil
	})
}

// wireEnterpriseRetentionGrantSettler 把借调/分享授权到期结算接到每日留存清理
// 上（任务165/A56 / 任务174 批 2）。用命名窄接口替代匿名断言，避免签名偏移静默失效。
func wireEnterpriseRetentionGrantSettler(
	runner *service.EnterpriseRetentionRunner,
	settler service.GrantExpirySettler,
) {
	runner.SetGrantExpirySettler(settler)
}

// startEnterpriseRetention spins up the daily retention sweep and registers
// shutdown cleanup.
func startEnterpriseRetention(
	runner *service.EnterpriseRetentionRunner,
	db *gorm.DB,
	rdb *redis.Client,
	cleaner interfaces.ResourceCleaner,
) {
	// #29 + P2-05：挂载已吊销/过期认证令牌每日清理器、月度日志归档分区维护器与 Redis 分布式锁。
	runner.SetAuthTokenCleaner(service.NewAuthTokenCleaner(db))
	runner.SetLogPartitionManager(service.NewLogPartitionManager(db))
	runner.WithRedisClient(rdb)
	if !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	runner.Start(context.Background())
	cleaner.RegisterWithName("EnterpriseRetentionRunner", func() error {
		runner.StopWithin(cleanupStepTimeout)
		return nil
	})
}

// startKBAccessReminder spins up the 30-minute approval reminder sweep
// (A3) and registers shutdown cleanup.
func startKBAccessReminder(
	runner *service.KBAccssReminderRunner, cleaner interfaces.ResourceCleaner,
) {
	if !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	runner.Start()
	cleaner.RegisterWithName("KBAccessReminderRunner", func() error {
		runner.Stop()
		return nil
	})
}

// startKnowledgeExpiryScan spins up the daily document-expiry sweep
// (任务156/A82) and registers shutdown cleanup. 扫描只提醒，绝不删文档。
func startKnowledgeExpiryScan(
	runner *service.KnowledgeExpiryRunner, cleaner interfaces.ResourceCleaner,
) {
	if !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	runner.Start()
	cleaner.RegisterWithName("KnowledgeExpiryRunner", func() error {
		runner.Stop()
		return nil
	})
}

// startIMDirectorySync 启动三端 IM 通讯录定时对账（任务189/A100）。
//
// 与钉钉 runner 并行运行：钉钉 runner 服务于既有钉钉部署（保持原样），
// 本 runner 只在飞书/企微已配置时实际执行（map 为空则 Start 是 no-op）。
func startIMDirectorySync(
	runner *service.IMDirectorySyncRunner, cleaner interfaces.ResourceCleaner,
) {
	if !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	runner.Start(context.Background())
	cleaner.RegisterWithName("IMDirectorySyncRunner", func() error {
		runner.StopWithin(cleanupStepTimeout)
		return nil
	})
}

func startCloudConnectorScheduler(
	runner service.CloudConnectorSchedulerTarget, cleaner interfaces.ResourceCleaner,
) {
	if !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	runner.Start(context.Background())
	cleaner.RegisterWithName("CloudConnectorScheduler", func() error {
		runner.StopWithin(cleanupStepTimeout)
		return nil
	})
}

// newEvalHandler 装配评测中台 handler（任务93/A72）。
//
// 两个关键注入：
//   - PrepareCases：读黄金集 YAML + 解析 @kb-* 别名（与 CLI 同一套 ResolveCases）；
//   - RunnerFactory：造判定内核，检索走 service.SearchCitations（与 CLI 同一条路径）。
//
// 这样「网页跑」与「命令行跑」在判定和检索上完全同源，只剩触发方式不同。
func newEvalHandler(
	evalSvc *service.EvalService,
	evalS2Svc *service.EvalS2Service,
	settingSvc interfaces.SystemSettingService,
	orgSvc interfaces.OrgStructureService,
	kbSvc interfaces.KnowledgeBaseService,
	kbShareSvc interfaces.KBShareService,
	db *gorm.DB,
) *handler.EvalHandler {
	traceChecker := service.NewDBCitationTraceChecker(db, kbShareSvc)
	scanner := &service.EvalKBScanner{
		KBSvc:      kbSvc,
		MatchCount: 5,
		DocCounter: func(ctx context.Context) map[string]int {
			return countEvalChunks(ctx, db)
		},
		ForbiddenFinder: func(ctx context.Context, tenantID uint64) string {
			return findForbiddenEvalKB(ctx, db, tenantID, callerUserIDFromCtx(ctx))
		},
		// 任务130/A72：总公司视角跑评测时补上「本公司下属部门的 department 库」。
		// 根租户自己名下只有 enterprise/personal，@kb-dept 无处解析 → 5 题
		// 报 kb_mismatch（15/20）。这里只加 department 层级、只加活跃部门、
		// 只加该根租户的下属——与读取门的督导分支同口径。
		DeptKBFinder: func(ctx context.Context, rootTenantID uint64) ([]*types.KnowledgeBase, error) {
			return findCompanyDepartmentKBs(ctx, db, rootTenantID)
		},
	}

	h := handler.NewEvalHandler(evalSvc, settingSvc, orgSvc, db)
	// 任务130/A72②：评测中台展示「最近 Agent 执行轨迹」。
	evalSvc.TrajectoryRepo = repository.NewAgentTrajectoryRepository(db)
	h.GoldenPath = defaultGoldenSetPath()
	h.PrepareCases = func(
		ctx context.Context, tenantID uint64, goldenPath string,
	) ([]service.EvalCase, error) {
		cases, err := service.LoadGoldenSet(goldenPath)
		if err != nil {
			return nil, err
		}
		resolved, _, err := scanner.ResolveCases(ctx, tenantID, cases)
		return resolved, err
	}
	h.RunnerFactory = func(
		ctx context.Context, tenantID uint64,
	) (*service.EvalRunner, error) {
		// 传空用例：只为取该租户可见的库列表与越权对照库。
		_, kbs, err := scanner.ResolveCases(ctx, tenantID, nil)
		if err != nil {
			return nil, err
		}
		return scanner.BuildRunner(kbs, traceChecker), nil
	}
	evalSvc.RunnerFactory = h.RunnerFactory
	// 任务130/A72：把「本批黄金集 @kb-dept 解析到的部门库」交给跑批做督导放行。
	// 只放这几个库——越权负对照的靶子（市场部库）不在其中，负对照仍然有效。
	h.SuperviseKBsFor = func(ctx context.Context, tenantID uint64, cases []service.EvalCase) []string {
		return service.SupervisedDeptKBIDs(ctx, db, tenantID, cases)
	}
	if evalS2Svc != nil {
		evalS2Svc.RecoverInterruptedRuns(context.Background())
		evalS2Svc.RunnerFactory = h.RunnerFactory
		h.SetS2Service(evalS2Svc)
		h.NL2SQLGoldenPath = service.DefaultNL2SQLGoldenPath()
	}
	return h
}

// defaultGoldenSetPath 返回内置黄金集路径（可用 WEKNORA_EVAL_GOLDEN 覆盖）。
func defaultGoldenSetPath() string {
	if p := strings.TrimSpace(os.Getenv("WEKNORA_EVAL_GOLDEN")); p != "" {
		return p
	}
	return "docs/enterprise/eval/golden_stage1.yaml"
}

// callerUserIDFromCtx 取上下文里的调用者用户 ID（越权对照库判定按用户排除授权）。
func callerUserIDFromCtx(ctx context.Context) string {
	if caller := types.CallerFromContext(ctx); caller != (types.Caller{}) {
		return caller.UserID
	}
	return ""
}

// countEvalChunks 统计各库 chunk 数（同层级多库时优先选有内容的）。
// 注意：PostgreSQL 中 chunks.is_enabled 为 boolean，必须参数化传 true 兼容 PG 与 SQLite。
func countEvalChunks(ctx context.Context, db *gorm.DB) map[string]int {
	out := map[string]int{}
	rows, err := db.WithContext(ctx).Raw(
		`SELECT knowledge_base_id, COUNT(*) FROM chunks WHERE is_enabled = ? GROUP BY knowledge_base_id`, true).Rows()
	if err != nil {
		logger.Warnf(ctx, "[eval] count chunks failed: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var kbID string
		var n int
		if scanErr := rows.Scan(&kbID, &n); scanErr == nil {
			out[kbID] = n
		}
	}
	return out
}

// findForbiddenEvalKB 找「同公司但非本租户」且有内容的库，作为越权负对照目标。
// 按 chunk 数升序优先选非主评测部门库（@kb-dept 选 chunk 最多的部门库），避免与督导库重叠。
func findForbiddenEvalKB(ctx context.Context, db *gorm.DB, tenantID uint64, callerUserID string) string {
	var id string
	row := db.WithContext(ctx).Raw(
		`SELECT kb.id
		   FROM knowledge_bases kb
		   JOIN chunks c ON c.knowledge_base_id = kb.id AND c.is_enabled = ?
		  WHERE kb.deleted_at IS NULL
		    AND kb.tenant_id <> ?
		    AND kb.tenant_id IN (
		      SELECT t.id FROM tenants t WHERE COALESCE(t.parent_id, t.id) IN (
		        SELECT COALESCE(parent_id, id) FROM tenants WHERE id = ?
		      )
		    )
		    -- 任务98：越权对照库必须「真正无权」——检索层认 active 授权与
		    -- approved 借调，持有任一者的库不能当对照。
		    AND kb.id NOT IN (
		      SELECT g.kb_id FROM kb_access_grants g
		       WHERE g.status = 'active'
		         AND (g.grantee_tenant_id = ?
		              OR g.grantee_user_id IN (
		                  SELECT tm.user_id FROM tenant_members tm
		                   WHERE tm.tenant_id = ?))
		    )
		    AND kb.id NOT IN (
		      SELECT r.knowledge_base_id FROM kb_access_requests r
		       WHERE r.status = 'approved'
		         AND r.requester_user_id = ?
		         AND (r.expires_at IS NULL OR r.expires_at > CURRENT_TIMESTAMP)
		    )
		  GROUP BY kb.id
		  ORDER BY COUNT(c.id) ASC, kb.id DESC
		  LIMIT 1`, true, tenantID, tenantID, tenantID, tenantID, callerUserID).Row()
	if row == nil {
		return ""
	}
	if err := row.Scan(&id); err != nil {
		return ""
	}
	return id
}

// findCompanyDepartmentKBs 取「本公司（rootTenantID）下属活跃部门名下的
// department 层级知识库」，供总公司视角跑评测时解析 @kb-dept（任务130/A72）。
//
// 只返回三类条件同时成立的库：所属租户 parent_id 指向该根租户、租户状态
// active、库层级 department。个人库与公司库不在补集内——前者有独立的仅
// 创建者可读规则，后者本来就在总公司可见列表里。
func findCompanyDepartmentKBs(
	ctx context.Context, db *gorm.DB, rootTenantID uint64,
) ([]*types.KnowledgeBase, error) {
	if db == nil || rootTenantID == 0 {
		return nil, nil
	}
	var kbs []*types.KnowledgeBase
	err := db.WithContext(ctx).
		Joins("JOIN tenants ON tenants.id = knowledge_bases.tenant_id").
		Where("knowledge_bases.deleted_at IS NULL").
		Where("knowledge_bases.hierarchy = ?", types.KBHierarchyDepartment).
		Where("tenants.parent_id = ?", rootTenantID).
		Where("tenants.status = ?", types.DepartmentStatusActive).
		Where("tenants.deleted_at IS NULL").
		Order("knowledge_bases.created_at DESC").
		Find(&kbs).Error
	if err != nil {
		return nil, err
	}
	return kbs, nil
}
