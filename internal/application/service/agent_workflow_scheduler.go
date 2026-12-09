package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/automation"
	"github.com/Tencent/WeKnora/internal/jobs"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/redis/go-redis/v9"
)

const (
	defaultWorkflowZombieRunningTTL  = 15 * time.Minute
	defaultWorkflowApprovalExpireTTL = 7 * 24 * time.Hour
	defaultWorkflowRunRetention      = 90 * 24 * time.Hour
	workflowCronLockTTL              = 55 * time.Second
)

// AIDirectiveReaper reaps expired pending_confirmation / executing AI directives on scheduler ticks.
type AIDirectiveReaper interface {
	ReapExpiredAIDirectives(ctx context.Context, now time.Time) int
}

// AgentWorkflowScheduler periodically scans published cron-triggered workflows and
// dispatches due runs via AgentWorkflowService using internal/automation/trigger.go.
type AgentWorkflowScheduler struct {
	repo            *repository.AgentWorkflowRepository
	svc             *AgentWorkflowService
	redisClient     *redis.Client
	directiveReaper AIDirectiveReaper
	interval        time.Duration
	runningTTL      time.Duration
	approvalTimeout time.Duration

	mu        sync.Mutex
	started   bool
	cancel    context.CancelFunc
	lastPrune time.Time
}

// NewAgentWorkflowScheduler constructs a cron scheduler for S1 workflows.
func NewAgentWorkflowScheduler(
	repo *repository.AgentWorkflowRepository,
	svc *AgentWorkflowService,
) *AgentWorkflowScheduler {
	return &AgentWorkflowScheduler{
		repo:            repo,
		svc:             svc,
		interval:        30 * time.Second,
		runningTTL:      defaultWorkflowZombieRunningTTL,
		approvalTimeout: defaultWorkflowApprovalExpireTTL,
	}
}

// SetRedisClient attaches Redis for multi-replica cron deduplication locks.
func (s *AgentWorkflowScheduler) SetRedisClient(rc *redis.Client) {
	if s != nil {
		s.redisClient = rc
	}
}

// SetDirectiveReaper attaches the AI directive TTL reaper to piggyback on scheduler ticks.
func (s *AgentWorkflowScheduler) SetDirectiveReaper(r AIDirectiveReaper) {
	if s != nil {
		s.directiveReaper = r
	}
}

// Start launches the background ticker loop idempotently.
func (s *AgentWorkflowScheduler) Start(ctx context.Context) {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.started = true
	s.mu.Unlock()

	go func() {
		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case now := <-ticker.C:
				s.Tick(runCtx, now.UTC())
			}
		}
	}()
}

// Stop stops the background ticker loop.
func (s *AgentWorkflowScheduler) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.started = false
}

