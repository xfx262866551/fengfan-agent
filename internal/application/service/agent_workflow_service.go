package service

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
)

// WorkflowAuditAction constants for audit trail consistency.
const (
	auditWorkflowCreated  types.AuditAction = "workflow.created"
	auditWorkflowUpdated  types.AuditAction = "workflow.updated"
	auditWorkflowDeleted  types.AuditAction = "workflow.deleted"
	auditWorkflowPublish  types.AuditAction = "workflow.published"
	auditWorkflowRunStart types.AuditAction = "workflow.run_started"
	auditWorkflowApproved types.AuditAction = "workflow.node_approved"
	auditWorkflowRejected types.AuditAction = "workflow.node_rejected"
)

// ErrWorkflowValidationFailed is returned when a DAG fails static validation.
var ErrWorkflowValidationFailed = errors.New("workflow DAG validation failed")

// ErrWorkflowWebhookUnauthorized is returned when a webhook secret is invalid.
var ErrWorkflowWebhookUnauthorized = errors.New("invalid workflow webhook secret")

// WorkflowCreateInput carries creation fields for a workflow definition.
type WorkflowCreateInput struct {
	Name        string
	Description string
	Graph       types.WorkflowGraph
}

// WorkflowUpdateInput carries update fields for a workflow definition.
type WorkflowUpdateInput struct {
	Name        string
	Description string
	Graph       types.WorkflowGraph
}

// WorkflowPublishResult returns publication status and (only on generation/rotation) secret.
type WorkflowPublishResult struct {
	Workflow      *types.WorkflowDefinition `json:"workflow"`
	WebhookSecret string                    `json:"webhook_secret,omitempty"`
}

// workflowEventHub manages in-process SSE subscribers keyed by runID.
type workflowEventHub struct {
	mu   sync.RWMutex
	subs map[string]map[chan types.WorkflowRunEvent]struct{}
}

func newWorkflowEventHub() *workflowEventHub {
	return &workflowEventHub{
		subs: make(map[string]map[chan types.WorkflowRunEvent]struct{}),
	}
}

func (h *workflowEventHub) Subscribe(runID string) (<-chan types.WorkflowRunEvent, func()) {
	ch := make(chan types.WorkflowRunEvent, 64)
	h.mu.Lock()
	if h.subs[runID] == nil {
		h.subs[runID] = make(map[chan types.WorkflowRunEvent]struct{})
	}
	h.subs[runID][ch] = struct{}{}
	h.mu.Unlock()

	unsubscribe := func() {
		h.mu.Lock()
		if set, ok := h.subs[runID]; ok {
			if _, exists := set[ch]; exists {
				delete(set, ch)
				close(ch)
			}
			if len(set) == 0 {
				delete(h.subs, runID)
			}
		}
		h.mu.Unlock()
	}
	return ch, unsubscribe
}

func (h *workflowEventHub) Publish(evt types.WorkflowRunEvent) {
	if evt.Timestamp.IsZero() {
		evt.Timestamp = time.Now().UTC()
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.subs[evt.RunID] {
		select {
		case ch <- evt:
		default:
			// Drop oldest burst if subscriber is slow so coordinator never blocks.
		}
	}
}

// AgentWorkflowService coordinates S1 visual agent workflow definitions, runs,
// DAG wave parallelism, checkpoint resume, SSE progress, and built-in tool invocation.
type AgentWorkflowService struct {
	repo               *repository.AgentWorkflowRepository
	modelService       interfaces.ModelService
	kbService          interfaces.KnowledgeBaseService
	customAgentService interfaces.CustomAgentService
	externalDB         WorkflowExternalDBRunner
	codeRunner         WorkflowCodeRunner
	auditService       interfaces.AuditLogService
	taskEnqueuer       interfaces.TaskEnqueuer
	httpClient         *http.Client

	// allowLoopbackHTTPForTest is strictly for unit tests using httptest.Server.
	allowLoopbackHTTPForTest bool

	hub           *workflowEventHub
	cancelMu      sync.Mutex
	activeCancels map[string]context.CancelFunc
	runTimeout    time.Duration
}

// NewAgentWorkflowService constructs an AgentWorkflowService with strongly typed dependencies.
func NewAgentWorkflowService(
	repo *repository.AgentWorkflowRepository,
	modelService interfaces.ModelService,
	kbService interfaces.KnowledgeBaseService,
	customAgentService interfaces.CustomAgentService,
	externalDB WorkflowExternalDBRunner,
	auditService interfaces.AuditLogService,
	taskEnqueuer interfaces.TaskEnqueuer,
) *AgentWorkflowService {
	return &AgentWorkflowService{
		repo:               repo,
		modelService:       modelService,
		kbService:          kbService,
		customAgentService: customAgentService,
		externalDB:         externalDB,
		auditService:       auditService,
		taskEnqueuer:       taskEnqueuer,
		hub:                newWorkflowEventHub(),
		activeCancels:      make(map[string]context.CancelFunc),
		runTimeout:         5 * time.Minute,
	}
}

// SetCodeRunner injects an isolated sandbox code executor (named narrow interface).
func (s *AgentWorkflowService) SetCodeRunner(r WorkflowCodeRunner) {
	s.codeRunner = r
}

// Templates returns built-in enterprise workflow starter templates.
func (s *AgentWorkflowService) Templates() []types.WorkflowTemplate {
	return BuiltinWorkflowTemplates()
}

// Validate validates a workflow DAG without persisting it.
func (s *AgentWorkflowService) Validate(graph types.WorkflowGraph) types.WorkflowValidationResult {
	return ValidateWorkflowGraph(graph)
}

// Create validates and creates a new workflow definition draft.
func (s *AgentWorkflowService) Create(
	ctx context.Context, tenantID uint64, actorID string, in WorkflowCreateInput,
) (*types.WorkflowDefinition, *types.WorkflowValidationResult, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, nil, errors.New("workflow name is required")
	}
	if len([]rune(name)) > 200 {
		return nil, nil, errors.New("workflow name cannot exceed 200 characters")
	}
	val := ValidateWorkflowGraph(in.Graph)
	if !val.Valid {
		return nil, &val, ErrWorkflowValidationFailed
	}

	triggerType, triggerCfg := extractTriggerMeta(in.Graph)
	def := &types.WorkflowDefinition{
		ID:            uuid.NewString(),
		TenantID:      tenantID,
		Name:          name,
		Description:   strings.TrimSpace(in.Description),
		Graph:         in.Graph,
		TriggerType:   triggerType,
		TriggerConfig: triggerCfg,
		Version:       1,
		IsPublished:   false,
		CreatedBy:     actorID,
	}
	if err := s.repo.CreateDefinition(ctx, def); err != nil {
		return nil, nil, err
	}
	s.recordAudit(ctx, tenantID, actorID, auditWorkflowCreated, def.ID, map[string]any{
		"name": def.Name, "trigger_type": def.TriggerType,
	})
	return def, &val, nil
}

