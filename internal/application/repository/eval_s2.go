package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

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
func (r *EvalS2Repository) RecoverInterruptedRuns(ctx context.Context) error {
	now := time.Now().UTC()
	return r.db.WithContext(ctx).Model(&types.EvalDeepRun{}).
		Where("status = ?", types.EvalRunRunning).
		Updates(map[string]any{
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

// PruneDeepRuns keeps at most keep latest deep runs per tenant.
func (r *EvalS2Repository) PruneDeepRuns(ctx context.Context, tenantID uint64, keep int) error {
	if keep <= 0 {
		return nil
	}
	var ids []string
	if err := r.db.WithContext(ctx).Model(&types.EvalDeepRun{}).
		Where("tenant_id = ?", tenantID).
		Order("created_at DESC").
		Offset(keep).
		Pluck("id", &ids).Error; err != nil || len(ids) == 0 {
		return err
	}
	return r.db.WithContext(ctx).Where("id IN ?", ids).Delete(&types.EvalDeepRun{}).Error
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
