package datasource

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/runtime"
	"github.com/Tencent/WeKnora/internal/tracing/langfuse"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/hibiken/asynq"
	"github.com/robfig/cron/v3"
)

var syncScheduleParser = cron.NewParser(
	cron.Second | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor,
)

// ValidateSyncSchedule accepts the same syntax as the scheduler. An empty
// schedule disables automatic sync and remains valid for manual-only sources.
func ValidateSyncSchedule(schedule string) error {
	if schedule == "" {
		return nil
	}
	if _, err := syncScheduleParser.Parse(schedule); err != nil {
		return fmt.Errorf("invalid cron expression %q: %w", schedule, err)
	}
	return nil
}

// Scheduler manages cron-based periodic sync for data sources.
//
// robfig/cron fires at absolute wall-clock times (e.g. "0 0 * * * *" always fires
// at the top of every hour regardless of when the process started). So multiple
// instances will fire at the same moment. Dedup is handled by two layers:
//
//  1. HasRunningSync — if a previous sync is still running, skip (prevent overlap).
//  2. asynq.TaskID  — deterministic ID per (dataSourceID, minute). Redis ensures
//     only one task with a given ID is enqueued. Losers get ErrTaskIDConflict.
const defaultReconcileInterval = 60 * time.Second

type Scheduler struct {
	cron              *cron.Cron
	dsRepo            interfaces.DataSourceRepository
	syncLogRepo       interfaces.SyncLogRepository
	taskEnqueuer      interfaces.TaskEnqueuer
	reconcileInterval time.Duration

	mu              sync.Mutex
	entries         map[string]cron.EntryID // dataSourceID → cron entry ID
	schedules       map[string]string       // dataSourceID → registered cron expression
	reconcileStop   chan struct{}
	reconcileDone   chan struct{}
	reconcileOnce   sync.Once
	reconcileActive bool
}

// NewScheduler creates a new Scheduler.
func NewScheduler(
	dsRepo interfaces.DataSourceRepository,
	syncLogRepo interfaces.SyncLogRepository,
	taskEnqueuer interfaces.TaskEnqueuer,
) *Scheduler {
	return &Scheduler{
		cron: cron.New(cron.WithParser(syncScheduleParser), cron.WithChain(
			cron.Recover(cron.DefaultLogger),
		)),
		dsRepo:            dsRepo,
		syncLogRepo:       syncLogRepo,
		taskEnqueuer:      taskEnqueuer,
		reconcileInterval: defaultReconcileInterval,
		entries:           make(map[string]cron.EntryID),
		schedules:         make(map[string]string),
	}
}

// Start loads all active data sources from the database and registers their
// cron schedules. Then starts the cron runner in the background.
func (s *Scheduler) Start(ctx context.Context) error {
	dataSources, err := s.dsRepo.FindActive(ctx)
	if err != nil {
		return fmt.Errorf("load active data sources: %w", err)
	}

	for _, ds := range dataSources {
		if ds.SyncSchedule == "" {
			continue
		}
		if err := s.addEntry(ds); err != nil {
			logger.Warnf(ctx, "[Scheduler] failed to register cron for ds=%s schedule=%q: %v",
				ds.ID, ds.SyncSchedule, err)
		}
	}
	// Retention also runs for paused and manual-only sources. Reuse this
	// runner so StopWithin waits for cleanup along with in-flight sync jobs.
	if _, err := s.cron.AddJob("@daily", cron.NewChain(
		cron.SkipIfStillRunning(cron.DefaultLogger),
	).Then(cron.FuncJob(s.cleanupSyncLogs))); err != nil {
		return fmt.Errorf("register sync log retention: %w", err)
	}

	s.cron.Start()
	s.startReconciler()
	logger.Infof(ctx, "[Scheduler] started with %d cron entries", len(s.entries))
	return nil
}

func (s *Scheduler) startReconciler() {
	interval := s.reconcileInterval
	if interval <= 0 {
		interval = defaultReconcileInterval
	}
	s.mu.Lock()
	if s.reconcileActive {
		s.mu.Unlock()
		return
	}
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	s.reconcileStop = stopCh
	s.reconcileDone = doneCh
	s.reconcileActive = true
	s.mu.Unlock()

	go func() {
		defer close(doneCh)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				s.safeReconcile()
			}
		}
	}()
}