// Get retrieves one workflow definition strictly scoped to tenantID.
func (s *AgentWorkflowService) Get(
	ctx context.Context, tenantID uint64, id string,
) (*types.WorkflowDefinition, error) {
	return s.repo.GetDefinition(ctx, tenantID, id)
}

// List returns paginated workflow definitions for tenantID.
func (s *AgentWorkflowService) List(
	ctx context.Context, tenantID uint64, publishedOnly bool, page, pageSize int,
) ([]types.WorkflowDefinition, int64, error) {
	return s.repo.ListDefinitions(ctx, tenantID, publishedOnly, page, pageSize)
}

// Update validates and updates an existing workflow definition, incrementing its version.
func (s *AgentWorkflowService) Update(
	ctx context.Context, tenantID uint64, actorID, id string, in WorkflowUpdateInput,
) (*types.WorkflowDefinition, *types.WorkflowValidationResult, error) {
	existing, err := s.repo.GetDefinition(ctx, tenantID, id)
	if err != nil {
		return nil, nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = existing.Name
	}
	if len([]rune(name)) > 200 {
		return nil, nil, errors.New("workflow name cannot exceed 200 characters")
	}
	val := ValidateWorkflowGraph(in.Graph)
	if !val.Valid {
		return nil, &val, ErrWorkflowValidationFailed
	}
	triggerType, triggerCfg := extractTriggerMeta(in.Graph)
	existing.Name = name
	existing.Description = strings.TrimSpace(in.Description)
	existing.Graph = in.Graph
	existing.TriggerType = triggerType
	existing.TriggerConfig = triggerCfg
	existing.Version++
	if err := s.repo.UpdateDefinition(ctx, existing); err != nil {
		return nil, nil, err
	}
	s.recordAudit(ctx, tenantID, actorID, auditWorkflowUpdated, existing.ID, map[string]any{
		"version": existing.Version, "trigger_type": existing.TriggerType,
	})
	return existing, &val, nil
}

// Delete soft-deletes a workflow definition in tenantID.
func (s *AgentWorkflowService) Delete(ctx context.Context, tenantID uint64, actorID, id string) error {
	if err := s.repo.SoftDeleteDefinition(ctx, tenantID, id); err != nil {
		return err
	}
	s.recordAudit(ctx, tenantID, actorID, auditWorkflowDeleted, id, nil)
	return nil
}

