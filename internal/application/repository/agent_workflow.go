package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrWorkflowNotFound indicates a missing or cross-tenant workflow definition.
var ErrWorkflowNotFound = errors.New("workflow definition not found")

// ErrWorkflowRunNotFound indicates a missing or cross-tenant workflow run.
var ErrWorkflowRunNotFound = errors.New("workflow run not found")

// ErrWorkflowRunTerminal indicates a write was rejected because the run has ended.
var ErrWorkflowRunTerminal = errors.New("workflow run is terminal")

// ErrWorkflowApprovalState indicates a node is no longer waiting for approval.
var ErrWorkflowApprovalState = errors.New("workflow node is not waiting for approval")

// AgentWorkflowRepository encapsulates tenant-isolated persistence for S1 workflows.
type AgentWorkflowRepository struct {
	db *gorm.DB
}

// NewAgentWorkflowRepository constructs an AgentWorkflowRepository.
func NewAgentWorkflowRepository(db *gorm.DB) *AgentWorkflowRepository {
	return &AgentWorkflowRepository{db: db}
}

// CreateDefinition persists a new workflow definition.
func (r *AgentWorkflowRepository) CreateDefinition(ctx context.Context, def *types.WorkflowDefinition) error {
	return r.db.WithContext(ctx).Create(def).Error
}

// GetDefinition returns one active workflow definition strictly scoped to tenantID.
func (r *AgentWorkflowRepository) GetDefinition(
	ctx context.Context, tenantID uint64, id string,
) (*types.WorkflowDefinition, error) {
	var def types.WorkflowDefinition
	err := r.db.WithContext(ctx).
		Where("id = ? AND tenant_id = ?", id, tenantID).
		First(&def).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrWorkflowNotFound
	}
	if err != nil {
		return nil, err
	}
	def.HasWebhookKey = def.WebhookSecret != ""
	return &def, nil
}

// GetPublishedWebhookDefinition fetches an active published workflow by ID for webhook
// dispatch (tenant is verified via the workflow's own secret).
func (r *AgentWorkflowRepository) GetPublishedWebhookDefinition(
	ctx context.Context, id string,
) (*types.WorkflowDefinition, error) {
	var def types.WorkflowDefinition
	err := r.db.WithContext(ctx).
		Where("id = ? AND is_published = ? AND trigger_type = ?", id, true, types.WorkflowTriggerWebhook).
		First(&def).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrWorkflowNotFound
	}
	if err != nil {
		return nil, err
	}
	def.HasWebhookKey = def.WebhookSecret != ""
	return &def, nil
}

// ListDefinitions lists active workflow definitions for a tenant with pagination.
func (r *AgentWorkflowRepository) ListDefinitions(
	ctx context.Context, tenantID uint64, publishedOnly bool, page, pageSize int,
) ([]types.WorkflowDefinition, int64, error) {
	return r.ListDefinitionsScoped(ctx, tenantID, "", true, publishedOnly, page, pageSize)
}

