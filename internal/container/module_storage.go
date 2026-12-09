package container

import (
	"go.uber.org/dig"

	"github.com/Tencent/WeKnora/internal/application/repository"
	neo4jRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/neo4j"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/application/service/sandboxalloc"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/mcp"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// registerStorageModule wires the PhaseStorage lifecycle module: data repositories, MCP manager and sandbox runtime.
// The body was moved verbatim from BuildContainer (P3-03); statement order
// inside the module is significant because dig Invoke calls require every
// provider they reach to be registered earlier.
func registerStorageModule(container *dig.Container, env *buildEnv) {
	ctx := env.ctx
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

}