// Publish toggles publication status and generates/rotates webhook secret when needed.
func (s *AgentWorkflowService) Publish(
	ctx context.Context, tenantID uint64, actorID, id string, published, rotateSecret bool,
) (*WorkflowPublishResult, error) {
	def, err := s.repo.GetDefinition(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if published {
		if val := ValidateWorkflowGraph(def.Graph); !val.Valid {
			return nil, fmt.Errorf("%w: %s", ErrWorkflowValidationFailed, val.Errors[0].Message)
		}
	}
	var newSecretPtr *string
	var exposedSecret string
	if (published && def.TriggerType == types.WorkflowTriggerWebhook && def.WebhookSecret == "") || rotateSecret {
		sec := generateWebhookSecret()
		newSecretPtr = &sec
		exposedSecret = sec
	}
	if err := s.repo.SetPublished(ctx, tenantID, id, published, newSecretPtr); err != nil {
		return nil, err
	}
	updated, err := s.repo.GetDefinition(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, tenantID, actorID, auditWorkflowPublish, id, map[string]any{
		"is_published": published, "rotated_secret": rotateSecret,
	})
	return &WorkflowPublishResult{Workflow: updated, WebhookSecret: exposedSecret}, nil
}

// StartRun creates a run record and executes it synchronously (syncMode=true) or asynchronously
// via Asynq / SyncExecutor (with bounded background goroutine fallback).
func (s *AgentWorkflowService) StartRun(
	ctx context.Context,
	tenantID uint64,
	actorID, workflowID, triggerType string,
	inputs map[string]any,
	syncMode bool,
) (*types.WorkflowRun, error) {
	def, err := s.repo.GetDefinition(ctx, tenantID, workflowID)
	if err != nil {
		return nil, err
	}
	if val := ValidateWorkflowGraph(def.Graph); !val.Valid {
		return nil, fmt.Errorf("%w: %s", ErrWorkflowValidationFailed, val.Errors[0].Message)
	}
	if triggerType == "" {
		triggerType = types.WorkflowTriggerManual
	}
	if inputs == nil {
		inputs = map[string]any{}
	}
	run := &types.WorkflowRun{
		ID:              uuid.NewString(),
		WorkflowID:      def.ID,
		WorkflowVersion: def.Version,
		TenantID:        tenantID,
		TriggerType:     triggerType,
		Status:          types.WorkflowRunPending,
		Input:           types.WorkflowJSON(inputs),
		Output:          types.WorkflowJSON{},
		Variables:       types.WorkflowJSON{},
		CreatedBy:       actorID,
	}
	if err := s.repo.CreateRun(ctx, run); err != nil {
		return nil, err
	}
	s.recordAudit(ctx, tenantID, actorID, auditWorkflowRunStart, run.ID, map[string]any{
		"workflow_id": def.ID, "trigger_type": triggerType, "sync": syncMode,
	})

	if syncMode {
		runCtx := ensureTenantUserContext(ctx, tenantID, actorID)
		if err := s.executeRun(runCtx, tenantID, actorID, run.ID); err != nil {
			return nil, err
		}
		return s.repo.GetRun(ctx, tenantID, run.ID)
	}

	s.dispatchAsyncRun(ctx, tenantID, actorID, def.ID, run.ID)
	return run, nil
}

// TriggerWebhook validates a published webhook workflow's secret and starts a run.
func (s *AgentWorkflowService) TriggerWebhook(
	ctx context.Context, workflowID, secret string, inputs map[string]any, syncMode bool,
) (*types.WorkflowRun, error) {
	def, err := s.repo.GetPublishedWebhookDefinition(ctx, workflowID)
	if err != nil {
		return nil, err
	}
	if def.WebhookSecret == "" ||
		subtle.ConstantTimeCompare([]byte(def.WebhookSecret), []byte(strings.TrimSpace(secret))) != 1 {
		return nil, ErrWorkflowWebhookUnauthorized
	}
	return s.StartRun(ctx, def.TenantID, def.CreatedBy, def.ID, types.WorkflowTriggerWebhook, inputs, syncMode)
}

// Handle implements asynq.HandlerFunc / interfaces.TaskHandler for TypeAgentWorkflowRun.
func (s *AgentWorkflowService) Handle(ctx context.Context, t *asynq.Task) error {
	var payload types.AgentWorkflowRunPayload
	if err := json.Unmarshal(t.Payload(), &payload); err != nil {
		return fmt.Errorf("unmarshal agent workflow payload: %w", err)
	}
	runCtx := ensureTenantUserContext(ctx, payload.TenantID, payload.ActorID)
	return s.executeRun(runCtx, payload.TenantID, payload.ActorID, payload.RunID)
}

// GetRun returns run details with node execution history scoped to tenantID.
func (s *AgentWorkflowService) GetRun(
	ctx context.Context, tenantID uint64, runID string,
) (*types.WorkflowRun, error) {
	return s.repo.GetRun(ctx, tenantID, runID)
}

// ListRuns returns paginated runs for a workflow in tenantID.
func (s *AgentWorkflowService) ListRuns(
	ctx context.Context, tenantID uint64, workflowID string, page, pageSize int,
) ([]types.WorkflowRun, int64, error) {
	return s.repo.ListRuns(ctx, tenantID, workflowID, page, pageSize)
}

// CancelRun cancels a pending, running, or waiting_approval run.
func (s *AgentWorkflowService) CancelRun(ctx context.Context, tenantID uint64, runID string) error {
	if err := s.repo.CancelRun(ctx, tenantID, runID, "cancelled by user"); err != nil {
		return err
	}
	s.cancelMu.Lock()
	if cancelFn, ok := s.activeCancels[runID]; ok {
		cancelFn()
	}
	s.cancelMu.Unlock()

	s.hub.Publish(types.WorkflowRunEvent{
		Type:   "run_cancelled",
		RunID:  runID,
		Status: types.WorkflowRunCancelled,
		Error:  "cancelled by user",
	})
	return nil
}

// ApproveNode atomically approves a waiting human_approval node and resumes downstream DAG execution.
func (s *AgentWorkflowService) ApproveNode(
	ctx context.Context, tenantID uint64, actorID, runID, nodeID, comment string, syncMode bool,
) (*types.WorkflowRun, error) {
	return s.resolveApprovalAndResume(
		ctx, tenantID, actorID, runID, nodeID, types.WorkflowApprovalApproved, comment, syncMode)
}

// RejectNode atomically rejects a waiting human_approval node and resumes (or fails if no reject branch).
func (s *AgentWorkflowService) RejectNode(
	ctx context.Context, tenantID uint64, actorID, runID, nodeID, comment string, syncMode bool,
) (*types.WorkflowRun, error) {
	return s.resolveApprovalAndResume(
		ctx, tenantID, actorID, runID, nodeID, types.WorkflowApprovalRejected, comment, syncMode)
}

func (s *AgentWorkflowService) resolveApprovalAndResume(
	ctx context.Context,
	tenantID uint64,
	actorID, runID, nodeID, decision, comment string,
	syncMode bool,
) (*types.WorkflowRun, error) {
	run, err := s.repo.GetRun(ctx, tenantID, runID)
	if err != nil {
		return nil, err
	}
	out := types.WorkflowJSON{
		"approval_status":  decision,
		"approved_by":      actorID,
		"approval_comment": comment,
		"decided_at":       time.Now().UTC().Format(time.RFC3339),
	}
	nodeExec, err := s.repo.ResolveApproval(ctx, tenantID, runID, nodeID, actorID, decision, comment, out)
	if err != nil {
		return nil, err
	}
	action := auditWorkflowApproved
	if decision == types.WorkflowApprovalRejected {
		action = auditWorkflowRejected
	}
	s.recordAudit(ctx, tenantID, actorID, action, runID, map[string]any{
		"node_id": nodeID, "decision": decision, "comment": comment,
	})
	s.hub.Publish(types.WorkflowRunEvent{
		Type:      "node_completed",
		RunID:     runID,
		NodeID:    nodeExec.NodeID,
		NodeType:  nodeExec.NodeType,
		NodeLabel: nodeExec.NodeLabel,
		NodeState: types.WorkflowNodeStatusCompleted,
		Output:    map[string]any(out),
	})

	run.Status = types.WorkflowRunRunning
	if err := s.repo.UpdateRun(ctx, run); err != nil {
		return nil, err
	}

	if syncMode {
		runCtx := ensureTenantUserContext(ctx, tenantID, actorID)
		if err := s.executeRun(runCtx, tenantID, actorID, runID); err != nil {
			return nil, err
		}
		return s.repo.GetRun(ctx, tenantID, runID)
	}

	s.dispatchAsyncRun(ctx, tenantID, actorID, run.WorkflowID, runID)
	return s.repo.GetRun(ctx, tenantID, runID)
}

// SubscribeRunEvents subscribes to live SSE progress events for a run.
func (s *AgentWorkflowService) SubscribeRunEvents(runID string) (<-chan types.WorkflowRunEvent, func()) {
	return s.hub.Subscribe(runID)
}

// ListPublishedWorkflowsForTool implements tools.AgentWorkflowRunner.
func (s *AgentWorkflowService) ListPublishedWorkflowsForTool(
	ctx context.Context,
) ([]tools.AgentWorkflowSummary, error) {
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok || tenantID == 0 {
		return nil, errors.New("tenant context is required")
	}
	defs, _, err := s.repo.ListDefinitions(ctx, tenantID, true, 1, 50)
	if err != nil {
		return nil, err
	}
	out := make([]tools.AgentWorkflowSummary, 0, len(defs))
	for _, d := range defs {
		out = append(out, tools.AgentWorkflowSummary{
			ID:          d.ID,
			Name:        d.Name,
			Description: d.Description,
			TriggerType: d.TriggerType,
			Version:     d.Version,
		})
	}
	return out, nil
}

// RunWorkflowForTool implements tools.AgentWorkflowRunner.
func (s *AgentWorkflowService) RunWorkflowForTool(
	ctx context.Context, workflowID string, inputs map[string]any,
) (*tools.AgentWorkflowRunSummary, error) {
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok || tenantID == 0 {
		return nil, errors.New("tenant context is required")
	}
	actorID, _ := types.UserIDFromContext(ctx)
	def, err := s.repo.GetDefinition(ctx, tenantID, workflowID)
	if err != nil {
		return nil, err
	}
	if !def.IsPublished {
		return nil, errors.New("only published workflows can be invoked by the assistant")
	}
	run, err := s.StartRun(ctx, tenantID, actorID, def.ID, types.WorkflowTriggerAgentTool, inputs, true)
	if err != nil {
		return nil, err
	}
	return &tools.AgentWorkflowRunSummary{
		RunID:        run.ID,
		WorkflowID:   run.WorkflowID,
		WorkflowName: def.Name,
		Status:       run.Status,
		Output:       map[string]any(run.Output),
		ErrorMessage: run.ErrorMessage,
	}, nil
}

func (s *AgentWorkflowService) dispatchAsyncRun(
	ctx context.Context, tenantID uint64, actorID, workflowID, runID string,
) {
	if s.taskEnqueuer != nil {
		payloadBytes, err := json.Marshal(types.AgentWorkflowRunPayload{
			TenantID:   tenantID,
			RunID:      runID,
			WorkflowID: workflowID,
			ActorID:    actorID,
		})
		if err == nil {
			task := asynq.NewTask(types.TypeAgentWorkflowRun, payloadBytes)
			queue, ok := types.QueueForTaskType(types.TypeAgentWorkflowRun)
			if !ok {
				queue = types.QueueDefault
			}
			if _, enqErr := s.taskEnqueuer.Enqueue(task, asynq.Queue(queue), asynq.MaxRetry(1)); enqErr == nil {
				return
			} else {
				logger.Warnf(ctx, "[AgentWorkflow] asynq enqueue failed, falling back to goroutine: %v", enqErr)
			}
		}
	}
	// Fallback bounded background goroutine when Redis/Asynq is absent (Lite / unit tests).
	bgCtx := ensureTenantUserContext(context.Background(), tenantID, actorID)
	go func() {
		if err := s.executeRun(bgCtx, tenantID, actorID, runID); err != nil {
			logger.Errorf(bgCtx, "[AgentWorkflow] async run %s error: %v", runID, err)
		}
	}()
}

// executeRun runs or resumes a workflow DAG wave-by-wave until completion, failure,
// cancellation, or a human_approval checkpoint pause.
func (s *AgentWorkflowService) executeRun(
	ctx context.Context, tenantID uint64, actorID, runID string,
) error {
	run, err := s.repo.GetRun(ctx, tenantID, runID)
	if err != nil {
		return err
	}
	if types.WorkflowRunTerminal(run.Status) {
		return nil
	}
	def, err := s.repo.GetDefinition(ctx, tenantID, run.WorkflowID)
	if err != nil {
		return s.failRun(ctx, run, fmt.Sprintf("load workflow definition: %v", err))
	}

	timeout := s.runTimeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	execCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	s.cancelMu.Lock()
	s.activeCancels[runID] = cancel
	s.cancelMu.Unlock()
	defer func() {
		s.cancelMu.Lock()
		delete(s.activeCancels, runID)
		s.cancelMu.Unlock()
	}()

	now := time.Now()
	if run.StartedAt == nil {
		run.StartedAt = &now
	}
	run.Status = types.WorkflowRunRunning
	if err := s.repo.UpdateRun(execCtx, run); err != nil {
		return err
	}
	s.hub.Publish(types.WorkflowRunEvent{
		Type:   "run_started",
		RunID:  run.ID,
		Status: types.WorkflowRunRunning,
	})

	state := newWorkflowRuntimeState(map[string]any(run.Input), map[string]any(run.Variables))
	nodeByID := make(map[string]types.WorkflowNode, len(def.Graph.Nodes))
	inEdges := make(map[string][]types.WorkflowEdge, len(def.Graph.Nodes))
	outEdges := make(map[string][]types.WorkflowEdge, len(def.Graph.Nodes))
	edgeState := make(map[string]string, len(def.Graph.Edges))

	for _, n := range def.Graph.Nodes {
		nodeByID[n.ID] = n
	}
	for i, e := range def.Graph.Edges {
		edgeID := e.ID
		if edgeID == "" {
			edgeID = fmt.Sprintf("edge_%d_%s_%s", i, e.Source, e.Target)
			e.ID = edgeID
		}
		inEdges[e.Target] = append(inEdges[e.Target], e)
		outEdges[e.Source] = append(outEdges[e.Source], e)
		edgeState[edgeID] = "pending"
	}

	nodeStatus := make(map[string]string, len(def.Graph.Nodes))
	for _, n := range def.Graph.Nodes {
		nodeStatus[n.ID] = types.WorkflowNodeStatusPending
	}

	// Restore prior node executions for checkpoint resume (e.g. after human_approval).
	for _, prev := range run.Nodes {
		nodeStatus[prev.NodeID] = prev.Status
		if prev.Status == types.WorkflowNodeStatusCompleted {
			state.SetNodeOutput(prev.NodeID, map[string]any(prev.Output))
			node := nodeByID[prev.NodeID]
			if node.Type == types.WorkflowNodeHumanApproval && prev.ApprovalStatus == types.WorkflowApprovalRejected {
				hasRejectEdge := false
				for _, e := range outEdges[node.ID] {
					if e.SourceHandle == "rejected" {
						hasRejectEdge = true
					}
				}
				if !hasRejectEdge {
					reason := "人工审批已驳回"
					if strings.TrimSpace(prev.ApprovalComment) != "" {
						reason = fmt.Sprintf("人工审批已驳回：%s", prev.ApprovalComment)
					}
					return s.failRun(execCtx, run, reason)
				}
			}
			applyNodeOutgoingEdges(node, prev.ApprovalStatus, map[string]any(prev.Output), outEdges[node.ID], edgeState)
		} else if prev.Status == types.WorkflowNodeStatusSkipped {
			for _, e := range outEdges[prev.NodeID] {
				edgeState[e.ID] = "skipped"
			}
		}
	}

	ec := &workflowExecContext{
		TenantID: tenantID,
		ActorID:  actorID,
		RunID:    run.ID,
		Trigger:  run.TriggerType,
		State:    state,
	}

	var lastCompletedNodeID string
	for _, prev := range run.Nodes {
		if prev.Status == types.WorkflowNodeStatusCompleted {
			lastCompletedNodeID = prev.NodeID
		}
	}

	for {
		if execCtx.Err() != nil {
			return s.handleCancellationOrTimeout(run, execCtx.Err())
		}
		if latest, err := s.repo.GetRun(execCtx, tenantID, run.ID); err == nil && latest.Status == types.WorkflowRunCancelled {
			return nil
		}

		// Step 1: Propagate skipped branches deterministically to convergence.
		for {
			progressed := false
			for _, n := range def.Graph.Nodes {
				if nodeStatus[n.ID] != types.WorkflowNodeStatusPending {
					continue
				}
				inc := inEdges[n.ID]
				if len(inc) == 0 {
					continue
				}
				allResolved := true
				anyActive := false
				for _, e := range inc {
					st := edgeState[e.ID]
					if st == "pending" {
						allResolved = false
						break
					}
					if st == "active" {
						anyActive = true
					}
				}
				if allResolved && !anyActive {
					nodeStatus[n.ID] = types.WorkflowNodeStatusSkipped
					nowSkip := time.Now()
					_ = s.repo.UpsertNodeExecution(execCtx, &types.WorkflowNodeExecution{
						RunID:       run.ID,
						TenantID:    tenantID,
						NodeID:      n.ID,
						NodeType:    n.Type,
						NodeLabel:   n.Label,
						Status:      types.WorkflowNodeStatusSkipped,
						StartedAt:   &nowSkip,
						CompletedAt: &nowSkip,
					})
					s.hub.Publish(types.WorkflowRunEvent{
						Type:      "node_skipped",
						RunID:     run.ID,
						NodeID:    n.ID,
						NodeType:  n.Type,
						NodeLabel: n.Label,
						NodeState: types.WorkflowNodeStatusSkipped,
					})
					for _, e := range outEdges[n.ID] {
						edgeState[e.ID] = "skipped"
					}
					progressed = true
				}
			}
			if !progressed {
				break
			}
		}

		// Step 2: Gather ready wave nodes.
		var ready []types.WorkflowNode
		for _, n := range def.Graph.Nodes {
			if nodeStatus[n.ID] != types.WorkflowNodeStatusPending {
				continue
			}
			inc := inEdges[n.ID]
			if len(inc) == 0 {
				ready = append(ready, n)
				continue
			}
			allResolved := true
			anyActive := false
			for _, e := range inc {
				st := edgeState[e.ID]
				if st == "pending" {
					allResolved = false
					break
				}
				if st == "active" {
					anyActive = true
				}
			}
			if allResolved && anyActive {
				ready = append(ready, n)
			}
		}

		if len(ready) == 0 {
			// Check whether any node is waiting for human approval.
			waitingApproval := false
			for _, st := range nodeStatus {
				if st == types.WorkflowNodeStatusWaitingApproval {
					waitingApproval = true
					break
				}
			}
			if waitingApproval {
				run.Status = types.WorkflowRunWaitingApproval
				run.Variables = state.SnapshotVars()
				if err := s.repo.UpdateRun(execCtx, run); err != nil {
					return err
				}
				s.hub.Publish(types.WorkflowRunEvent{
					Type:   "run_waiting_approval",
					RunID:  run.ID,
					Status: types.WorkflowRunWaitingApproval,
				})
				return nil
			}
			break
		}

		sort.Slice(ready, func(i, j int) bool { return ready[i].ID < ready[j].ID })

		// Step 3: Execute ready wave concurrently (capped at DefaultWorkflowWaveLimit).
		type nodeOutcome struct {
			node       types.WorkflowNode
			out        map[string]any
			waitErr    *errWorkflowWaitingApproval
			err        error
			durationMs int64
		}
		results := make([]nodeOutcome, len(ready))
		sem := make(chan struct{}, types.DefaultWorkflowWaveLimit)
		var wg sync.WaitGroup

		for idx, node := range ready {
			wg.Add(1)
			go func(i int, n types.WorkflowNode) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				started := time.Now()
				_ = s.repo.UpsertNodeExecution(execCtx, &types.WorkflowNodeExecution{
					RunID:     run.ID,
					TenantID:  tenantID,
					NodeID:    n.ID,
					NodeType:  n.Type,
					NodeLabel: n.Label,
					Status:    types.WorkflowNodeStatusRunning,
					StartedAt: &started,
				})
				s.hub.Publish(types.WorkflowRunEvent{
					Type:      "node_started",
					RunID:     run.ID,
					NodeID:    n.ID,
					NodeType:  n.Type,
					NodeLabel: n.Label,
					NodeState: types.WorkflowNodeStatusRunning,
				})

				nodeIn, nodeOut, execErr := s.executeNode(execCtx, ec, n)
				finished := time.Now()
				dur := finished.Sub(started).Milliseconds()

				var waitErr *errWorkflowWaitingApproval
				if errors.As(execErr, &waitErr) {
					_ = s.repo.UpsertNodeExecution(execCtx, &types.WorkflowNodeExecution{
						RunID:          run.ID,
						TenantID:       tenantID,
						NodeID:         n.ID,
						NodeType:       n.Type,
						NodeLabel:      n.Label,
						Status:         types.WorkflowNodeStatusWaitingApproval,
						ApprovalStatus: types.WorkflowApprovalPending,
						Input:          types.WorkflowJSON(nodeIn),
						StartedAt:      &started,
						DurationMs:     dur,
					})
					s.hub.Publish(types.WorkflowRunEvent{
						Type:      "node_waiting_approval",
						RunID:     run.ID,
						NodeID:    n.ID,
						NodeType:  n.Type,
						NodeLabel: n.Label,
						NodeState: types.WorkflowNodeStatusWaitingApproval,
						Output:    waitErr.Payload,
					})
					results[i] = nodeOutcome{node: n, waitErr: waitErr, durationMs: dur}
					return
				}

				if execErr != nil {
					_ = s.repo.UpsertNodeExecution(execCtx, &types.WorkflowNodeExecution{
						RunID:        run.ID,
						TenantID:     tenantID,
						NodeID:       n.ID,
						NodeType:     n.Type,
						NodeLabel:    n.Label,
						Status:       types.WorkflowNodeStatusFailed,
						Input:        types.WorkflowJSON(nodeIn),
						ErrorMessage: execErr.Error(),
						StartedAt:    &started,
						CompletedAt:  &finished,
						DurationMs:   dur,
					})
					s.hub.Publish(types.WorkflowRunEvent{
						Type:      "node_failed",
						RunID:     run.ID,
						NodeID:    n.ID,
						NodeType:  n.Type,
						NodeLabel: n.Label,
						NodeState: types.WorkflowNodeStatusFailed,
						Duration:  dur,
						Error:     execErr.Error(),
					})
					results[i] = nodeOutcome{node: n, err: execErr, durationMs: dur}
					return
				}

				state.SetNodeOutput(n.ID, nodeOut)
				_ = s.repo.UpsertNodeExecution(execCtx, &types.WorkflowNodeExecution{
					RunID:       run.ID,
					TenantID:    tenantID,
					NodeID:      n.ID,
					NodeType:    n.Type,
					NodeLabel:   n.Label,
					Status:      types.WorkflowNodeStatusCompleted,
					Input:       types.WorkflowJSON(nodeIn),
					Output:      types.WorkflowJSON(nodeOut),
					StartedAt:   &started,
					CompletedAt: &finished,
					DurationMs:  dur,
				})
				s.hub.Publish(types.WorkflowRunEvent{
					Type:      "node_completed",
					RunID:     run.ID,
					NodeID:    n.ID,
					NodeType:  n.Type,
					NodeLabel: n.Label,
					NodeState: types.WorkflowNodeStatusCompleted,
					Duration:  dur,
					Output:    nodeOut,
				})
				results[i] = nodeOutcome{node: n, out: nodeOut, durationMs: dur}
			}(idx, node)
		}
		wg.Wait()

		var firstErr error
		var firstErrNode string
		for _, res := range results {
			if res.waitErr != nil {
				nodeStatus[res.node.ID] = types.WorkflowNodeStatusWaitingApproval
				continue
			}
			if res.err != nil {
				nodeStatus[res.node.ID] = types.WorkflowNodeStatusFailed
				if firstErr == nil {
					firstErr = res.err
					firstErrNode = res.node.ID
				}
				continue
			}
			nodeStatus[res.node.ID] = types.WorkflowNodeStatusCompleted
			lastCompletedNodeID = res.node.ID
			applyNodeOutgoingEdges(res.node, "", res.out, outEdges[res.node.ID], edgeState)
		}

		if firstErr != nil {
			run.Variables = state.SnapshotVars()
			return s.failRun(execCtx, run, fmt.Sprintf("node %s failed: %v", firstErrNode, firstErr))
		}
	}

	// Collect final output from completed output nodes (or fallback to last completed node).
	finalOutput := types.WorkflowJSON{}
	for _, n := range def.Graph.Nodes {
		if n.Type == types.WorkflowNodeOutput && nodeStatus[n.ID] == types.WorkflowNodeStatusCompleted {
			if out, ok := state.ResolvePath(n.ID); ok {
				if m, okMap := out.(map[string]any); okMap {
					for k, v := range m {
						finalOutput[k] = v
					}
				}
			}
		}
	}
	if len(finalOutput) == 0 && lastCompletedNodeID != "" {
		if out, ok := state.ResolvePath(lastCompletedNodeID); ok {
			if m, okMap := out.(map[string]any); okMap {
				for k, v := range m {
					finalOutput[k] = v
				}
			}
		}
	}

	doneAt := time.Now()
	run.Status = types.WorkflowRunCompleted
	run.Output = finalOutput
	run.Variables = state.SnapshotVars()
	run.CompletedAt = &doneAt
	if err := s.repo.UpdateRun(execCtx, run); err != nil {
		return err
	}
	s.hub.Publish(types.WorkflowRunEvent{
		Type:   "run_completed",
		RunID:  run.ID,
		Status: types.WorkflowRunCompleted,
		Output: map[string]any(finalOutput),
	})
	return nil
}