// ListDefinitionsScoped enforces visibility so non-admin callers only see published workflows
// and their own unpublished drafts (任务203/R1-#8).
func (r *AgentWorkflowRepository) ListDefinitionsScoped(
	ctx context.Context,
	tenantID uint64,
	viewerUserID string,
	isAdmin bool,
	publishedOnly bool,
	page, pageSize int,
) ([]types.WorkflowDefinition, int64, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	q := r.db.WithContext(ctx).Model(&types.WorkflowDefinition{}).Where("tenant_id = ?", tenantID)
	if publishedOnly {
		q = q.Where("is_published = ?", true)
	} else if !isAdmin {
		if strings.TrimSpace(viewerUserID) != "" {
			q = q.Where("(is_published = ? OR created_by = ?)", true, strings.TrimSpace(viewerUserID))
		} else {
			q = q.Where("is_published = ?", true)
		}
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []types.WorkflowDefinition
	err := q.Order("updated_at DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error
	if err != nil {
		return nil, 0, err
	}
	for i := range items {
		items[i].HasWebhookKey = items[i].WebhookSecret != ""
	}
	return items, total, nil
}

// ListPublishedScheduledDefinitions returns all active published cron workflows across tenants
// for the background scheduler tick.
func (r *AgentWorkflowRepository) ListPublishedScheduledDefinitions(
	ctx context.Context,
) ([]types.WorkflowDefinition, error) {
	var items []types.WorkflowDefinition
	err := r.db.WithContext(ctx).
		Where("is_published = ? AND trigger_type = ?", true, types.WorkflowTriggerScheduled).
		Find(&items).Error
	return items, err
}

// UpdateDefinition updates a tenant's workflow definition and increments version.
func (r *AgentWorkflowRepository) UpdateDefinition(ctx context.Context, def *types.WorkflowDefinition) error {
	res := r.db.WithContext(ctx).Model(&types.WorkflowDefinition{}).
		Where("id = ? AND tenant_id = ?", def.ID, def.TenantID).
		Updates(map[string]any{
			"name":           def.Name,
			"description":    def.Description,
			"graph_json":     def.Graph,
			"trigger_type":   def.TriggerType,
			"trigger_config": def.TriggerConfig,
			"version":        def.Version,
			"is_published":   def.IsPublished,
			"published_by":   def.PublishedBy,
			"updated_at":     time.Now(),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrWorkflowNotFound
	}
	return nil
}

// SetPublished toggles publication state, records published_by, and optionally updates the webhook secret.
func (r *AgentWorkflowRepository) SetPublished(
	ctx context.Context, tenantID uint64, id string, published bool, publishedBy string, webhookSecret *string,
) error {
	pubActor := ""
	if published {
		pubActor = publishedBy
	}
	updates := map[string]any{
		"is_published": published,
		"published_by": pubActor,
		"updated_at":   time.Now(),
	}
	if webhookSecret != nil {
		updates["webhook_secret"] = *webhookSecret
	}
	res := r.db.WithContext(ctx).Model(&types.WorkflowDefinition{}).
		Where("id = ? AND tenant_id = ?", id, tenantID).
		Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrWorkflowNotFound
	}
	return nil
}

// SoftDeleteDefinition soft-deletes a workflow definition in the given tenant.
func (r *AgentWorkflowRepository) SoftDeleteDefinition(ctx context.Context, tenantID uint64, id string) error {
	res := r.db.WithContext(ctx).
		Where("id = ? AND tenant_id = ?", id, tenantID).
		Delete(&types.WorkflowDefinition{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrWorkflowNotFound
	}
	return nil
}

// CreateRun inserts a new workflow run.
func (r *AgentWorkflowRepository) CreateRun(ctx context.Context, run *types.WorkflowRun) error {
	return r.db.WithContext(ctx).Create(run).Error
}

// GetRun returns one run and its ordered node executions scoped to tenantID.
func (r *AgentWorkflowRepository) GetRun(
	ctx context.Context, tenantID uint64, runID string,
) (*types.WorkflowRun, error) {
	var run types.WorkflowRun
	err := r.db.WithContext(ctx).
		Where("id = ? AND tenant_id = ?", runID, tenantID).
		First(&run).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrWorkflowRunNotFound
	}
	if err != nil {
		return nil, err
	}
	nodes, err := r.ListNodeExecutions(ctx, tenantID, runID)
	if err != nil {
		return nil, err
	}
	run.Nodes = nodes
	return &run, nil
}

// ListRuns lists execution history for a workflow in a tenant.
func (r *AgentWorkflowRepository) ListRuns(
	ctx context.Context, tenantID uint64, workflowID string, page, pageSize int,
) ([]types.WorkflowRun, int64, error) {
	return r.ListRunsFiltered(ctx, tenantID, workflowID, "", page, pageSize)
}

// ListRunsFiltered lists execution history for a workflow in a tenant with optional created_by filter.
func (r *AgentWorkflowRepository) ListRunsFiltered(
	ctx context.Context, tenantID uint64, workflowID, createdBy string, page, pageSize int,
) ([]types.WorkflowRun, int64, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	q := r.db.WithContext(ctx).Model(&types.WorkflowRun{}).
		Where("tenant_id = ? AND workflow_id = ?", tenantID, workflowID)
	if createdBy != "" {
		q = q.Where("created_by = ?", createdBy)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var runs []types.WorkflowRun
	err := q.Order("created_at DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&runs).Error
	return runs, total, err
}

// LatestScheduledRun returns the latest scheduled run for a workflow (used by cron deduplication).
func (r *AgentWorkflowRepository) LatestScheduledRun(
	ctx context.Context, tenantID uint64, workflowID string,
) (*types.WorkflowRun, error) {
	var run types.WorkflowRun
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND workflow_id = ? AND trigger_type = ?",
			tenantID, workflowID, types.WorkflowTriggerScheduled).
		Order("created_at DESC").
		First(&run).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &run, nil
}

// DeleteRun removes an ephemeral workflow run and its node execution records (used to keep
// production workflow_runs clean after release-gate dry-run evaluation sweeps).
func (r *AgentWorkflowRepository) DeleteRun(ctx context.Context, tenantID uint64, runID string) error {
	if r == nil || r.db == nil || strings.TrimSpace(runID) == "" {
		return nil
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("run_id = ? AND tenant_id = ?", runID, tenantID).
			Delete(&types.WorkflowNodeExecution{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ? AND tenant_id = ?", runID, tenantID).
			Delete(&types.WorkflowRun{}).Error
	})
}

// writableRun serializes updates to a run and its nodes with cancellation.
func writableRun(tx *gorm.DB, tenantID uint64, runID string) *gorm.DB {
	return tx.Model(&types.WorkflowRun{}).
		Where("id = ? AND tenant_id = ? AND status IN ?", runID, tenantID, []string{
			types.WorkflowRunPending, types.WorkflowRunRunning, types.WorkflowRunWaitingApproval,
		})
}

// Reject stale writes before publishing any progress or terminal events.
func checkRunWrite(res *gorm.DB) error {
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ErrWorkflowRunTerminal
	}
	return nil
}

// UpdateRun updates mutable run fields scoped to tenantID without resurrecting a run that was
// already transitioned into a terminal state (cancelled/completed/failed — 任务203/R2-#12).
func (r *AgentWorkflowRepository) UpdateRun(ctx context.Context, run *types.WorkflowRun) error {
	res := writableRun(r.db.WithContext(ctx), run.TenantID, run.ID).
		Updates(map[string]any{
			"status":         run.Status,
			"output_json":    run.Output,
			"variables_json": run.Variables,
			"error_message":  run.ErrorMessage,
			"started_at":     run.StartedAt,
			"completed_at":   run.CompletedAt,
			"updated_at":     time.Now(),
		})
	return checkRunWrite(res)
}

// TryClaimResumeAfterApproval atomically transitions a run from waiting_approval -> running ONLY when
// all pending waiting_approval nodes for the run have been resolved, preventing concurrent duplicate
// executeRun goroutines on parallel approval waves (任务203/R2-#12).
func (r *AgentWorkflowRepository) TryClaimResumeAfterApproval(
	ctx context.Context, tenantID uint64, runID string,
) (bool, error) {
	claimed := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var pendingCnt int64
		if err := tx.Model(&types.WorkflowNodeExecution{}).
			Where("run_id = ? AND tenant_id = ? AND status = ?",
				runID, tenantID, types.WorkflowNodeStatusWaitingApproval).
			Count(&pendingCnt).Error; err != nil {
			return err
		}
		if pendingCnt > 0 {
			return nil
		}
		res := tx.Model(&types.WorkflowRun{}).
			Where("id = ? AND tenant_id = ? AND status = ?",
				runID, tenantID, types.WorkflowRunWaitingApproval).
			Updates(map[string]any{
				"status":     types.WorkflowRunRunning,
				"updated_at": time.Now(),
			})
		if res.Error != nil {
			return res.Error
		}
		claimed = res.RowsAffected > 0
		return nil
	})
	return claimed, err
}

// CancelRun transitions a run and all unfinished nodes to cancelled atomically.
func (r *AgentWorkflowRepository) CancelRun(
	ctx context.Context, tenantID uint64, runID, reason string, graph types.WorkflowGraph,
) (bool, error) {
	now := time.Now()
	cancelled := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := writableRun(tx, tenantID, runID).Updates(map[string]any{
			"status": types.WorkflowRunCancelled, "error_message": reason, "completed_at": &now, "updated_at": now,
		})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			var count int64
			if err := tx.Model(&types.WorkflowRun{}).Where("id = ? AND tenant_id = ?", runID, tenantID).
				Count(&count).Error; err != nil {
				return err
			}
			if count == 0 {
				return ErrWorkflowRunNotFound
			}
			return nil
		}
		if err := tx.Model(&types.WorkflowNodeExecution{}).
			Where("run_id = ? AND tenant_id = ? AND status NOT IN ?", runID, tenantID, []string{
				types.WorkflowNodeStatusCompleted, types.WorkflowNodeStatusFailed,
				types.WorkflowNodeStatusSkipped, types.WorkflowNodeStatusCancelled,
			}).Updates(map[string]any{
			"status": types.WorkflowNodeStatusCancelled, "approval_status": "",
			"error_message": reason, "completed_at": &now, "updated_at": now,
		}).Error; err != nil {
			return err
		}
		// Persist cancellation for graph nodes that had not yet been scheduled and
		// therefore did not have an execution row when cancellation won the race.
		for _, node := range graph.Nodes {
			exec := types.WorkflowNodeExecution{
				RunID: runID, TenantID: tenantID, NodeID: node.ID, NodeType: node.Type,
				NodeLabel: node.Label, Status: types.WorkflowNodeStatusCancelled,
				ErrorMessage: reason, CompletedAt: &now, UpdatedAt: now,
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "run_id"}, {Name: "node_id"}}, DoNothing: true,
			}).Create(&exec).Error; err != nil {
				return err
			}
		}
		cancelled = true
		return nil
	})
	return cancelled, err
}

