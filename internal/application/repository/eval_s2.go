package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/common"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

var (
	// ErrEvalDeepRunRunning indicates an active deep evaluation run of the same suite is already in progress.
	ErrEvalDeepRunRunning = errors.New("eval s2: a deep evaluation run is already running")
	// ErrEvalCandidateNotPending indicates a prompt candidate was already reviewed.
	ErrEvalCandidateNotPending = errors.New("eval s2: prompt candidate is not in pending status")
)

// EvalS2Repository persists S2 deep evaluation runs and DSPy candidate prompts.
type EvalS2Repository struct {
	db *gorm.DB
}

func NewEvalS2Repository(db *gorm.DB) *EvalS2Repository {
	return &EvalS2Repository{db: db}
}

func hydrateDeepRun(r *types.EvalDeepRun, includeCases bool) {
	if r == nil {
		return
	}
	if r.SummaryMetricsJSON != "" {
		var sm map[string]float64
		if err := json.Unmarshal([]byte(r.SummaryMetricsJSON), &sm); err == nil {
			r.SummaryMetrics = sm
		}
	}
	if includeCases && r.CaseMetricsJSON != "" {
		var cm []types.EvalDeepCaseMetric
		if err := json.Unmarshal([]byte(r.CaseMetricsJSON), &cm); err == nil {
			r.CaseMetrics = cm
		}
	}
}

func hydrateCandidate(c *types.EvalPromptCandidate) {
	if c == nil {
		return
	}
	if c.MetricsJSON != "" {
		var m map[string]float64
		if err := json.Unmarshal([]byte(c.MetricsJSON), &m); err == nil {
			c.Metrics = m
		}
	}
}

// RecoverInterruptedRuns marks any stale running deep-eval rows from a prior process crash/restart
// as failed so a server restart never leaves a permanent 409 lock.
//
// In distributed multi-replica mode (REDIS_ADDR set), only rows older than 15 minutes are recovered
// so a newly booting/rolling replica never clobbers live S2 runs executing on peer replicas (PROD-P0-10).
func (r *EvalS2Repository) RecoverInterruptedRuns(ctx context.Context) error {
	now := time.Now().UTC()
	q := r.db.WithContext(ctx).Model(&types.EvalDeepRun{}).
		Where("status = ?", types.EvalRunRunning)
	if common.ParseRedisClientConfigFromEnv().Enabled() {
		q = q.Where("created_at < ?", now.Add(-15*time.Minute))
	}
	return q.Updates(map[string]any{
		"status":        types.EvalRunFailed,
		"error_message": "interrupted by server restart",
		"finished_at":   now,
	}).Error
}

// StartDeepRun atomically checks for any active running evaluation (both S2 eval_deep_runs and Phase 2b eval_runs)
// in the tenant and inserts a new running row (backed by partial unique index uq_eval_deep_runs_tenant_running).
func (r *EvalS2Repository) StartDeepRun(ctx context.Context, run *types.EvalDeepRun) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		staleCutoff := time.Now().UTC().Add(-15 * time.Minute)
		_ = tx.Model(&types.EvalDeepRun{}).
			Where("tenant_id = ? AND status = ? AND created_at < ?", run.TenantID, types.EvalRunRunning, staleCutoff).
			Updates(map[string]any{
				"status":        types.EvalRunFailed,
				"error_message": "timed out (stale running lock recovered)",
				"finished_at":   time.Now().UTC(),
			}).Error

		var count int64
		if err := tx.Model(&types.EvalDeepRun{}).
			Where("tenant_id = ? AND status = ?", run.TenantID, types.EvalRunRunning).
			Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrEvalDeepRunRunning
		}
		// Sec 3: Share concurrency lock with Phase 2b eval_runs when table exists.
		if tx.Migrator().HasTable("eval_runs") {
			var p2Count int64
			if err := tx.Table("eval_runs").
				Where("tenant_id = ? AND status = ? AND created_at >= ?", run.TenantID, types.EvalRunRunning, staleCutoff).
				Count(&p2Count).Error; err == nil && p2Count > 0 {
				return ErrEvalDeepRunRunning
			}
		}
		return tx.Create(run).Error
	})
	if err != nil {
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "unique") || strings.Contains(lower, "duplicate") {
			return ErrEvalDeepRunRunning
		}
	}
	return err
}