// Tick evaluates all published scheduled workflows at timestamp `now` and triggers due runs.
func (s *AgentWorkflowScheduler) Tick(ctx context.Context, now time.Time) int {
	if s.repo == nil || s.svc == nil {
		return 0
	}
	// Reap zombie pending/running runs and expired waiting_approval runs first so schedules never wedge permanently.
	runningTTL := s.runningTTL
	if runningTTL <= 0 {
		runningTTL = defaultWorkflowZombieRunningTTL
	}
	approvalTTL := s.approvalTimeout
	if approvalTTL <= 0 {
		approvalTTL = defaultWorkflowApprovalExpireTTL
	}
	_ = s.repo.ReapZombieAndExpiredRuns(ctx, now, now.Add(-runningTTL), now.Add(-approvalTTL))
	if s.directiveReaper != nil {
		_ = s.directiveReaper.ReapExpiredAIDirectives(ctx, now)
	}
	s.mu.Lock()
	shouldPrune := s.lastPrune.IsZero() || now.Sub(s.lastPrune) >= time.Hour
	if shouldPrune {
		s.lastPrune = now
	}
	s.mu.Unlock()
	if shouldPrune {
		_ = s.repo.PruneExpiredTerminalRuns(ctx, now.Add(-defaultWorkflowRunRetention))
	}

	defs, err := s.repo.ListPublishedScheduledDefinitions(ctx)
	if err != nil {
		logger.Warnf(ctx, "[AgentWorkflowScheduler] list scheduled workflows failed: %v", err)
		return 0
	}
	triggered := 0
	for _, def := range defs {
		expr := strings.TrimSpace(getConfigString(map[string]any(def.TriggerConfig), "cron", ""))
		tz := strings.TrimSpace(getConfigString(map[string]any(def.TriggerConfig), "timezone", "Asia/Shanghai"))
		if expr == "" {
			continue
		}
		sched, parseErr := automation.Parse(types.AutomationTrigger{
			Type:     types.AutomationTriggerCron,
			Expr:     expr,
			Timezone: tz,
		})
		if parseErr != nil {
			continue
		}

		// Determine reference baseline from latest scheduled run (or workflow update time).
		base := def.UpdatedAt.UTC()
		latest, latestErr := s.repo.LatestScheduledRun(ctx, def.TenantID, def.ID)
		if latestErr != nil && !errors.Is(latestErr, repository.ErrWorkflowRunNotFound) {
			logger.Warnf(ctx, "[AgentWorkflowScheduler] lookup latest scheduled run failed: workflow=%s err=%v",
				def.ID, latestErr)
			continue
		}
		if latestErr == nil && latest != nil {
			// Only skip overlap when an execution is actively pending/running within TTL;
			// waiting_approval runs do not wedge future scheduled cycles.
			if (latest.Status == types.WorkflowRunPending || latest.Status == types.WorkflowRunRunning) &&
				now.Sub(latest.UpdatedAt.UTC()) < runningTTL {
				continue
			}
			if latest.CreatedAt.UTC().After(base) {
				base = latest.CreatedAt.UTC()
			}
		}
		nextDue := sched.Next(base)
		if nextDue == nil || nextDue.After(now) {
			continue
		}

		// Multi-replica Redis distributed slot lock (slot = workflow_id + nextDue).
		// Fail closed on Redis errors and keep slot key until expiry so peer replicas never double-fire.
		if s.redisClient != nil {
			lockKey := fmt.Sprintf("weknora:workflow:cron:%s:%d", def.ID, nextDue.Unix())
			lease, ok, lockErr := jobs.AcquireLease(ctx, s.redisClient, lockKey, workflowCronLockTTL, jobs.LockOptions{
				JobName:         "agent-workflow-cron",
				Policy:          jobs.LockFailClosed,
				KeepUntilExpiry: true,
			})
			if lockErr != nil || !ok {
				continue
			}
			lease.Release() // KeepUntilExpiry retains slot key in Redis while freeing local cancel resources.
		}

		actorID := def.EffectivePublisher()
		runCtx := types.WithUsageScene(ensureTenantUserContext(ctx, def.TenantID, actorID), types.SceneWorkflow)

		// GAP-3: 检查工作流所属租户（部门）是否已停用。
		if s.svc.tenantService != nil {
			if tenant, tErr := s.svc.tenantService.GetTenantByID(runCtx, def.TenantID); tErr == nil &&
				tenant != nil && tenant.ParentID != nil && tenant.Status == types.DepartmentStatusDisabled {
				continue
			}
		}

		_, runErr := s.svc.StartRun(
			runCtx,
			def.TenantID,
			actorID,
			def.ID,
			types.WorkflowTriggerScheduled,
			map[string]any{"scheduled_at": nextDue.Format(time.RFC3339)},
			false,
		)
		if runErr != nil {
			logger.Warnf(ctx, "[AgentWorkflowScheduler] start scheduled run %s failed: %v", def.ID, runErr)
			continue
		}
		triggered++
	}
	return triggered
}