// UpsertNodeExecution atomically inserts or updates a node execution row for (run_id, node_id)
// backed by uq_workflow_node_exec_run_node (任务203/R2-#12).
func (r *AgentWorkflowRepository) UpsertNodeExecution(
	ctx context.Context, exec *types.WorkflowNodeExecution,
) error {
	now := time.Now()
	if exec.UpdatedAt.IsZero() {
		exec.UpdatedAt = now
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		guard := writableRun(tx, exec.TenantID, exec.RunID).Update("updated_at", now)
		if err := checkRunWrite(guard); err != nil {
			return err
		}
		return tx.
			Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "run_id"}, {Name: "node_id"}},
				DoUpdates: clause.Assignments(map[string]any{
					"node_type":        exec.NodeType,
					"node_label":       exec.NodeLabel,
					"status":           exec.Status,
					"attempt":          exec.Attempt,
					"input_json":       exec.Input,
					"output_json":      exec.Output,
					"error_message":    exec.ErrorMessage,
					"approval_status":  exec.ApprovalStatus,
					"approved_by":      exec.ApprovedBy,
					"approval_comment": exec.ApprovalComment,
					"started_at":       exec.StartedAt,
					"completed_at":     exec.CompletedAt,
					"duration_ms":      exec.DurationMs,
					"updated_at":       now,
				}),
			}).
			Create(exec).Error
	})
	if err != nil {
		return err
	}
	// PROD-P0-08: On conflict DO UPDATE, PostgreSQL/SQLite keep the original row's `id` while GORM BeforeCreate
	// may have assigned a fresh UUID to `exec.ID` in memory. Sync back the authoritative DB `id` so IM cards
	// always carry the real primary key stored in `workflow_node_executions`.
	if exec.RunID != "" && exec.NodeID != "" {
		var dbID string
		if qErr := r.db.WithContext(ctx).
			Model(&types.WorkflowNodeExecution{}).
			Select("id").
			Where("run_id = ? AND node_id = ?", exec.RunID, exec.NodeID).
			Take(&dbID).Error; qErr == nil && dbID != "" {
			exec.ID = dbID
		}
	}
	return nil
}