// FinishDeepRun updates the completed/failed status, metrics JSON, and duration ONLY if the run is still 'running',
// preventing a timed-out failed run from being silently overwritten back to completed (P1-11).
func (r *EvalS2Repository) FinishDeepRun(
	ctx context.Context,
	runID string,
	status types.EvalRunStatus,
	engineSource string,
	total, passed, failed int,
	summary map[string]float64,
	cases []types.EvalDeepCaseMetric,
	langfuseSynced bool,
	durationMS int64,
	errMsg string,
) error {
	smBytes, _ := json.Marshal(summary)
	if len(smBytes) == 0 || string(smBytes) == "null" {
		smBytes = []byte("{}")
	}
	cmBytes, _ := json.Marshal(cases)
	if len(cmBytes) == 0 || string(cmBytes) == "null" {
		cmBytes = []byte("[]")
	}
	now := time.Now().UTC()
	return r.db.WithContext(ctx).Model(&types.EvalDeepRun{}).
		Where("id = ? AND status = ?", runID, types.EvalRunRunning).
		Updates(map[string]any{
			"status":               status,
			"engine_source":        engineSource,
			"total_cases":          total,
			"passed_cases":         passed,
			"failed_cases":         failed,
			"summary_metrics_json": string(smBytes),
			"case_metrics_json":    string(cmBytes),
			"langfuse_synced":      langfuseSynced,
			"duration_ms":          durationMS,
			"error_message":        errMsg,
			"finished_at":          now,
		}).Error
}

// RunInTransaction executes fn inside a GORM database transaction for atomic candidate review + S4 publish (P1-8).
func (r *EvalS2Repository) RunInTransaction(ctx context.Context, fn func(tx *gorm.DB) error) error {
	return r.db.WithContext(ctx).Transaction(fn)
}

// ListDeepRuns lists recent deep evaluation runs for a tenant (optionally filtered by suite_type).
func (r *EvalS2Repository) ListDeepRuns(
	ctx context.Context,
	tenantID uint64,
	suiteType types.EvalSuiteType,
	limit int,
) ([]types.EvalDeepRun, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	q := r.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if suiteType != "" {
		q = q.Where("suite_type = ?", suiteType)
	}
	var rows []types.EvalDeepRun
	if err := q.Order("created_at DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		hydrateDeepRun(&rows[i], false)
	}
	return rows, nil
}

// GetDeepRun returns one deep run with full per-case score metrics (tenant-scoped).
func (r *EvalS2Repository) GetDeepRun(
	ctx context.Context,
	tenantID uint64,
	runID string,
) (*types.EvalDeepRun, error) {
	var row types.EvalDeepRun
	if err := r.db.WithContext(ctx).
		Where("id = ? AND tenant_id = ?", runID, tenantID).
		First(&row).Error; err != nil {
		return nil, err
	}
	hydrateDeepRun(&row, true)
	return &row, nil
}

// FindLatestCompletedAgentRun returns the most recent completed deep evaluation run
// bound to (agentID, promptVersion) within tenantIDs, hydrated with summary and case metrics.
func (r *EvalS2Repository) FindLatestCompletedAgentRun(
	ctx context.Context,
	tenantIDs []uint64,
	agentID string,
	promptVersion int,
) (*types.EvalDeepRun, error) {
	if len(tenantIDs) == 0 || strings.TrimSpace(agentID) == "" || promptVersion <= 0 {
		return nil, gorm.ErrRecordNotFound
	}
	var row types.EvalDeepRun
	if err := r.db.WithContext(ctx).
		Where("tenant_id IN ? AND agent_id = ? AND prompt_version = ? AND status = ? AND suite_type IN ?",
			tenantIDs, strings.TrimSpace(agentID), promptVersion, types.EvalRunCompleted,
			[]types.EvalSuiteType{types.EvalSuiteRAGJudge, types.EvalSuiteRAGAS}).
		Order("created_at DESC, id DESC").
		First(&row).Error; err != nil {
		return nil, err
	}
	hydrateDeepRun(&row, true)
	return &row, nil
}

