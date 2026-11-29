package service

import (
	"github.com/Tencent/WeKnora/internal/application/repository"
	chatpipeline "github.com/Tencent/WeKnora/internal/application/service/chat_pipeline"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/models/utils/ollama"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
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

// BudgetServiceAware 挂载 FinOps 月度预算配额守卫（任务 155 / 任务 174 P1）。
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

var (
	_ ModelBudgetTarget   = (*modelService)(nil)
	_ SessionBudgetTarget = (*sessionService)(nil)
	_ WiredUsageRecorder  = (*poolUsageRecorder)(nil)
)

// NewWiredPoolUsageRecorder 创建异步池计量器并保留编译器检查后的窄装配面。
func NewWiredPoolUsageRecorder(repo interfaces.LLMUsageRepository, buffer int) WiredUsageRecorder {
	return NewPoolUsageRecorder(repo, buffer)
}

// NewModelServiceWithHealthForContainer 创建 ModelService，并同时向容器暴露预算守卫装配目标，确保两处指向同一单例。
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
) (interfaces.ModelService, ModelBudgetTarget) {
	svc := newModelServiceWithHealth(
		repo, kbRepo, agentRepo, ollamaService, pooler, tenantService, health, recorder, alerter, poolRepos...,
	)
	return svc, svc
}

// NewSessionServiceForContainer 创建 SessionService，并同时向容器暴露预算守卫装配目标，确保两处指向同一单例。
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
) (interfaces.SessionService, SessionBudgetTarget) {
	svc := newSessionService(
		cfg, sessionRepo, messageRepo, knowledgeBaseService, knowledgeService, chunkService,
		modelService, tenantService, eventManager, agentService, webSearchStateRepo, webSearchProviderRepo,
		kbShareService, suggestionRepo, sandboxMgr, sandboxResolver, sandboxPinner, sandboxPolicy,
		hostSandbox, memoryService, sandboxConfigRepo, tenantSkillRepo, busyGate, backgroundWork,
	)
	return svc, svc
}
