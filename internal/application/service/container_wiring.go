package service

import (
	"context"
	"database/sql"
	"time"

	"github.com/Tencent/WeKnora/internal/agent/approval"
	"github.com/Tencent/WeKnora/internal/agent/operations"
	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/application/repository"
	chatpipeline "github.com/Tencent/WeKnora/internal/application/service/chat_pipeline"
	"github.com/Tencent/WeKnora/internal/application/service/sandboxalloc"
	"github.com/Tencent/WeKnora/internal/authrevocation"
	"github.com/Tencent/WeKnora/internal/browserskill"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/mcp"
	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/models/utils/ollama"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

// 任务 174：容器装配期窄接口集合。
//
// 为什么不把这些方法直接塞进 interfaces.ModelService / interfaces.SessionService 等主接口：
//   - interfaces 包被 service 包导入，无法反向引用 *BudgetQuotaService / *sandboxalloc.WorkspaceCleaner 等类型；
//   - 全仓存在几十个测试桩实现主接口，强行扩主接口会让无关单测批量失血。
//
// 为什么必须用命名窄接口 + 多返回值容器构造器，而不是在 container.go 里写 `x.(interface{...})`：
//   - 匿名接口断言要求方法签名逐字全等，签名偏移时 ok 静默为 false 且运行期零报错（任务 172/173 已踩坑）；
//   - 特别是 SetBudgetService（P1）静默失效会导致预算超限彻底不拦截且无任何日志；
//   - 由容器构造器按同一底层指针同步暴露主接口与窄装配接口，signature 不匹配直接导致 go build ./internal/container 编译失败。

// BudgetServiceAware 挂载 FinOps 月度预算配额守卫（任务 155 / 任务 174 批 1 P1）。
type BudgetServiceAware interface {
	SetBudgetService(b *BudgetQuotaService)
}

// ModelBudgetTarget 是 ModelService 面向容器的预算挂载目标，避免在 dig 图里与其他实现冲突。
type ModelBudgetTarget interface {
	BudgetServiceAware
}

// SessionBudgetTarget 是 SessionService 面向容器的预算挂载目标，避免在 dig 图里与其他实现冲突。
type SessionBudgetTarget interface {
	BudgetServiceAware
}

// UsageRecordedHook 声明计量写入完成后的异步预算增量回调钩子。
type UsageRecordedHook interface {
	SetOnRecorded(fn func(*types.LLMUsage))
}

// WiredUsageRecorder 聚合池内计量读写与生命周期收尾能力，供容器同时注册为 pool.UsageRecorder 与 UsageRecordedHook。
type WiredUsageRecorder interface {
	pool.UsageRecorder
	UsageRecordedHook
	Close()
}

// PricingSourceAware 声明模型服务回填自身作为单价源的容器装配方法。
type PricingSourceAware interface {
	SetPricingSource(src PricingSource)
}

// ModelPricingTarget 区分 ModelService 的单价源装配目标，供构造后直接完成回填。
type ModelPricingTarget interface {
	PricingSourceAware
}

// WiredMarketingService 聚合营销服务对外接口与容器注入方法（计量、预算守卫及图像池实时支持）。
type WiredMarketingService interface {
	MarketingService
	SetMetering(sink pool.UsageRecorder)
	SetBudgetService(b *BudgetQuotaService)
	SetImagePoolSupport(
		poolRepo repository.ModelPoolRepository,
		modelRepo interfaces.ModelRepository,
		tenantService interfaces.TenantService,
		health pool.HealthStore,
		alerter pool.Alerter,
	)
}

// SessionWorkspaceCleanerTarget 挂载用户态沙箱工作区清理器、S4 Prompt 版本服务与服务层安全护栏。
type SessionWorkspaceCleanerTarget interface {
	WithWorkspaceCleaner(c *sandboxalloc.WorkspaceCleaner)
	SetPromptVersionService(pvs *AgentPromptVersionService)
	SetGuardrailDependencies(settings interfaces.SystemSettingService, audit interfaces.AuditLogService)
}

// UserSandboxReleaserTarget 挂载用户注销时的沙箱回收器（Lite/无 remote resolver 时由容器刻意跳过）。
type UserSandboxReleaserTarget interface {
	WithSandboxReleaser(r SandboxOwnerReleaser)
}

// AgentSecretHandlesTarget 挂载安全凭证句柄存储与检索零命中记录器。
type AgentSecretHandlesTarget interface {
	SetSecretHandles(h tools.SecretHandles)
	SetSearchZeroHitRecorder(r tools.ZeroHitRecorder)
}

// ApprovalCardAware 挂载钉钉/飞书/企微交互式审批卡片分发器（任务 159 / 任务 174 批 2）。
type ApprovalCardAware interface {
	SetApprovalCardDispatcher(d IMApprovalCardDispatcher)
}

// OrgApprovalCardTarget 为 OrgStructureService 的审批卡片注入提供独立 dig 类型键。
type OrgApprovalCardTarget interface {
	ApprovalCardAware
}

// OrgOfficeChangeTarget 为组织服务注入办公室变更通知面（任务184/A95）。
// 单独类型键让 dig 保持编译期强类型装配，不使用匿名接口断言。
type OrgOfficeChangeTarget interface {
	SetOrgChangeNotifier(notifier OfficeOrgChangeNotifier)
}

// TenantOfficeChangeTarget / MemberOfficeChangeTarget / LifecycleOfficeChangeTarget
// keep each factory's narrow setter as a distinct dig type key.
type TenantOfficeChangeTarget interface {
	SetOrgChangeNotifier(notifier OfficeOrgChangeNotifier)
}

type MemberOfficeChangeTarget interface {
	SetOrgChangeNotifier(notifier OfficeOrgChangeNotifier)
	SetCompanyRootTenantResolver(resolver CompanyRootTenantResolver)
}

type LifecycleOfficeChangeTarget interface {
	SetOrgChangeNotifier(notifier OfficeOrgChangeNotifier)
}

type DirectoryOfficeChangeTarget interface {
	SetOrgChangeNotifier(notifier OfficeOrgChangeNotifier)
}

// BrandOfficeChangeTarget / AISeatOfficeChangeTarget 为任务185/A96 的
// 品牌与 AI 工位服务提供独立 dig 类型键，避免匿名接口断言。
type BrandOfficeChangeTarget interface {
	SetOrgChangeNotifier(notifier OfficeOrgChangeNotifier)
}

type AISeatOfficeChangeTarget interface {
	SetOrgChangeNotifier(notifier OfficeOrgChangeNotifier)
}

// BorrowApprovalCardTarget 为 KBBorrowService 的审批卡片注入提供独立 dig 类型键。
type BorrowApprovalCardTarget interface {
	ApprovalCardAware
}

// DocWorkflowWiringTarget 为 DocumentWorkflowService 聚合审批卡片注入与申请人姓名仓储解析。
type DocWorkflowWiringTarget interface {
	ApprovalCardAware
	SetUserRepository(r interfaces.UserRepository)
	SetSystemSettings(s interfaces.SystemSettingService)
	// WithOfficePresence 注入态势上报（任务180/A91 返工 P1-2）。
	WithOfficePresence(r OfficePresenceReporter)
}

// CloudConnectorSchedulerTarget 为云连接器后台周期同步器提供命名 dig 类型键（零匿名接口断言）。
type CloudConnectorSchedulerTarget interface {
	Start(ctx context.Context)
	StopWithin(timeout time.Duration)
}

var (
	_ ModelBudgetTarget             = (*modelService)(nil)
	_ CloudConnectorSchedulerTarget = (*CloudConnectorScheduler)(nil)
	_ CloudConnectorScheduledSyncer = (*CloudConnectorService)(nil)
	_ ModelPricingTarget            = (*modelService)(nil)
	_ SessionBudgetTarget           = (*sessionService)(nil)
	_ SessionWorkspaceCleanerTarget = (*sessionService)(nil)
	_ WiredUsageRecorder            = (*poolUsageRecorder)(nil)
	_ WiredMarketingService         = (*marketingService)(nil)
	_ UserSandboxReleaserTarget     = (*userService)(nil)
	_ AgentSecretHandlesTarget      = (*agentService)(nil)
	_ OrgApprovalCardTarget         = (*orgStructureService)(nil)
	_ OrgOfficeChangeTarget         = (*orgStructureService)(nil)
	_ TenantOfficeChangeTarget      = (*tenantService)(nil)
	_ MemberOfficeChangeTarget      = (*tenantMemberService)(nil)
	_ LifecycleOfficeChangeTarget   = (*orgLifecycleService)(nil)
	_ DirectoryOfficeChangeTarget   = (*dingTalkDirectorySync)(nil)
	_ BrandOfficeChangeTarget       = (*OfficeBrandService)(nil)
	_ AISeatOfficeChangeTarget      = (*OfficeAISeatService)(nil)
	_ BorrowApprovalCardTarget      = (*kbBorrowService)(nil)
	_ GrantExpirySettler            = (*kbBorrowService)(nil)
	_ DocWorkflowWiringTarget       = (*documentWorkflowService)(nil)
)

// NewWiredPoolUsageRecorder 创建异步池计量器并保留编译器检查后的窄装配面。
func NewWiredPoolUsageRecorder(repo interfaces.LLMUsageRepository, buffer int) WiredUsageRecorder {
	return NewPoolUsageRecorder(repo, buffer)
}

// NewModelServiceWithHealthForContainer 创建 ModelService，并同时暴露预算守卫与单价回填窄接口。
func NewModelServiceWithHealthForContainer(
	repo interfaces.ModelRepository,
	kbRepo interfaces.KnowledgeBaseRepository,
	agentRepo interfaces.CustomAgentRepository,
	ollamaService *ollama.OllamaService,
	pooler embedding.EmbedderPooler,
	tenantService interfaces.TenantService,
	health pool.HealthStore,
	recorder pool.UsageRecorder,
	alerter pool.Alerter,
	poolRepos ...repository.ModelPoolRepository,
) (interfaces.ModelService, ModelBudgetTarget, ModelPricingTarget) {
	svc := newModelServiceWithHealth(
		repo, kbRepo, agentRepo, ollamaService, pooler, tenantService, health, recorder, alerter, poolRepos...,
	)
	return svc, svc, svc
}

// NewWiredMarketingService 创建营销出图服务，返回带计量及实时池支持注入面的编译期契约。
func NewWiredMarketingService(
	models interfaces.ModelService, audit interfaces.AuditLogService, brand MarketingBrandSearcher,
) WiredMarketingService {
	return newMarketingService(models, audit, brand)
}

// NewSessionServiceForContainer 创建 SessionService，并同步向容器暴露预算守卫与沙箱工作区清理器目标。
func NewSessionServiceForContainer(
	cfg *config.Config,
	sessionRepo interfaces.SessionRepository,
	messageRepo interfaces.MessageRepository,
	knowledgeBaseService interfaces.KnowledgeBaseService,
	knowledgeService interfaces.KnowledgeService,
	chunkService interfaces.ChunkService,
	modelService interfaces.ModelService,
	tenantService interfaces.TenantService,
	eventManager *chatpipeline.EventManager,
	agentService interfaces.AgentService,
	webSearchStateRepo interfaces.WebSearchStateService,
	webSearchProviderRepo interfaces.WebSearchProviderRepository,
	kbShareService interfaces.KBShareService,
	suggestionRepo interfaces.MessageSuggestionRepository,
	sandboxMgr sandbox.Manager,
	sandboxResolver sandbox.TenantSandboxResolver,
	sandboxPinner *SessionSandboxPinner,
	sandboxPolicy WorkspaceSandboxPolicy,
	hostSandbox HostSandboxManager,
	memoryService interfaces.MemoryService,
	sandboxConfigRepo repository.TenantSandboxConfigRepository,
	tenantSkillRepo repository.TenantSkillRepository,
	busyGate *SessionBusyGate,
	backgroundWork *BackgroundWork,
) (interfaces.SessionService, SessionBudgetTarget, SessionWorkspaceCleanerTarget) {
	svc := newSessionService(
		cfg, sessionRepo, messageRepo, knowledgeBaseService, knowledgeService, chunkService,
		modelService, tenantService, eventManager, agentService, webSearchStateRepo, webSearchProviderRepo,
		kbShareService, suggestionRepo, sandboxMgr, sandboxResolver, sandboxPinner, sandboxPolicy,
		hostSandbox, memoryService, sandboxConfigRepo, tenantSkillRepo, busyGate, backgroundWork,
	)
	return svc, svc, svc
}

// NewUserServiceForContainer 创建 UserService，并向容器暴露注销沙箱回收注入目标。
func NewUserServiceForContainer(
	configInfo *config.Config,
	userRepo interfaces.UserRepository,
	tokenRepo interfaces.AuthTokenRepository,
	tenantService interfaces.TenantService,
	memberService interfaces.TenantMemberService,
	systemSettingSvc interfaces.SystemSettingService,
) (interfaces.UserService, UserSandboxReleaserTarget) {
	svc := newUserService(configInfo, userRepo, tokenRepo, tenantService, memberService, systemSettingSvc)
	return svc, svc
}

// NewAgentServiceForContainer 创建 AgentService，并向容器暴露安全凭证句柄注入目标。
func NewAgentServiceForContainer(
	cfg *config.Config,
	modelService interfaces.ModelService,
	knowledgeBaseService interfaces.KnowledgeBaseService,
	knowledgeService interfaces.KnowledgeService,
	fileService interfaces.FileService,
	chunkService interfaces.ChunkService,
	mcpServiceService interfaces.MCPServiceService,
	mcpManager *mcp.MCPManager,
	eventBus *event.EventBus,
	db *gorm.DB,
	webSearchService interfaces.WebSearchService,
	duckdb *sql.DB,
	wikiPageService interfaces.WikiPageService,
	tenantService interfaces.TenantService,
	messageService interfaces.MessageService,
	memoryService interfaces.MemoryService,
	storageResolver interfaces.StorageBackendResolver,
	toolApprovalGate approval.MCPApproval,
	sandboxMgr sandbox.Manager,
	sandboxResolver sandbox.TenantSandboxResolver,
	sandboxPinner *SessionSandboxPinner,
	sandboxPolicy WorkspaceSandboxPolicy,
	hostSandbox HostSandboxManager,
	browserSkill *browserskill.Manager,
	userRepo interfaces.UserRepository,
	graphRepo interfaces.RetrieveGraphRepository,
	backgroundWork *BackgroundWork,
	shellJobs *ShellJobService,
	operationDispatcher *operations.HandlerDispatcher,
	customAgentService interfaces.CustomAgentService,
	collaboration *AgentCollaboration,
	settings interfaces.SystemSettingService,
) (interfaces.AgentService, AgentSecretHandlesTarget) {
	svc := newAgentService(
		cfg, modelService, knowledgeBaseService, knowledgeService, fileService, chunkService,
		mcpServiceService, mcpManager, eventBus, db, webSearchService, duckdb, wikiPageService,
		tenantService, messageService, memoryService, storageResolver, toolApprovalGate, sandboxMgr,
		sandboxResolver, sandboxPinner, sandboxPolicy, hostSandbox, browserSkill, userRepo, graphRepo,
		backgroundWork, shellJobs, operationDispatcher, customAgentService, collaboration, settings,
	)
	return svc, svc
}

// NewTenantServiceForContainer exposes the department-creation notifier setter.
func NewTenantServiceForContainer(
	repo interfaces.TenantRepository,
	storageRepo interfaces.StorageBackendRepository,
	settings interfaces.SystemSettingService,
) (interfaces.TenantService, TenantOfficeChangeTarget) {
	svc := &tenantService{repo: repo, storageRepo: storageRepo, settings: settings}
	return svc, svc
}

// NewTenantMemberServiceForContainer exposes office wiring and the root resolver.
func NewTenantMemberServiceForContainer(
	repo interfaces.TenantMemberRepository,
	audit interfaces.AuditLogService,
	userRepo interfaces.UserRepository,
	tokenRepo interfaces.AuthTokenRepository,
	tenantRepo interfaces.TenantRepository,
) (interfaces.TenantMemberService, MemberOfficeChangeTarget) {
	svc := &tenantMemberService{
		repo: repo, audit: audit, userRepo: userRepo, tokenRepo: tokenRepo,
		rootRepo: tenantRepo, tenants: tenantRepo,
	}
	return svc, svc
}

// NewOrgLifecycleServiceForContainer exposes the lifecycle office setter.
func NewOrgLifecycleServiceForContainer(
	db *gorm.DB,
	tenantRepo interfaces.TenantRepository,
	memberSvc interfaces.TenantMemberService,
	audit interfaces.AuditLogService,
	revocationStore *authrevocation.Store,
) (interfaces.OrgLifecycleService, LifecycleOfficeChangeTarget) {
	svc := &orgLifecycleService{db: db, tenantRepo: tenantRepo, memberSvc: memberSvc, audit: audit, revocationStore: revocationStore}
	return svc, svc
}

// NewDingTalkDirectorySyncForContainer exposes the directory office setter.
func NewDingTalkDirectorySyncForContainer(db *gorm.DB, directory DingTalkDirectory,
	provisioner UserProvisioner, sink DirectoryChangeSink,
) (DirectorySyncer, DirectoryOfficeChangeTarget) {
	svc := newDingTalkDirectorySync(db, directory, provisioner, sink)
	return svc, svc
}

// NewOfficeBrandServiceWiredForContainer 同时提供具体服务与通知注入窄接口。
func NewOfficeBrandServiceWiredForContainer(
	tenants interfaces.TenantRepository,
	members interfaces.TenantMemberService,
	files interfaces.FileService,
	catalog interfaces.ResourceCatalog,
	audit interfaces.AuditLogService,
) (*OfficeBrandService, BrandOfficeChangeTarget) {
	svc := NewOfficeBrandServiceForContainer(tenants, members, files, catalog, audit)
	return svc, svc
}

// NewOfficeAISeatServiceWiredForContainer 同时提供具体服务与通知注入窄接口。
func NewOfficeAISeatServiceWiredForContainer(
	db *gorm.DB,
	scope *OfficeCollaborationService,
	audit interfaces.AuditLogService,
) (*OfficeAISeatService, AISeatOfficeChangeTarget) {
	svc := NewOfficeAISeatServiceForContainer(db, scope, audit)
	return svc, svc
}

// NewOrgStructureServiceForContainer 创建 OrgStructureService 并暴露 IM 审批卡片注入目标。
func NewOrgStructureServiceForContainer(
	tenantRepo interfaces.TenantRepository,
	tenantSvc interfaces.TenantService,
	memberSvc interfaces.TenantMemberService,
	settings interfaces.SystemSettingService,
	personalKB PersonalKBProvisioner,
	userService interfaces.UserService,
	audit interfaces.AuditLogService,
	db *gorm.DB,
) (interfaces.OrgStructureService, OrgApprovalCardTarget, OrgOfficeChangeTarget) {
	svc := newOrgStructureService(
		tenantRepo, tenantSvc, memberSvc, settings, personalKB, userService, audit, db,
	)
	return svc, svc, svc
}

// NewKBBorrowServiceForContainer 创建 KBBorrowService 并暴露审批卡片及借调到期结算窄接口。
func NewKBBorrowServiceForContainer(
	db *gorm.DB,
	settings interfaces.SystemSettingService,
	memberSvc interfaces.TenantMemberService,
	tenantRepo interfaces.TenantRepository,
	audit interfaces.AuditLogService,
	userSvc interfaces.UserService,
) (interfaces.KBBorrowService, BorrowApprovalCardTarget, GrantExpirySettler, BorrowOutboxTarget) {
	svc := newKBBorrowService(db, settings, memberSvc, tenantRepo, audit, userSvc)
	return svc, svc, svc, svc
}

// NewDocumentWorkflowServiceForContainer 创建 DocumentWorkflowService 并暴露卡片及用户仓储注入目标。
func NewDocumentWorkflowServiceForContainer(
	repo repository.DocumentWorkflowRepository,
	models interfaces.ModelService,
	audit interfaces.AuditLogService,
	tenants interfaces.TenantService,
) (DocumentWorkflowService, DocWorkflowWiringTarget) {
	svc := newDocumentWorkflowService(repo, models, audit, tenants)
	return svc, svc
}

// NewCloudConnectorSchedulerForContainer 构造云连接器周期增量同步调度器并同步暴露命名生命周期接口。
func NewCloudConnectorSchedulerForContainer(
	repo *repository.CloudConnectorRepository,
	svc *CloudConnectorService,
	redisClient *redis.Client,
) (*CloudConnectorScheduler, CloudConnectorSchedulerTarget) {
	sched := NewCloudConnectorScheduler(repo, svc, redisClient)
	return sched, sched
}