// FindBaselineAgentRun resolves the comparison baseline run for an agent prompt release:
// prefers preferVersion (e.g. currently active version) on the same suiteType, falling back to
// the latest completed run of another version on the same suiteType.
func (r *EvalS2Repository) FindBaselineAgentRun(
	ctx context.Context,
	tenantIDs []uint64,
	agentID string,
	suiteType types.EvalSuiteType,
	excludeRunID string,
	candidateVersion int,
	preferVersion int,
) (*types.EvalDeepRun, error) {
	if len(tenantIDs) == 0 || strings.TrimSpace(agentID) == "" {
		return nil, gorm.ErrRecordNotFound
	}
	agentID = strings.TrimSpace(agentID)
	if preferVersion > 0 && preferVersion != candidateVersion {
		var preferred types.EvalDeepRun
		err := r.db.WithContext(ctx).
			Where("tenant_id IN ? AND agent_id = ? AND prompt_version = ? AND suite_type = ? AND status = ? AND id <> ?",
				tenantIDs, agentID, preferVersion, suiteType, types.EvalRunCompleted, excludeRunID).
			Order("created_at DESC, id DESC").
			First(&preferred).Error
		if err == nil {
			hydrateDeepRun(&preferred, true)
			return &preferred, nil
		}
	}
	var fallback types.EvalDeepRun
	q := r.db.WithContext(ctx).
		Where("tenant_id IN ? AND agent_id = ? AND suite_type = ? AND status = ? AND id <> ?",
			tenantIDs, agentID, suiteType, types.EvalRunCompleted, excludeRunID)
	if candidateVersion > 0 {
		q = q.Where("prompt_version <> ?", candidateVersion)
	}
	if err := q.Order("created_at DESC, id DESC").First(&fallback).Error; err != nil {
		return nil, err
	}
	hydrateDeepRun(&fallback, true)
	return &fallback, nil
}

// FindLatestCompletedWorkflowRun returns the most recent completed deep evaluation run
// bound to (workflowID, workflowVersion) within tenantIDs.
func (r *EvalS2Repository) FindLatestCompletedWorkflowRun(
	ctx context.Context,
	tenantIDs []uint64,
	workflowID string,
	workflowVersion int,
) (*types.EvalDeepRun, error) {
	if len(tenantIDs) == 0 || strings.TrimSpace(workflowID) == "" || workflowVersion <= 0 {
		return nil, gorm.ErrRecordNotFound
	}
	var row types.EvalDeepRun
	if err := r.db.WithContext(ctx).
		Where("tenant_id IN ? AND workflow_id = ? AND workflow_version = ? AND status = ? AND suite_type IN ?",
			tenantIDs, strings.TrimSpace(workflowID), workflowVersion, types.EvalRunCompleted,
			[]types.EvalSuiteType{types.EvalSuiteRAGJudge, types.EvalSuiteRAGAS}).
		Order("created_at DESC, id DESC").
		First(&row).Error; err != nil {
		return nil, err
	}
	hydrateDeepRun(&row, true)
	return &row, nil
}

// FindBaselineWorkflowRun returns the latest completed deep evaluation run of an earlier
// workflow version on the same suiteType within tenantIDs.
func (r *EvalS2Repository) FindBaselineWorkflowRun(
	ctx context.Context,
	tenantIDs []uint64,
	workflowID string,
	suiteType types.EvalSuiteType,
	excludeRunID string,
	currentVersion int,
) (*types.EvalDeepRun, error) {
	if len(tenantIDs) == 0 || strings.TrimSpace(workflowID) == "" {
		return nil, gorm.ErrRecordNotFound
	}
	q := r.db.WithContext(ctx).
		Where("tenant_id IN ? AND workflow_id = ? AND suite_type = ? AND status = ? AND id <> ?",
			tenantIDs, strings.TrimSpace(workflowID), suiteType, types.EvalRunCompleted, excludeRunID)
	if currentVersion > 1 {
		q = q.Where("workflow_version < ? AND workflow_version > 0", currentVersion)
	}
	var row types.EvalDeepRun
	if err := q.Order("workflow_version DESC, created_at DESC, id DESC").First(&row).Error; err != nil {
		return nil, err
	}
	hydrateDeepRun(&row, true)
	return &row, nil
}

