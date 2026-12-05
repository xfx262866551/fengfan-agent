package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// ErrWorkflowNotFound indicates a missing or cross-tenant workflow definition.
var ErrWorkflowNotFound = errors.New("workflow definition not found")

// ErrWorkflowRunNotFound indicates a missing or cross-tenant workflow run.
var ErrWorkflowRunNotFound = errors.New("workflow run not found")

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
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	q := r.db.WithContext(ctx).Model(&types.WorkflowDefinition{}).Where("tenant_id = ?", tenantID)
	if publishedOnly {
		q = q.Where("is_published = ?", true)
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

// SetPublished toggles publication state and optionally updates the webhook secret.
func (r *AgentWorkflowRepository) SetPublished(
	ctx context.Context, tenantID uint64, id string, published bool, webhookSecret *string,
) error {
	updates := map[string]any{
		"is_published": published,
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
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	q := r.db.WithContext(ctx).Model(&types.WorkflowRun{}).
		Where("tenant_id = ? AND workflow_id = ?", tenantID, workflowID)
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

// UpdateRun updates mutable run fields scoped to tenantID.
func (r *AgentWorkflowRepository) UpdateRun(ctx context.Context, run *types.WorkflowRun) error {
	return r.db.WithContext(ctx).Model(&types.WorkflowRun{}).
		Where("id = ? AND tenant_id = ?", run.ID, run.TenantID).
		Updates(map[string]any{
			"status":         run.Status,
			"output_json":    run.Output,
			"variables_json": run.Variables,
			"error_message":  run.ErrorMessage,
			"started_at":     run.StartedAt,
			"completed_at":   run.CompletedAt,
			"updated_at":     time.Now(),
		}).Error
}

// CancelRun transitions a non-terminal run into cancelled state atomically.
func (r *AgentWorkflowRepository) CancelRun(ctx context.Context, tenantID uint64, runID, reason string) error {
	now := time.Now()
	res := r.db.WithContext(ctx).Model(&types.WorkflowRun{}).
		Where("id = ? AND tenant_id = ? AND status IN ?", runID, tenantID, []string{
			types.WorkflowRunPending,
			types.WorkflowRunRunning,
			types.WorkflowRunWaitingApproval,
		}).
		Updates(map[string]any{
			"status":        types.WorkflowRunCancelled,
			"error_message": reason,
			"completed_at":  &now,
			"updated_at":    now,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		// Distinguish not-found vs already terminal.
		var count int64
		if err := r.db.WithContext(ctx).Model(&types.WorkflowRun{}).
			Where("id = ? AND tenant_id = ?", runID, tenantID).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return ErrWorkflowRunNotFound
		}
	}
	return nil
}

// UpsertNodeExecution inserts or updates a node execution row for (run_id, node_id).
func (r *AgentWorkflowRepository) UpsertNodeExecution(
	ctx context.Context, exec *types.WorkflowNodeExecution,
) error {
	var existing types.WorkflowNodeExecution
	err := r.db.WithContext(ctx).
		Where("run_id = ? AND tenant_id = ? AND node_id = ?", exec.RunID, exec.TenantID, exec.NodeID).
		First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return r.db.WithContext(ctx).Create(exec).Error
	}
	if err != nil {
		return err
	}
	exec.ID = existing.ID
	return r.db.WithContext(ctx).Model(&types.WorkflowNodeExecution{}).
		Where("id = ? AND tenant_id = ?", existing.ID, exec.TenantID).
		Updates(map[string]any{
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
			"updated_at":       time.Now(),
		}).Error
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
	nextNodeStatus := types.WorkflowNodeStatusCompleted
	if approvalStatus == types.WorkflowApprovalRejected {
		nextNodeStatus = types.WorkflowNodeStatusCompleted
	}
	res := r.db.WithContext(ctx).Model(&types.WorkflowNodeExecution{}).
		Where("run_id = ? AND tenant_id = ? AND node_id = ? AND status = ?",
			runID, tenantID, nodeID, types.WorkflowNodeStatusWaitingApproval).
		Updates(map[string]any{
			"status":           nextNodeStatus,
			"approval_status":  approvalStatus,
			"approved_by":      actorID,
			"approval_comment": comment,
			"output_json":      output,
			"completed_at":     &now,
			"updated_at":       now,
		})
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrWorkflowApprovalState
	}
	var updated types.WorkflowNodeExecution
	if err := r.db.WithContext(ctx).
		Where("run_id = ? AND tenant_id = ? AND node_id = ?", runID, tenantID, nodeID).
		First(&updated).Error; err != nil {
		return nil, err
	}
	return &updated, nil
}