func (s *Scheduler) safeReconcile() {
	defer func() {
		if p := recover(); p != nil {
			logger.Errorf(context.Background(), "[Scheduler] reconcile panic recovered: %v", p)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	s.Reconcile(ctx)
}

// Reconcile synchronizes in-memory cron entries with active DataSource schedules in DB
// so multi-replica deployments pick up schedule additions, edits, pauses, and deletes
// created on peer replicas (PROD-P2-05).
func (s *Scheduler) Reconcile(ctx context.Context) {
	if s == nil || s.dsRepo == nil {
		return
	}
	dataSources, err := s.dsRepo.FindActive(ctx)
	if err != nil {
		logger.Warnf(ctx, "[Scheduler] reconcile FindActive failed: %v", err)
		return
	}
	active := make(map[string]*types.DataSource, len(dataSources))
	for _, ds := range dataSources {
		if ds == nil || ds.Status != types.DataSourceStatusActive || ds.SyncSchedule == "" {
			continue
		}
		active[ds.ID] = ds
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for id, entryID := range s.entries {
		if _, ok := active[id]; !ok {
			s.cron.Remove(entryID)
			delete(s.entries, id)
			delete(s.schedules, id)
		}
	}
	for id, ds := range active {
		if existingSchedule, ok := s.schedules[id]; ok && existingSchedule == ds.SyncSchedule {
			continue
		}
		if entryID, ok := s.entries[id]; ok {
			s.cron.Remove(entryID)
			delete(s.entries, id)
			delete(s.schedules, id)
		}
		if err := s.addEntryLocked(ds); err != nil {
			logger.Warnf(ctx, "[Scheduler] reconcile failed to register cron for ds=%s schedule=%q: %v",
				ds.ID, ds.SyncSchedule, err)
		}
	}
}

func (s *Scheduler) cleanupSyncLogs() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := s.syncLogRepo.CleanupOldLogs(ctx, 30); err != nil {
		logger.Warnf(ctx, "[Scheduler] sync log retention failed: %v", err)
	}
}

// Stop gracefully stops the cron runner and waits for running jobs to finish.
func (s *Scheduler) Stop() {
	s.StopWithin(0)
}

// StopWithin is Stop with a bound. timeout <= 0 waits until in-flight jobs
// finish. A positive timeout lets shutdown continue so one long sync cannot
// hold every later cleanup hook, including child-process reaping.
func (s *Scheduler) StopWithin(timeout time.Duration) {
	if s == nil || s.cron == nil {
		return
	}
	var doneCh chan struct{}
	s.mu.Lock()
	if s.reconcileActive && s.reconcileStop != nil {
		stopCh := s.reconcileStop
		doneCh = s.reconcileDone
		s.reconcileOnce.Do(func() { close(stopCh) })
	}
	s.mu.Unlock()
	if doneCh != nil {
		if !runtime.WaitFor(doneCh, timeout) {
			logger.Warnf(context.Background(),
				"[Scheduler] reconciler still running after %s; continuing shutdown", timeout)
		}
	}
	if runtime.WaitFor(s.cron.Stop().Done(), timeout) {
		return
	}
	logger.Warnf(context.Background(),
		"[Scheduler] in-flight sync still running after %s; continuing shutdown", timeout)
}

// AddOrUpdate registers (or re-registers) a cron entry for the given data source.
func (s *Scheduler) AddOrUpdate(ds *types.DataSource) error {
	// Reject an invalid replacement before removing the working entry. Inactive
	// sources must still be removable even if their stored schedule is invalid.
	if ds.Status == types.DataSourceStatusActive {
		if err := ValidateSyncSchedule(ds.SyncSchedule); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if entryID, ok := s.entries[ds.ID]; ok {
		s.cron.Remove(entryID)
		delete(s.entries, ds.ID)
		delete(s.schedules, ds.ID)
	}

	if ds.Status != types.DataSourceStatusActive || ds.SyncSchedule == "" {
		return nil
	}

	return s.addEntryLocked(ds)
}

// Remove removes the cron entry for a data source.
func (s *Scheduler) Remove(dataSourceID string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if entryID, ok := s.entries[dataSourceID]; ok {
		s.cron.Remove(entryID)
		delete(s.entries, dataSourceID)
		delete(s.schedules, dataSourceID)
	}
}

func (s *Scheduler) addEntry(ds *types.DataSource) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addEntryLocked(ds)
}

func (s *Scheduler) addEntryLocked(ds *types.DataSource) error {
	dsID := ds.ID
	tenantID := ds.TenantID
	expectedSchedule := ds.SyncSchedule

	entryID, err := s.cron.AddFunc(expectedSchedule, func() {
		s.triggerSyncWithSchedule(dsID, tenantID, expectedSchedule)
	})
	if err != nil {
		return fmt.Errorf("invalid cron expression %q: %w", expectedSchedule, err)
	}

	s.entries[dsID] = entryID
	s.schedules[dsID] = expectedSchedule
	return nil
}

// triggerSync is called by the cron runner on each tick.
//
// Layer 1 — DB: if a previous sync is still running, skip. This prevents
// overlap when a sync takes longer than the cron interval.
//
// Layer 2 — Redis: deterministic asynq.TaskID = "dssync:<dsID>:<minute>".
// Since robfig/cron fires at absolute wall-clock times, all instances trigger
// at the same minute. The first Enqueue wins; others get ErrTaskIDConflict.
func (s *Scheduler) triggerSync(dataSourceID string, tenantID uint64) {
	s.triggerSyncWithSchedule(dataSourceID, tenantID, "")
}

func (s *Scheduler) triggerSyncWithSchedule(dataSourceID string, tenantID uint64, expectedSchedule string) {
	ctx := context.Background()

	ds, err := s.dsRepo.FindByID(ctx, dataSourceID)
	if err != nil || ds == nil || ds.Status != types.DataSourceStatusActive || ds.SyncSchedule == "" {
		logger.Infof(ctx, "[Scheduler] skipping sync for ds=%s (not active or not found)", dataSourceID)
		s.Remove(dataSourceID)
		return
	}
	if expectedSchedule != "" && ds.SyncSchedule != expectedSchedule {
		logger.Infof(ctx, "[Scheduler] skipping stale schedule tick for ds=%s (registered=%q current=%q)",
			dataSourceID, expectedSchedule, ds.SyncSchedule)
		_ = s.AddOrUpdate(ds)
		return
	}

	// Layer 1: prevent overlap with a still-running sync
	if running, _ := s.syncLogRepo.HasRunningSync(ctx, dataSourceID); running {
		logger.Infof(ctx, "[Scheduler] skipping sync for ds=%s (previous sync still running)", dataSourceID)
		return
	}

	syncLog := &types.SyncLog{
		DataSourceID: dataSourceID,
		TenantID:     tenantID,
		Status:       types.SyncLogStatusRunning,
		StartedAt:    time.Now().UTC(),
	}
	if err := s.syncLogRepo.Create(ctx, syncLog); err != nil {
		logger.Errorf(ctx, "[Scheduler] failed to create sync log for ds=%s: %v", dataSourceID, err)
		return
	}

	payload := &types.DataSourceSyncPayload{
		DataSourceID: dataSourceID,
		TenantID:     tenantID,
		SyncLogID:    syncLog.ID,
		ForceFull:    false,
		Trigger:      "schedule",
	}
	langfuse.InjectTracing(ctx, payload)
	payloadJSON, _ := json.Marshal(payload)
	task := asynq.NewTask(types.TypeDataSourceSync, payloadJSON)

	// Layer 2: deterministic TaskID — all instances in the same minute produce the same ID
	taskID := fmt.Sprintf("dssync:%s:%s", dataSourceID, time.Now().UTC().Truncate(time.Minute).Format("200601021504"))

	_, err = s.taskEnqueuer.Enqueue(task,
		asynq.Queue(types.QueueSync),
		asynq.MaxRetry(5),
		asynq.Timeout(2*time.Hour),
		asynq.TaskID(taskID),
	)
	if err != nil {
		if err == asynq.ErrTaskIDConflict {
			logger.Infof(ctx, "[Scheduler] sync already enqueued by another instance for ds=%s", dataSourceID)
			syncLog.Status = types.SyncLogStatusCanceled
			now := time.Now().UTC()
			syncLog.FinishedAt = &now
			syncLog.ErrorMessage = "deduplicated: another instance enqueued first"
			_ = s.syncLogRepo.Update(ctx, syncLog)
			return
		}
		logger.Errorf(ctx, "[Scheduler] failed to enqueue sync task for ds=%s: %v", dataSourceID, err)
		syncLog.Status = types.SyncLogStatusFailed
		now := time.Now().UTC()
		syncLog.FinishedAt = &now
		syncLog.ErrorMessage = fmt.Sprintf("enqueue failed: %v", err)
		_ = s.syncLogRepo.Update(ctx, syncLog)
		return
	}

	logger.Infof(ctx, "[Scheduler] sync task enqueued for ds=%s syncLog=%s", dataSourceID, syncLog.ID)
}

// EntryCount returns the number of active cron entries (for testing/monitoring).
func (s *Scheduler) EntryCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.entries)
}
