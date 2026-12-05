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
	auditWorkflowCreated   types.AuditAction = "workflow.created"
	auditWorkflowUpdated   types.AuditAction = "workflow.updated"
	auditWorkflowDeleted   types.AuditAction = "workflow.deleted"
	auditWorkflowPublish   types.AuditAction = "workflow.published"
	auditWorkflowRunStart  types.AuditAction = "workflow.run_started"
	auditWorkflowCancelled types.AuditAction = "workflow.run_cancelled"
	auditWorkflowApproved  types.AuditAction = "workflow.node_approved"
	auditWorkflowRejected  types.AuditAction = "workflow.node_rejected"
)

// ErrWorkflowValidationFailed is returned when a DAG fails static validation.
var ErrWorkflowValidationFailed = errors.New("workflow DAG validation failed")

// ErrWorkflowWebhookUnauthorized is returned when a webhook secret is invalid.
var ErrWorkflowWebhookUnauthorized = errors.New("invalid workflow webhook secret")

// ErrWorkflowForbidden is returned when the caller lacks ownership, role, or approver eligibility.
var ErrWorkflowForbidden = errors.New("forbidden: insufficient workflow permissions")

// ErrWorkflowOwnerUnavailable is returned when the execution principal is inactive or no longer a workspace member.
var ErrWorkflowOwnerUnavailable = errors.New("workflow execution principal is inactive or no longer a workspace member")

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

	hub             *workflowEventHub
	cancelMu        sync.Mutex
	activeCancels   map[string]context.CancelFunc
	runTimeout      time.Duration
	toolSyncTimeout time.Duration

	// GAP-1: 预算守卫——LLM/子Agent 节点执行前评估配额。nil = 不检查（向后兼容）。
	budgetService *BudgetQuotaService
	// GAP-2: S4 prompt 版本——子 Agent 节点使用版本化 prompt。nil = 使用 Config.SystemPrompt。
	promptVersionSvc *AgentPromptVersionService
	// GAP-3: 租户服务——检查部门停用状态。nil = 不检查。
	tenantService interfaces.TenantService
	// P0-4/P0-6/P1-4: 在职成员实时核验、阶段 1c 安全策略设置、IM 审批卡片分发器。
	userService    interfaces.UserService
	memberService  interfaces.TenantMemberService
	systemSettings interfaces.SystemSettingService
	imDispatcher   IMApprovalCardDispatcher
	releaseGate    WorkflowReleaseGate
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
		toolSyncTimeout:    30 * time.Second,
	}
}

// SetCodeRunner injects an isolated sandbox code executor (named narrow interface).
func (s *AgentWorkflowService) SetCodeRunner(r WorkflowCodeRunner) {
	s.codeRunner = r
}

// SetBudgetService attaches FinOps budget guard for workflow LLM/sub_agent nodes (GAP-1).
func (s *AgentWorkflowService) SetBudgetService(b *BudgetQuotaService) {
	if s != nil {
		s.budgetService = b
	}
}

// SetPromptVersionService attaches S4 prompt version resolution for sub_agent nodes (GAP-2).
func (s *AgentWorkflowService) SetPromptVersionService(pvs *AgentPromptVersionService) {
	if s != nil {
		s.promptVersionSvc = pvs
	}
}

// SetTenantService attaches tenant lookup for department-disable checks (GAP-3).
func (s *AgentWorkflowService) SetTenantService(ts interfaces.TenantService) {
	if s != nil {
		s.tenantService = ts
	}
}

// SetReleaseGate attaches the AgentOps pre-publish evaluation gate (任务200/A107).
func (s *AgentWorkflowService) SetReleaseGate(gate WorkflowReleaseGate) {
	if s != nil {
		s.releaseGate = gate
	}
}

// PreviewReleaseGate returns the current release-gate readiness verdict for a workflow definition.
func (s *AgentWorkflowService) PreviewReleaseGate(
	ctx context.Context, tenantID uint64, workflowID string,
) (*ReleaseGateVerdict, error) {
	def, err := s.repo.GetDefinition(ctx, tenantID, workflowID)
	if err != nil {
		return nil, err
	}
	if s.releaseGate == nil {
		return &ReleaseGateVerdict{
			GateEnabled:   false,
			Mode:          ReleaseGateModeOff,
			Passed:        true,
			TargetKind:    ReleaseGateTargetWorkflow,
			TargetID:      def.ID,
			TargetVersion: def.Version,
		}, nil
	}
	return s.releaseGate.PreviewWorkflowGate(ctx, tenantID, def.ID, def.Version)
}

// SetIdentityValidators attaches user and membership lookups so async/cron/webhook runs verify active staff status.
func (s *AgentWorkflowService) SetIdentityValidators(
	users interfaces.UserService, members interfaces.TenantMemberService,
) {
	if s != nil {
		s.userService = users
		s.memberService = members
	}
}