func applyNodeOutgoingEdges(
	node types.WorkflowNode,
	approvalStatus string,
	out map[string]any,
	edges []types.WorkflowEdge,
	edgeState map[string]string,
) {
	switch node.Type {
	case types.WorkflowNodeCondition:
		matchedHandle, _ := out["matched_handle"].(string)
		for _, e := range edges {
			if e.SourceHandle == "" || e.SourceHandle == "default" || e.SourceHandle == matchedHandle {
				if e.SourceHandle == "" && matchedHandle == "false" {
					edgeState[e.ID] = "skipped"
				} else if e.SourceHandle == "default" && matchedHandle != "default" {
					edgeState[e.ID] = "skipped"
				} else {
					edgeState[e.ID] = "active"
				}
			} else {
				edgeState[e.ID] = "skipped"
			}
		}
	case types.WorkflowNodeHumanApproval:
		for _, e := range edges {
			if approvalStatus == types.WorkflowApprovalRejected {
				if e.SourceHandle == "rejected" {
					edgeState[e.ID] = "active"
				} else {
					edgeState[e.ID] = "skipped"
				}
			} else {
				if e.SourceHandle == "rejected" {
					edgeState[e.ID] = "skipped"
				} else {
					edgeState[e.ID] = "active"
				}
			}
		}
	default:
		for _, e := range edges {
			edgeState[e.ID] = "active"
		}
	}
}

