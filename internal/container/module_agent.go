package container

import (
	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
	"go.uber.org/dig"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/agent/approval"
	"github.com/Tencent/WeKnora/internal/agent/hitl"
	"github.com/Tencent/WeKnora/internal/agent/operations"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/application/service/credential"
	"github.com/Tencent/WeKnora/internal/application/service/memory"
	"github.com/Tencent/WeKnora/internal/application/service/sandboxalloc"
	"github.com/Tencent/WeKnora/internal/browserskill"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/handler/session"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/router"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// registerAgentModule wires the PhaseAgent lifecycle module: agent and session services, sandbox terminal/desktop and the task enqueuer / Asynq servers.
// The body was moved verbatim from BuildContainer (P3-03); statement order
// inside the module is significant because dig Invoke calls require every
// provider they reach to be registered earlier.
func registerAgentModule(container *dig.Container, env *buildEnv) {
	ctx, redisAvailable := env.ctx, env.redisAvailable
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

}