// SetSystemSettingService attaches enterprise guardrail setting lookups (Phase 1c input/output guards).
func (s *AgentWorkflowService) SetSystemSettingService(ss interfaces.SystemSettingService) {
	if s != nil {
		s.systemSettings = ss
	}
}

// SetIMApprovalDispatcher attaches interactive IM approval card delivery for waiting human_approval nodes.
func (s *AgentWorkflowService) SetIMApprovalDispatcher(d IMApprovalCardDispatcher) {
	if s != nil {
		s.imDispatcher = d
	}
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
// P0-1: Only workflow owner or Admin/Owner can edit; editing a published workflow resets it to draft.
func (s *AgentWorkflowService) Update(
	ctx context.Context, tenantID uint64, actorID, id string, in WorkflowUpdateInput,
) (*types.WorkflowDefinition, *types.WorkflowValidationResult, error) {
	existing, err := s.repo.GetDefinition(ctx, tenantID, id)
	if err != nil {
		return nil, nil, err
	}
	if !s.isWorkflowOwnerOrAdmin(ctx, tenantID, actorID, existing.CreatedBy) {
		return nil, nil, ErrWorkflowForbidden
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
	wasPublished := existing.IsPublished
	existing.Name = name
	existing.Description = strings.TrimSpace(in.Description)
	existing.Graph = in.Graph
	existing.TriggerType = triggerType
	existing.TriggerConfig = triggerCfg
	existing.Version++
	if existing.IsPublished {
		existing.IsPublished = false
		existing.PublishedBy = ""
	}
	if err := s.repo.UpdateDefinition(ctx, existing); err != nil {
		return nil, nil, err
	}
	s.recordAudit(ctx, tenantID, actorID, auditWorkflowUpdated, existing.ID, map[string]any{
		"version": existing.Version, "trigger_type": existing.TriggerType, "unpublished_on_edit": wasPublished,
	})
	return existing, &val, nil
}

// Delete soft-deletes a workflow definition in tenantID (owner or Admin/Owner).
func (s *AgentWorkflowService) Delete(ctx context.Context, tenantID uint64, actorID, id string) error {
	existing, err := s.repo.GetDefinition(ctx, tenantID, id)
	if err != nil {
		return err
	}
	if !s.isWorkflowOwnerOrAdmin(ctx, tenantID, actorID, existing.CreatedBy) {
		return ErrWorkflowForbidden
	}
	if err := s.repo.SoftDeleteDefinition(ctx, tenantID, id); err != nil {
		return err
	}
	s.recordAudit(ctx, tenantID, actorID, auditWorkflowDeleted, id, nil)
	return nil
}

// Publish toggles publication status, records published_by, and generates/rotates webhook secret when needed.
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
		if secErr := validatePublishLethalTrifecta(def.Graph); secErr != nil {
			return nil, fmt.Errorf("%w: %s", ErrWorkflowValidationFailed, secErr.Error())
		}
		if s.releaseGate != nil {
			if gErr := s.releaseGate.EnforceWorkflowRelease(ctx, tenantID, actorID, def.ID, def.Version); gErr != nil {
				return nil, gErr
			}
		}
	}
	var newSecretPtr *string
	var exposedSecret string
	if (published && def.TriggerType == types.WorkflowTriggerWebhook && def.WebhookSecret == "") || rotateSecret {
		sec := generateWebhookSecret()
		newSecretPtr = &sec
		exposedSecret = sec
	}
	if err := s.repo.SetPublished(ctx, tenantID, id, published, actorID, newSecretPtr); err != nil {
		return nil, err
	}
	updated, err := s.repo.GetDefinition(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, tenantID, actorID, auditWorkflowPublish, id, map[string]any{
		"is_published": published, "published_by": updated.PublishedBy, "rotated_secret": rotateSecret,
	})
	return &WorkflowPublishResult{Workflow: updated, WebhookSecret: exposedSecret}, nil
}