// PruneDeepRuns keeps at most keep latest unbound/redundant deep runs per tenant while ALWAYS
// preserving the latest completed release-gate evidence run for every (agent_id, prompt_version)
// and (workflow_id, workflow_version) so rollbacks and regression baselines never break (任务203/R2-#14).
func (r *EvalS2Repository) PruneDeepRuns(ctx context.Context, tenantID uint64, keep int) error {
	if keep <= 0 {
		return nil
	}
	type liteRun struct {
		ID              string
		Status          types.EvalRunStatus
		AgentID         string
		PromptVersion   int
		WorkflowID      string
		WorkflowVersion int
	}
	var all []liteRun
	if err := r.db.WithContext(ctx).Model(&types.EvalDeepRun{}).
		Select("id, status, agent_id, prompt_version, workflow_id, workflow_version").
		Where("tenant_id = ?", tenantID).
		Order("created_at DESC, id DESC").
		Scan(&all).Error; err != nil {
		return err
	}
	if len(all) <= keep {
		return nil
	}
	seenAgentVer := make(map[string]bool)
	seenWorkflowVer := make(map[string]bool)
	protected := make(map[string]bool)
	for _, item := range all {
		if item.Status != types.EvalRunCompleted {
			continue
		}
		if item.AgentID != "" && item.PromptVersion > 0 {
			key := fmt.Sprintf("%s:%d", item.AgentID, item.PromptVersion)
			if !seenAgentVer[key] {
				seenAgentVer[key] = true
				protected[item.ID] = true
			}
		}
		if item.WorkflowID != "" && item.WorkflowVersion > 0 {
			key := fmt.Sprintf("%s:%d", item.WorkflowID, item.WorkflowVersion)
			if !seenWorkflowVer[key] {
				seenWorkflowVer[key] = true
				protected[item.ID] = true
			}
		}
	}
	var toDelete []string
	keptUnprotected := 0
	for _, item := range all {
		if protected[item.ID] {
			continue
		}
		if keptUnprotected < keep {
			keptUnprotected++
			continue
		}
		toDelete = append(toDelete, item.ID)
	}
	if len(toDelete) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Where("id IN ?", toDelete).Delete(&types.EvalDeepRun{}).Error
}

// CreateCandidate inserts a new DSPy/offline-optimized candidate prompt.
func (r *EvalS2Repository) CreateCandidate(ctx context.Context, cand *types.EvalPromptCandidate) error {
	if cand.Metrics != nil {
		if b, err := json.Marshal(cand.Metrics); err == nil {
			cand.MetricsJSON = string(b)
		}
	}
	if err := r.db.WithContext(ctx).Create(cand).Error; err != nil {
		return err
	}
	hydrateCandidate(cand)
	return nil
}

// ListCandidates returns candidate prompts for a tenant filtered optionally by status and agentID.
func (r *EvalS2Repository) ListCandidates(
	ctx context.Context,
	tenantID uint64,
	status types.EvalPromptCandidateStatus,
	agentID string,
	limit int,
) ([]types.EvalPromptCandidate, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	q := r.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if status != "" {
		q = q.Where("status = ?", status)
	}
	if agentID != "" {
		q = q.Where("agent_id = ?", agentID)
	}
	var rows []types.EvalPromptCandidate
	if err := q.Order("created_at DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		hydrateCandidate(&rows[i])
	}
	return rows, nil
}

// GetCandidate loads one candidate prompt scoped to tenantID.
func (r *EvalS2Repository) GetCandidate(
	ctx context.Context,
	tenantID uint64,
	candidateID string,
) (*types.EvalPromptCandidate, error) {
	var row types.EvalPromptCandidate
	if err := r.db.WithContext(ctx).
		Where("id = ? AND tenant_id = ?", candidateID, tenantID).
		First(&row).Error; err != nil {
		return nil, err
	}
	hydrateCandidate(&row)
	return &row, nil
}

// MarkCandidateReviewed atomically transitions a pending candidate to approved or rejected.
func (r *EvalS2Repository) MarkCandidateReviewed(
	ctx context.Context,
	tenantID uint64,
	candidateID string,
	status types.EvalPromptCandidateStatus,
	reviewerID, comment string,
	publishedVersion int,
	abEnabled bool,
) (*types.EvalPromptCandidate, error) {
	now := time.Now().UTC()
	res := r.db.WithContext(ctx).Model(&types.EvalPromptCandidate{}).
		Where("id = ? AND tenant_id = ? AND status = ?", candidateID, tenantID, types.EvalCandidatePending).
		Updates(map[string]any{
			"status":            status,
			"reviewed_by":       reviewerID,
			"review_comment":    comment,
			"reviewed_at":       now,
			"published_version": publishedVersion,
			"ab_test_enabled":   abEnabled,
		})
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrEvalCandidateNotPending
	}
	return r.GetCandidate(ctx, tenantID, candidateID)
}
