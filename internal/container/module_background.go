package container

import (
	"context"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"go.uber.org/dig"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/authrevocation"
	"github.com/Tencent/WeKnora/internal/browserskill"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/router"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// registerBackgroundModule wires the PhaseBackground lifecycle module: router, worker pools, late cross-service invokes and production cleanup ordering.
// The body was moved verbatim from BuildContainer (P3-03); statement order
// inside the module is significant because dig Invoke calls require every
// provider they reach to be registered earlier.
func registerBackgroundModule(container *dig.Container, env *buildEnv) {
	ctx, role, redisAvailable := env.ctx, env.role, env.redisAvailable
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

	// P3-03 Transactional Outbox: relay + producer switch. Invoked after all
	// providers exist because the borrow service's dependency chain is deep.
	must(container.Provide(newOutboxRelay))
	must(container.Invoke(startOutboxRelay))

	// P3-04: warn when RLS enforcement is requested but the DB role bypasses it.
	must(container.Invoke(warnIfRLSIneffective))

	must(container.Invoke(orderProductionCleanups))

}