// StartRun creates a run record (freezing GraphSnapshot) and executes synchronously or asynchronously.
func (s *AgentWorkflowService) StartRun(
	ctx context.Context,
	tenantID uint64,
	actorID, workflowID, triggerType string,
	inputs map[string]any,
	syncMode bool,
) (*types.WorkflowRun, error) {
	if err := s.checkDepartmentEnabled(ctx, tenantID); err != nil {
		return nil, err
	}
	runCtx, err := s.validateAndHydrateActorContext(ctx, tenantID, actorID)
	if err != nil {
		if triggerType == types.WorkflowTriggerScheduled || triggerType == types.WorkflowTriggerWebhook {
			_ = s.repo.SetPublished(ctx, tenantID, workflowID, false, "", nil)
		}
		return nil, err
	}
	// P0-4: Unattended scheduled/webhook runs require the publisher to still hold Admin/Owner role (guards against role demotion).
	if (triggerType == types.WorkflowTriggerScheduled || triggerType == types.WorkflowTriggerWebhook) && s.memberService != nil {
		if _, role, hasRole := s.resolveCallerIdentity(runCtx, tenantID); hasRole && !s.isAdminRole(runCtx, role) {
			_ = s.repo.SetPublished(ctx, tenantID, workflowID, false, "", nil)
			return nil, ErrWorkflowOwnerUnavailable
		}
	}
	def, err := s.repo.GetDefinition(runCtx, tenantID, workflowID)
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
	sessID, _ := types.SessionIDFromContext(ctx)
	reqID, _ := types.RequestIDFromContext(ctx)
	if len(sessID) > 64 {
		sessID = sessID[:64]
	}
	if len(reqID) > 64 {
		reqID = reqID[:64]
	}
	run := &types.WorkflowRun{
		ID:              uuid.NewString(),
		WorkflowID:      def.ID,
		WorkflowVersion: def.Version,
		GraphSnapshot:   def.Graph,
		TenantID:        tenantID,
		SessionID:       sessID,
		RequestID:       reqID,
		TriggerType:     triggerType,
		Status:          types.WorkflowRunPending,
		Input:           types.WorkflowJSON(inputs),
		Output:          types.WorkflowJSON{},
		Variables:       types.WorkflowJSON{},
		CreatedBy:       actorID,
	}
	if err := s.repo.CreateRun(runCtx, run); err != nil {
		return nil, err
	}
	s.recordAudit(runCtx, tenantID, actorID, auditWorkflowRunStart, run.ID, map[string]any{
		"workflow_id": def.ID, "workflow_version": def.Version, "trigger_type": triggerType, "sync": syncMode,
	})

	if syncMode {
		if err := s.executeRun(runCtx, tenantID, actorID, run.ID); err != nil {
			return nil, err
		}
		return s.repo.GetRun(runCtx, tenantID, run.ID)
	}

	s.dispatchAsyncRun(runCtx, tenantID, actorID, def.ID, run.ID)
	return run, nil
}

// TriggerWebhook validates a published webhook workflow's secret and starts a run under PublishedBy identity.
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
	if err := s.checkDepartmentEnabled(ctx, def.TenantID); err != nil {
		return nil, repository.ErrWorkflowNotFound
	}
	publisherID := def.EffectivePublisher()
	return s.StartRun(ctx, def.TenantID, publisherID, def.ID, types.WorkflowTriggerWebhook, inputs, syncMode)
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

// GetRun returns run details with node execution history scoped to tenantID and caller visibility (P0-2).
func (s *AgentWorkflowService) GetRun(
	ctx context.Context, tenantID uint64, runID string,
) (*types.WorkflowRun, error) {
	run, err := s.repo.GetRun(ctx, tenantID, runID)
	if err != nil {
		return nil, err
	}
	if !s.canCallerViewRun(ctx, tenantID, run) {
		return nil, ErrWorkflowForbidden
	}
	return run, nil
}

// ListRuns returns paginated runs for a workflow in tenantID; non-Admin callers see only their own runs (P0-2).
func (s *AgentWorkflowService) ListRuns(
	ctx context.Context, tenantID uint64, workflowID string, page, pageSize int,
) ([]types.WorkflowRun, int64, error) {
	def, err := s.repo.GetDefinition(ctx, tenantID, workflowID)
	if err != nil {
		return nil, 0, err
	}
	callerID, role, hasRole := s.resolveCallerIdentity(ctx, tenantID)
	if s.isAdminRole(ctx, role) || (!hasRole && s.memberService == nil) {
		return s.repo.ListRuns(ctx, tenantID, workflowID, page, pageSize)
	}
	_ = def
	if callerID == "" {
		return []types.WorkflowRun{}, 0, nil
	}
	return s.repo.ListRunsFiltered(ctx, tenantID, workflowID, callerID, page, pageSize)
}