func (s *AgentWorkflowService) failRun(ctx context.Context, run *types.WorkflowRun, msg string) error {
	now := time.Now()
	run.Status = types.WorkflowRunFailed
	run.ErrorMessage = msg
	run.CompletedAt = &now
	_ = s.repo.UpdateRun(ctx, run)
	s.hub.Publish(types.WorkflowRunEvent{
		Type:   "run_failed",
		RunID:  run.ID,
		Status: types.WorkflowRunFailed,
		Error:  msg,
	})
	return nil
}

func (s *AgentWorkflowService) handleCancellationOrTimeout(run *types.WorkflowRun, ctxErr error) error {
	now := time.Now()
	if errors.Is(ctxErr, context.DeadlineExceeded) {
		run.Status = types.WorkflowRunFailed
		run.ErrorMessage = "workflow run timed out"
	} else {
		run.Status = types.WorkflowRunCancelled
		run.ErrorMessage = "workflow run cancelled"
	}
	run.CompletedAt = &now
	_ = s.repo.UpdateRun(context.Background(), run)
	s.hub.Publish(types.WorkflowRunEvent{
		Type:   "run_" + run.Status,
		RunID:  run.ID,
		Status: run.Status,
		Error:  run.ErrorMessage,
	})
	return nil
}

func (s *AgentWorkflowService) recordAudit(
	ctx context.Context, tenantID uint64, actorID string, action types.AuditAction, targetID string, details map[string]any,
) {
	if s.auditService == nil {
		return
	}
	var raw types.JSON
	if len(details) > 0 {
		if b, err := json.Marshal(details); err == nil {
			raw = types.JSON(b)
		}
	}
	_ = s.auditService.Log(ctx, &types.AuditLog{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      action,
		TargetType:  "agent_workflow",
		TargetID:    targetID,
		Outcome:     types.AuditOutcomeSuccess,
		Details:     raw,
	})
}

func ensureTenantUserContext(ctx context.Context, tenantID uint64, userID string) context.Context {
	if cur, ok := types.TenantIDFromContext(ctx); !ok || cur == 0 {
		ctx = context.WithValue(ctx, types.TenantIDContextKey, tenantID)
	}
	if userID != "" {
		if cur, ok := types.UserIDFromContext(ctx); !ok || cur == "" {
			ctx = context.WithValue(ctx, types.UserIDContextKey, userID)
		}
	}
	return ctx
}

func generateWebhookSecret() string {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return strings.ReplaceAll(uuid.NewString(), "-", "")
	}
	return "wfsec_" + hex.EncodeToString(buf)
}