// ListNodeExecutions returns all node execution records for a run scoped to tenantID.
func (r *AgentWorkflowRepository) ListNodeExecutions(
	ctx context.Context, tenantID uint64, runID string,
) ([]types.WorkflowNodeExecution, error) {
	var nodes []types.WorkflowNodeExecution
	err := r.db.WithContext(ctx).
		Where("run_id = ? AND tenant_id = ?", runID, tenantID).
		Order("created_at ASC, id ASC").
		Find(&nodes).Error
	return nodes, err
}

// ResolveApproval atomically transitions a waiting_approval node into approved/rejected.
// Prevents concurrent double-approval race conditions via WHERE status = 'waiting_approval'.
func (r *AgentWorkflowRepository) ResolveApproval(
	ctx context.Context,
	tenantID uint64,
	runID, nodeID, actorID, approvalStatus, comment string,
	output types.WorkflowJSON,
) (*types.WorkflowNodeExecution, error) {
	now := time.Now()
	var updated types.WorkflowNodeExecution
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		guard := writableRun(tx, tenantID, runID).Update("updated_at", now)
		if err := checkRunWrite(guard); err != nil {
			if errors.Is(err, ErrWorkflowRunTerminal) {
				return errors.Join(ErrWorkflowApprovalState, err)
			}
			return err
		}
		res := tx.Model(&types.WorkflowNodeExecution{}).
			Where("run_id = ? AND tenant_id = ? AND node_id = ? AND status = ?",
				runID, tenantID, nodeID, types.WorkflowNodeStatusWaitingApproval).
			Updates(map[string]any{
				"status": types.WorkflowNodeStatusCompleted, "approval_status": approvalStatus,
				"approved_by": actorID, "approval_comment": comment, "output_json": output,
				"completed_at": &now, "updated_at": now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrWorkflowApprovalState
		}
		return tx.Where("run_id = ? AND tenant_id = ? AND node_id = ?", runID, tenantID, nodeID).
			First(&updated).Error
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// WorkflowWaitingApprovalItem represents a pending S1 human_approval node joined with run and workflow metadata.
type WorkflowWaitingApprovalItem struct {
	ExecutionID    string
	RunID          string
	WorkflowID     string
	WorkflowName   string
	TenantID       uint64
	NodeID         string
	NodeLabel      string
	Input          types.WorkflowJSON
	RunCreatedBy   string
	RunTriggerType string
	Graph          types.WorkflowGraph
	CreatedAt      time.Time
}

// GetNodeExecutionByID fetches a single WorkflowNodeExecution by primary key scoped to tenantID.
func (r *AgentWorkflowRepository) GetNodeExecutionByID(
	ctx context.Context, tenantID uint64, execID string,
) (*types.WorkflowNodeExecution, error) {
	var exec types.WorkflowNodeExecution
	err := r.db.WithContext(ctx).
		Where("id = ? AND tenant_id = ?", execID, tenantID).
		First(&exec).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrWorkflowApprovalState
	}
	if err != nil {
		return nil, err
	}
	return &exec, nil
}

// ListWaitingApprovals lists pending human_approval node executions in a tenant.
func (r *AgentWorkflowRepository) ListWaitingApprovals(
	ctx context.Context, tenantID uint64, limit int,
) ([]WorkflowWaitingApprovalItem, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var execs []types.WorkflowNodeExecution
	if err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND status = ?", tenantID, types.WorkflowNodeStatusWaitingApproval).
		Order("created_at DESC").
		Limit(limit).
		Find(&execs).Error; err != nil {
		return nil, err
	}
	if len(execs) == 0 {
		return nil, nil
	}
	runIDs := make([]string, 0, len(execs))
	for _, e := range execs {
		runIDs = append(runIDs, e.RunID)
	}
	var runs []types.WorkflowRun
	if err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND id IN ? AND status = ?", tenantID, runIDs, types.WorkflowRunWaitingApproval).
		Find(&runs).Error; err != nil {
		return nil, err
	}
	runMap := make(map[string]types.WorkflowRun, len(runs))
	wfIDs := make([]string, 0, len(runs))
	for _, run := range runs {
		runMap[run.ID] = run
		wfIDs = append(wfIDs, run.WorkflowID)
	}
	if len(runMap) == 0 {
		return nil, nil
	}
	var defs []types.WorkflowDefinition
	_ = r.db.WithContext(ctx).
		Where("tenant_id = ? AND id IN ?", tenantID, wfIDs).
		Find(&defs).Error
	defMap := make(map[string]types.WorkflowDefinition, len(defs))
	for _, d := range defs {
		defMap[d.ID] = d
	}

	out := make([]WorkflowWaitingApprovalItem, 0, len(execs))
	for _, e := range execs {
		run, ok := runMap[e.RunID]
		if !ok {
			continue
		}
		def := defMap[run.WorkflowID]
		graph := run.GraphSnapshot
		if len(graph.Nodes) == 0 {
			graph = def.Graph
		}
		out = append(out, WorkflowWaitingApprovalItem{
			ExecutionID:    e.ID,
			RunID:          e.RunID,
			WorkflowID:     run.WorkflowID,
			WorkflowName:   def.Name,
			TenantID:       e.TenantID,
			NodeID:         e.NodeID,
			NodeLabel:      e.NodeLabel,
			Input:          e.Input,
			RunCreatedBy:   run.CreatedBy,
			RunTriggerType: run.TriggerType,
			Graph:          graph,
			CreatedAt:      e.CreatedAt,
		})
	}
	return out, nil
}

// ReapZombieAndExpiredRuns marks abandoned running runs (older than runningCutoff) and
// expired waiting_approval runs (older than approvalCutoff) as failed so cron/workers never wedge.
func (r *AgentWorkflowRepository) ReapZombieAndExpiredRuns(
	ctx context.Context, now, runningCutoff, approvalCutoff time.Time,
) error {
	var staleRunIDs []string
	_ = r.db.WithContext(ctx).Model(&types.WorkflowRun{}).
		Where("(status IN ? AND updated_at < ?) OR (status = ? AND updated_at < ?)",
			[]string{types.WorkflowRunPending, types.WorkflowRunRunning}, runningCutoff,
			types.WorkflowRunWaitingApproval, approvalCutoff,
		).
		Pluck("id", &staleRunIDs).Error
	if len(staleRunIDs) == 0 {
		return nil
	}
	_ = r.db.WithContext(ctx).Model(&types.WorkflowNodeExecution{}).
		Where("run_id IN ? AND status IN ?", staleRunIDs, []string{
			types.WorkflowNodeStatusRunning,
			types.WorkflowNodeStatusWaitingApproval,
		}).
		Updates(map[string]any{
			"status":        types.WorkflowNodeStatusFailed,
			"error_message": "workflow timed out or worker interrupted",
			"completed_at":  &now,
			"updated_at":    now,
		}).Error
	return r.db.WithContext(ctx).Model(&types.WorkflowRun{}).
		Where("id IN ? AND status IN ?", staleRunIDs, []string{
			types.WorkflowRunPending,
			types.WorkflowRunRunning,
			types.WorkflowRunWaitingApproval,
		}).
		Updates(map[string]any{
			"status":        types.WorkflowRunFailed,
			"error_message": "workflow timed out or approval expired",
			"completed_at":  &now,
			"updated_at":    now,
		}).Error
}

// PruneExpiredTerminalRuns removes terminal workflow_runs older than retentionCutoff and explicitly
// deletes child workflow_node_executions first so SQLite (without foreign-key cascade) never leaks rows (任务203/R2-#17).
func (r *AgentWorkflowRepository) PruneExpiredTerminalRuns(ctx context.Context, retentionCutoff time.Time) error {
	terminalStatuses := []string{
		types.WorkflowRunCompleted,
		types.WorkflowRunFailed,
		types.WorkflowRunCancelled,
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		subQuery := tx.Model(&types.WorkflowRun{}).
			Select("id").
			Where("status IN ? AND completed_at IS NOT NULL AND completed_at < ?", terminalStatuses, retentionCutoff)
		if err := tx.Where("run_id IN (?)", subQuery).Delete(&types.WorkflowNodeExecution{}).Error; err != nil {
			return err
		}
		return tx.Where("status IN ? AND completed_at IS NOT NULL AND completed_at < ?", terminalStatuses, retentionCutoff).
			Delete(&types.WorkflowRun{}).Error
	})
}