// CancelRun cancels a pending, running, or waiting_approval run (initiator, workflow owner, or Admin) and logs audit.
func (s *AgentWorkflowService) CancelRun(ctx context.Context, tenantID uint64, runID string) error {
	run, err := s.repo.GetRun(ctx, tenantID, runID)
	if err != nil {
		return err
	}
	if !s.canCallerViewRun(ctx, tenantID, run) {
		return ErrWorkflowForbidden
	}
	if err := s.repo.CancelRun(ctx, tenantID, runID, "cancelled by user"); err != nil {
		return err
	}
	s.cancelMu.Lock()
	if cancelFn, ok := s.activeCancels[runID]; ok {
		cancelFn()
	}
	s.cancelMu.Unlock()

	actorID, _, _ := s.resolveCallerIdentity(ctx, tenantID)
	s.recordAudit(ctx, tenantID, actorID, auditWorkflowCancelled, runID, map[string]any{
		"workflow_id": run.WorkflowID,
	})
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
	if err := s.checkDepartmentEnabled(ctx, tenantID); err != nil {
		return nil, err
	}
	run, err := s.repo.GetRun(ctx, tenantID, runID)
	if err != nil {
		return nil, err
	}
	graph := run.GraphSnapshot
	if len(graph.Nodes) == 0 {
		if def, defErr := s.repo.GetDefinition(ctx, tenantID, run.WorkflowID); defErr == nil && def != nil {
			graph = def.Graph
		}
	}
	if err := s.authorizeNodeApprover(ctx, tenantID, actorID, run, graph, nodeID); err != nil {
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
		"node_id": nodeID, "decision": decision, "comment": comment, "run_initiator": run.CreatedBy,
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

	// P0-3: Resume downstream DAG execution strictly under the original initiator's identity (run.CreatedBy),
	// never escalating to the approver's identity!
	resumeActorID := run.CreatedBy
	if resumeActorID == "" {
		resumeActorID = actorID
	}

	if syncMode {
		// Use a clean context derived from ctx deadline/values without carrying approver's Caller/UserID!
		cleanCtx := stripCallerIdentityForResume(ctx, tenantID, resumeActorID)
		if err := s.executeRun(cleanCtx, tenantID, resumeActorID, runID); err != nil {
			return nil, err
		}
		return s.repo.GetRun(ctx, tenantID, runID)
	}

	s.dispatchAsyncRun(stripCallerIdentityForResume(ctx, tenantID, resumeActorID), tenantID, resumeActorID, run.WorkflowID, runID)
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
		tenantID = types.CallerFromContext(ctx).TenantID
	}
	if tenantID == 0 {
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
// P1-5: Enforces Contributor+ role and bounds inline chat wait to toolSyncTimeout (default 30s).
func (s *AgentWorkflowService) RunWorkflowForTool(
	ctx context.Context, workflowID string, inputs map[string]any,
) (*tools.AgentWorkflowRunSummary, error) {
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok || tenantID == 0 {
		tenantID = types.CallerFromContext(ctx).TenantID
	}
	if tenantID == 0 {
		return nil, errors.New("tenant context is required")
	}
	actorID, role, hasRole := s.resolveCallerIdentity(ctx, tenantID)
	if hasRole && !role.HasPermission(types.TenantRoleContributor) {
		return nil, ErrWorkflowForbidden
	}
	def, err := s.repo.GetDefinition(ctx, tenantID, workflowID)
	if err != nil {
		return nil, err
	}
	if !def.IsPublished {
		return nil, errors.New("only published workflows can be invoked by the assistant")
	}

	waitLimit := s.toolSyncTimeout
	if waitLimit <= 0 {
		waitLimit = 30 * time.Second
	}
	chSub, unsub := s.hub.Subscribe("")
	_ = chSub
	unsub()

	run, err := s.StartRun(ctx, tenantID, actorID, def.ID, types.WorkflowTriggerAgentTool, inputs, false)
	if err != nil {
		return nil, err
	}
	events, cancelSub := s.hub.Subscribe(run.ID)
	defer cancelSub()

	// Check immediately in case fast workflow already finished before subscription.
	if latest, getErr := s.repo.GetRun(ctx, tenantID, run.ID); getErr == nil && latest != nil {
		if types.WorkflowRunTerminal(latest.Status) || latest.Status == types.WorkflowRunWaitingApproval {
			return &tools.AgentWorkflowRunSummary{
				RunID:        latest.ID,
				WorkflowID:   latest.WorkflowID,
				WorkflowName: def.Name,
				Status:       latest.Status,
				Output:       map[string]any(latest.Output),
				ErrorMessage: latest.ErrorMessage,
			}, nil
		}
	}

	timer := time.NewTimer(waitLimit)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			latest, _ := s.repo.GetRun(ctx, tenantID, run.ID)
			st := types.WorkflowRunRunning
			if latest != nil {
				st = latest.Status
			}
			return &tools.AgentWorkflowRunSummary{
				RunID:        run.ID,
				WorkflowID:   def.ID,
				WorkflowName: def.Name,
				Status:       st,
				Output: map[string]any{
					"message": "workflow is continuing asynchronously; query run_id for final output",
				},
			}, nil
		case evt, open := <-events:
			if !open || evt.Type == "run_completed" || evt.Type == "run_failed" ||
				evt.Type == "run_cancelled" || evt.Type == "run_waiting_approval" {
				latest, getErr := s.repo.GetRun(ctx, tenantID, run.ID)
				if getErr != nil || latest == nil {
					return &tools.AgentWorkflowRunSummary{
						RunID:        run.ID,
						WorkflowID:   def.ID,
						WorkflowName: def.Name,
						Status:       evt.Status,
						ErrorMessage: evt.Error,
					}, nil
				}
				return &tools.AgentWorkflowRunSummary{
					RunID:        latest.ID,
					WorkflowID:   latest.WorkflowID,
					WorkflowName: def.Name,
					Status:       latest.Status,
					Output:       map[string]any(latest.Output),
					ErrorMessage: latest.ErrorMessage,
				}, nil
			}
		}
	}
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
	if actorID == "" {
		actorID = run.CreatedBy
	}
	if err := s.checkDepartmentEnabled(ctx, tenantID); err != nil {
		return s.failRun(ctx, run, err.Error())
	}
	hydratedCtx, actorErr := s.validateAndHydrateActorContext(ctx, tenantID, actorID)
	if actorErr != nil {
		if run.TriggerType == types.WorkflowTriggerScheduled || run.TriggerType == types.WorkflowTriggerWebhook {
			_ = s.repo.SetPublished(ctx, tenantID, run.WorkflowID, false, "", nil)
		}
		return s.failRun(ctx, run, actorErr.Error())
	}
	ctx = hydratedCtx
	// Always stamp the run's authoritative SessionID / RequestID onto execution context
	// so approval resumes never overwrite the original trace correlation with approver HTTP request IDs.
	if run.SessionID != "" {
		ctx = context.WithValue(ctx, types.SessionIDContextKey, run.SessionID)
	}
	if run.RequestID != "" {
		ctx = context.WithValue(ctx, types.RequestIDContextKey, run.RequestID)
	}

	def, defErr := s.repo.GetDefinition(ctx, tenantID, run.WorkflowID)
	// P1-1: Prefer immutable GraphSnapshot frozen at StartRun; fallback to def.Graph only for pre-000186 runs.
	activeGraph := run.GraphSnapshot
	if len(activeGraph.Nodes) == 0 {
		if defErr != nil {
			return s.failRun(ctx, run, fmt.Sprintf("load workflow definition: %v", defErr))
		}
		activeGraph = def.Graph
	}
	wfName := run.WorkflowID
	if def != nil && def.Name != "" {
		wfName = def.Name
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
	nodeByID := make(map[string]types.WorkflowNode, len(activeGraph.Nodes))
	inEdges := make(map[string][]types.WorkflowEdge, len(activeGraph.Nodes))
	outEdges := make(map[string][]types.WorkflowEdge, len(activeGraph.Nodes))
	edgeState := make(map[string]string, len(activeGraph.Edges))

	for _, n := range activeGraph.Nodes {
		nodeByID[n.ID] = n
	}
	for i, e := range activeGraph.Edges {
		edgeID := e.ID
		if edgeID == "" {
			edgeID = fmt.Sprintf("edge_%d_%s_%s", i, e.Source, e.Target)
			e.ID = edgeID
		}
		inEdges[e.Target] = append(inEdges[e.Target], e)
		outEdges[e.Source] = append(outEdges[e.Source], e)
		edgeState[edgeID] = "pending"
	}

	nodeStatus := make(map[string]string, len(activeGraph.Nodes))
	for _, n := range activeGraph.Nodes {
		nodeStatus[n.ID] = types.WorkflowNodeStatusPending
	}

	// Restore prior node executions for checkpoint resume (human_approval or Asynq retry after worker crash).
	for _, prev := range run.Nodes {
		if _, exists := nodeByID[prev.NodeID]; !exists {
			continue
		}
		switch prev.Status {
		case types.WorkflowNodeStatusCompleted:
			nodeStatus[prev.NodeID] = types.WorkflowNodeStatusCompleted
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
		case types.WorkflowNodeStatusSkipped:
			nodeStatus[prev.NodeID] = types.WorkflowNodeStatusSkipped
			for _, e := range outEdges[prev.NodeID] {
				edgeState[e.ID] = "skipped"
			}
		case types.WorkflowNodeStatusWaitingApproval:
			nodeStatus[prev.NodeID] = types.WorkflowNodeStatusWaitingApproval
		case types.WorkflowNodeStatusRunning:
			// P1-2: Worker crashed mid-wave before node finished — reset to pending so retry re-executes it.
			nodeStatus[prev.NodeID] = types.WorkflowNodeStatusPending
		case types.WorkflowNodeStatusFailed:
			// P1-2: Previously failed node must fail the run rather than silently falling through to completed.
			reason := strings.TrimSpace(prev.ErrorMessage)
			if reason == "" {
				reason = fmt.Sprintf("node %s failed on previous attempt", prev.NodeID)
			}
			return s.failRun(execCtx, run, reason)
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
			for _, n := range activeGraph.Nodes {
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
		for _, n := range activeGraph.Nodes {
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
			// Check whether any node is waiting for human approval or stuck/failed.
			waitingApproval := false
			for nid, st := range nodeStatus {
				if st == types.WorkflowNodeStatusWaitingApproval {
					waitingApproval = true
				}
				if st == types.WorkflowNodeStatusFailed || st == types.WorkflowNodeStatusRunning {
					return s.failRun(execCtx, run, fmt.Sprintf("node %s ended in unexpected state %s", nid, st))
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
			// P1-2: Ensure no pending unexecuted nodes remain before declaring run completed.
			for nid, st := range nodeStatus {
				if st == types.WorkflowNodeStatusPending {
					return s.failRun(execCtx, run, fmt.Sprintf("workflow halted with unexecuted node %s", nid))
				}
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
					waitExec := &types.WorkflowNodeExecution{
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
					}
					_ = s.repo.UpsertNodeExecution(execCtx, waitExec)
					s.dispatchApprovalIMCard(execCtx, tenantID, wfName, run, waitExec, waitErr.Payload)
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
	for _, n := range activeGraph.Nodes {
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
	// Only stamp WithCaller when an explicit TenantRole exists on ctx; otherwise WithCaller.Normalize()
	// would synthesize TenantRoleViewer on unscoped unit-test contexts.
	if _, hasCaller := ctx.Value(types.CallerContextKey).(types.Caller); !hasCaller {
		if role, ok := ctx.Value(types.TenantRoleContextKey).(types.TenantRole); ok && role != "" {
			ctx = types.WithCaller(ctx, types.Caller{
				TenantID: tenantID,
				UserID:   userID,
				Role:     role,
			})
		}
	}
	return ctx
}

func stripCallerIdentityForResume(ctx context.Context, tenantID uint64, resumeUserID string) context.Context {
	base := context.Background()
	if reqID, ok := ctx.Value(types.RequestIDContextKey).(string); ok && reqID != "" {
		base = context.WithValue(base, types.RequestIDContextKey, reqID)
	}
	base = context.WithValue(base, types.TenantIDContextKey, tenantID)
	base = context.WithValue(base, types.UserIDContextKey, resumeUserID)
	return base
}

func (s *AgentWorkflowService) checkDepartmentEnabled(ctx context.Context, tenantID uint64) error {
	if s.tenantService == nil || tenantID == 0 {
		return nil
	}
	tenant, err := s.tenantService.GetTenantByID(ctx, tenantID)
	if err != nil {
		return nil
	}
	if tenant != nil && tenant.ParentID != nil && tenant.Status == types.DepartmentStatusDisabled {
		return errors.New("department workspace is disabled")
	}
	return nil
}

func (s *AgentWorkflowService) validateAndHydrateActorContext(
	ctx context.Context, tenantID uint64, actorID string,
) (context.Context, error) {
	ctx = ensureTenantUserContext(ctx, tenantID, actorID)
	if actorID == "" {
		return ctx, nil
	}
	var resolvedUser *types.User
	if s.userService != nil {
		u, err := s.userService.GetUserByID(ctx, actorID)
		if err != nil || u == nil || !u.IsActive {
			return ctx, ErrWorkflowOwnerUnavailable
		}
		resolvedUser = u
		ctx = context.WithValue(ctx, types.UserContextKey, u)
	}
	var role types.TenantRole
	if explicitCaller, ok := ctx.Value(types.CallerContextKey).(types.Caller); ok {
		role = explicitCaller.Role
	}
	if role == "" {
		role, _ = ctx.Value(types.TenantRoleContextKey).(types.TenantRole)
	}
	if s.memberService != nil && tenantID > 0 {
		if resolvedUser == nil || !resolvedUser.IsSystemAdmin {
			m, err := s.memberService.GetMembership(ctx, actorID, tenantID)
			if err != nil || m == nil || m.Status != types.TenantMemberStatusActive {
				return ctx, ErrWorkflowOwnerUnavailable
			}
			role = m.Role
		} else if role == "" {
			role = types.TenantRoleOwner
		}
	}
	if s.tenantService != nil && tenantID > 0 && ctx.Value(types.TenantInfoContextKey) == nil {
		if t, err := s.tenantService.GetTenantByID(ctx, tenantID); err == nil && t != nil {
			ctx = context.WithValue(ctx, types.TenantInfoContextKey, t)
		}
	}
	ctx = context.WithValue(ctx, types.TenantIDContextKey, tenantID)
	ctx = context.WithValue(ctx, types.UserIDContextKey, actorID)
	if role != "" {
		ctx = context.WithValue(ctx, types.TenantRoleContextKey, role)
		ctx = types.WithCaller(ctx, types.Caller{
			TenantID: tenantID,
			UserID:   actorID,
			Role:     role,
		})
	}
	return ctx, nil
}

func (s *AgentWorkflowService) resolveCallerIdentity(ctx context.Context, tenantID uint64) (string, types.TenantRole, bool) {
	var userID string
	var role types.TenantRole
	hasRole := false
	if explicitCaller, ok := ctx.Value(types.CallerContextKey).(types.Caller); ok {
		userID = explicitCaller.UserID
		role = explicitCaller.Role
		hasRole = role != ""
	}
	if userID == "" {
		userID, _ = types.UserIDFromContext(ctx)
	}
	if !hasRole {
		if r, ok := ctx.Value(types.TenantRoleContextKey).(types.TenantRole); ok && r != "" {
			role = r
			hasRole = true
		}
	}
	if !hasRole && s.memberService != nil && userID != "" && tenantID > 0 {
		if m, err := s.memberService.GetMembership(ctx, userID, tenantID); err == nil && m != nil &&
			m.Status == types.TenantMemberStatusActive {
			role = m.Role
			hasRole = true
		}
	}
	return userID, role, hasRole
}

func (s *AgentWorkflowService) isAdminRole(ctx context.Context, role types.TenantRole) bool {
	if types.IsSystemAdminFromContext(ctx) {
		return true
	}
	return role == types.TenantRoleAdmin || role == types.TenantRoleOwner
}

func (s *AgentWorkflowService) isWorkflowOwnerOrAdmin(
	ctx context.Context, tenantID uint64, actorID, ownerID string,
) bool {
	if actorID != "" && ownerID != "" && actorID == ownerID {
		return true
	}
	_, role, _ := s.resolveCallerIdentity(ctx, tenantID)
	if s.isAdminRole(ctx, role) {
		return true
	}
	return false
}

func (s *AgentWorkflowService) canCallerViewRun(
	ctx context.Context, tenantID uint64, run *types.WorkflowRun,
) bool {
	if run == nil {
		return false
	}
	callerID, role, hasRole := s.resolveCallerIdentity(ctx, tenantID)
	if s.isAdminRole(ctx, role) {
		return true
	}
	if !hasRole && s.memberService == nil && callerID == "" {
		return true
	}
	if callerID != "" && run.CreatedBy == callerID {
		return true
	}
	return false
}

// validatePublishLethalTrifecta blocks publishing workflows combining sensitive internal data
// (kb_retrieval / external_db) + untrusted input/LLM generation (webhook / llm / sub_agent) +
// external HTTP egress (http_request) unless a human_approval gate node is present in the graph.
func validatePublishLethalTrifecta(graph types.WorkflowGraph) error {
	hasSensitiveData := false
	hasUntrustedOrLLM := false
	hasExternalEgress := false
	hasHumanApproval := false

	for _, n := range graph.Nodes {
		switch n.Type {
		case types.WorkflowNodeKBRetrieval, types.WorkflowNodeExternalDB:
			hasSensitiveData = true
		case types.WorkflowNodeLLM, types.WorkflowNodeSubAgent:
			hasUntrustedOrLLM = true
		case types.WorkflowNodeTrigger:
			if strings.TrimSpace(getConfigString(n.Config, "trigger_type", "")) == types.WorkflowTriggerWebhook {
				hasUntrustedOrLLM = true
			}
		case types.WorkflowNodeHTTPRequest:
			hasExternalEgress = true
		case types.WorkflowNodeHumanApproval:
			hasHumanApproval = true
		}
	}
	if hasSensitiveData && hasUntrustedOrLLM && hasExternalEgress && !hasHumanApproval {
		return errors.New("流程同时包含敏感数据源（知识库/外部库）、不可信输入或模型节点及对外 HTTP 请求，存在数据外泄风险，发布前必须添加人工审批（human_approval）节点")
	}
	return nil
}

func (s *AgentWorkflowService) authorizeNodeApprover(
	ctx context.Context,
	tenantID uint64,
	actorID string,
	run *types.WorkflowRun,
	graph types.WorkflowGraph,
	nodeID string,
) error {
	if run == nil {
		return ErrWorkflowForbidden
	}
	// P0-3: Human-initiated runs (manual / agent_tool) strictly forbid self-approval.
	if (run.TriggerType == types.WorkflowTriggerManual || run.TriggerType == types.WorkflowTriggerAgentTool) &&
		actorID != "" && run.CreatedBy != "" && actorID == run.CreatedBy {
		return ErrWorkflowForbidden
	}

	var nodeCfg map[string]any
	for _, n := range graph.Nodes {
		if n.ID == nodeID {
			nodeCfg = n.Config
			break
		}
	}
	approverIDs := getConfigStringSlice(nodeCfg, "approver_ids")
	approverRoles := getConfigStringSlice(nodeCfg, "approver_roles")
	_, callerRole, hasRole := s.resolveCallerIdentity(ctx, tenantID)

	if types.IsSystemAdminFromContext(ctx) {
		return nil
	}
	if len(approverIDs) > 0 {
		for _, allowedID := range approverIDs {
			if allowedID == actorID {
				return nil
			}
		}
		return ErrWorkflowForbidden
	}
	if len(approverRoles) > 0 {
		for _, r := range approverRoles {
			if strings.EqualFold(strings.TrimSpace(r), string(callerRole)) {
				return nil
			}
		}
		return ErrWorkflowForbidden
	}
	// Default policy when no explicit approver_ids/roles are configured: Admin/Owner only
	// (when explicit role context or memberService is wired).
	if hasRole || s.memberService != nil {
		if !s.isAdminRole(ctx, callerRole) {
			return ErrWorkflowForbidden
		}
	}
	return nil
}

func (s *AgentWorkflowService) dispatchApprovalIMCard(
	ctx context.Context,
	tenantID uint64,
	wfName string,
	run *types.WorkflowRun,
	nodeExec *types.WorkflowNodeExecution,
	payload map[string]any,
) {
	if s.imDispatcher == nil || nodeExec == nil || nodeExec.ID == "" {
		return
	}
	title := strings.TrimSpace(getConfigString(payload, "title", "工作流节点待审批"))
	if title == "" {
		title = "工作流节点待审批：" + wfName
	}
	summary := strings.TrimSpace(getConfigString(payload, "prompt", ""))
	if len([]rune(summary)) > 160 {
		r := []rune(summary)
		summary = string(r[:160]) + "…"
	}
	_ = s.imDispatcher.DispatchApprovalCard(ctx, DispatchApprovalCardRequest{
		ApprovalType:  types.IMApprovalTypeAgentWorkflow,
		BusinessID:    nodeExec.ID,
		TenantID:      tenantID,
		Title:         title,
		Summary:       summary,
		ApplicantName: run.CreatedBy,
		DetailURL:     fmt.Sprintf("/platform/workflows?id=%s&run_id=%s", run.WorkflowID, run.ID),
	})
}

// ReviewByExecutionID resolves a pending S1 approval node identified by WorkflowNodeExecution.ID
// (invoked by IMApprovalCardService on verified IM interactive card callbacks).
func (s *AgentWorkflowService) ReviewByExecutionID(
	ctx context.Context, tenantID uint64, actorID, executionID string, approve bool, comment string,
) error {
	execRow, err := s.repo.GetNodeExecutionByID(ctx, tenantID, executionID)
	if err != nil {
		return err
	}
	if approve {
		_, err = s.ApproveNode(ctx, tenantID, actorID, execRow.RunID, execRow.NodeID, comment, false)
		return err
	}
	_, err = s.RejectNode(ctx, tenantID, actorID, execRow.RunID, execRow.NodeID, comment, false)
	return err
}

// ListPendingWorkflowApprovalsForUser implements MyTodoWorkflowApprovalSource for GET /api/v1/me/todos.
func (s *AgentWorkflowService) ListPendingWorkflowApprovalsForUser(
	ctx context.Context, limit int,
) ([]WorkflowWaitingApprovalTodo, error) {
	caller := types.CallerFromContext(ctx)
	if caller.TenantID == 0 || caller.UserID == "" {
		return nil, nil
	}
	items, err := s.repo.ListWaitingApprovals(ctx, caller.TenantID, limit)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	out := make([]WorkflowWaitingApprovalTodo, 0, len(items))
	for _, item := range items {
		fakeRun := &types.WorkflowRun{
			ID:          item.RunID,
			WorkflowID:  item.WorkflowID,
			TenantID:    item.TenantID,
			TriggerType: types.WorkflowTriggerManual,
			CreatedBy:   item.RunCreatedBy,
		}
		if err := s.authorizeNodeApprover(ctx, caller.TenantID, caller.UserID, fakeRun, item.Graph, item.NodeID); err != nil {
			continue
		}
		title := strings.TrimSpace(getConfigString(map[string]any(item.Input), "title", ""))
		if title == "" {
			if item.WorkflowName != "" {
				title = fmt.Sprintf("工作流待审批：%s", item.WorkflowName)
			} else {
				title = "工作流人工审批待处理"
			}
		}
		out = append(out, WorkflowWaitingApprovalTodo{
			ExecutionID:  item.ExecutionID,
			RunID:        item.RunID,
			WorkflowID:   item.WorkflowID,
			WorkflowName: item.WorkflowName,
			NodeID:       item.NodeID,
			NodeLabel:    item.NodeLabel,
			Title:        title,
			CreatedAt:    item.CreatedAt,
		})
	}
	return out, nil
}

// WorkflowWaitingApprovalTodo is a sanitized metadata-only view for MyTodoAggregator (zero PII/KB text).
type WorkflowWaitingApprovalTodo struct {
	ExecutionID  string
	RunID        string
	WorkflowID   string
	WorkflowName string
	NodeID       string
	NodeLabel    string
	Title        string
	CreatedAt    time.Time
}

func generateWebhookSecret() string {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return strings.ReplaceAll(uuid.NewString(), "-", "")
	}
	return "wfsec_" + hex.EncodeToString(buf)
}
