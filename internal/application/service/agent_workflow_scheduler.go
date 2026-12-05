package service

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/automation"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// AgentWorkflowScheduler periodically scans published cron-triggered workflows and
// dispatches due runs via AgentWorkflowService using internal/automation/trigger.go.
type AgentWorkflowScheduler struct {
	repo     *repository.AgentWorkflowRepository
	svc      *AgentWorkflowService
	interval time.Duration

	mu      sync.Mutex
	started bool
	cancel  context.CancelFunc
}

// NewAgentWorkflowScheduler constructs a cron scheduler for S1 workflows.
func NewAgentWorkflowScheduler(
	repo *repository.AgentWorkflowRepository,
	svc *AgentWorkflowService,
) *AgentWorkflowScheduler {
	return &AgentWorkflowScheduler{
		repo:     repo,
		svc:      svc,
		interval: 30 * time.Second,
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
		if latestErr == nil && latest != nil {
			if !types.WorkflowRunTerminal(latest.Status) {
				// Skip overlapping run while previous scheduled run is still active/waiting approval.
				continue
			}
			base = latest.CreatedAt.UTC()
		}
		nextDue := sched.Next(base)
		if nextDue == nil || nextDue.After(now) {
			continue
		}
		runCtx := ensureTenantUserContext(ctx, def.TenantID, def.CreatedBy)
		_, runErr := s.svc.StartRun(
			runCtx,
			def.TenantID,
			def.CreatedBy,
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
