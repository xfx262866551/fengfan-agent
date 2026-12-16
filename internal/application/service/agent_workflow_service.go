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
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/observability"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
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

const (
	workflowEventsPubSubChannel = "weknora:workflow:events:v1"
	workflowCancelPubSubChannel = "weknora:workflow:cancel:v1"
)

type workflowEventClusterEnvelope struct {
	Origin string                 `json:"origin"`
	Event  types.WorkflowRunEvent `json:"event"`
}

type workflowCancelClusterEnvelope struct {
	Origin string `json:"origin"`
	RunID  string `json:"run_id"`
}

func isTerminalOrMilestoneWorkflowEvent(eventType string) bool {
	switch eventType {
	case "run_completed", "run_failed", "run_cancelled", "run_waiting_approval", "node_waiting_approval":
		return true
	default:
		return false
	}
}

// workflowEventHub manages in-process & optional Redis-bridged SSE subscribers keyed by runID.
type workflowEventHub struct {
	mu      sync.RWMutex
	subs    map[string]map[chan types.WorkflowRunEvent]struct{}
	forward func(evt types.WorkflowRunEvent)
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

func (h *workflowEventHub) publishLocal(evt types.WorkflowRunEvent) {
	if evt.Timestamp.IsZero() {
		evt.Timestamp = time.Now().UTC()
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.subs[evt.RunID] {
		select {
		case ch <- evt:
			continue
		default:
		}
		// Channel is full: never drop terminal/approval milestone events; evict oldest non-terminal frame first.
		if isTerminalOrMilestoneWorkflowEvent(evt.Type) {
			preserved := make([]types.WorkflowRunEvent, 0, 4)
			evictedNonTerminal := false
			for range cap(ch) {
				select {
				case old := <-ch:
					if !evictedNonTerminal && !isTerminalOrMilestoneWorkflowEvent(old.Type) {
						evictedNonTerminal = true
						continue
					}
					preserved = append(preserved, old)
				default:
				}
			}
			for _, p := range preserved {
				select {
				case ch <- p:
				default:
				}
			}
			select {
			case ch <- evt:
			default:
			}
		}
	}
}

func (h *workflowEventHub) Publish(evt types.WorkflowRunEvent) {
	if evt.Timestamp.IsZero() {
		evt.Timestamp = time.Now().UTC()
	}
	h.publishLocal(evt)
	h.mu.RLock()
	fwd := h.forward
	h.mu.RUnlock()
	if fwd != nil {
		fwd(evt)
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
	instanceID      string
	redis           *redis.Client
	redisBridgeOnce sync.Once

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
	subAgentRunner WorkflowSubAgentRunner
	agentShareSvc  interfaces.AgentShareService
}

// WorkflowSubAgentRunner executes a workflow `sub_agent` node through the full AgentQA engine
// in unattended mode so tools, MCP services, skills, and web search remain active (PROD-P1-04).
type WorkflowSubAgentRunner interface {
	RunWorkflowSubAgent(
		ctx context.Context, tenantID uint64, actorID string, agentDef *types.CustomAgent, prompt string,
	) (answer string, refs []map[string]any, err error)
}

// SetSubAgentRunner injects full AgentEngine execution for workflow `sub_agent` nodes.
func (s *AgentWorkflowService) SetSubAgentRunner(r WorkflowSubAgentRunner) {
	if s != nil {
		s.subAgentRunner = r
	}
}

// SetAgentShareService injects cross-tenant shared agent authorization for `sub_agent` nodes.
func (s *AgentWorkflowService) SetAgentShareService(svc interfaces.AgentShareService) {
	if s != nil {
		s.agentShareSvc = svc
	}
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
		instanceID:         uuid.NewString(),
	}
}

// SetRedisClient enables cross-replica workflow SSE event forwarding and CancelRun signaling.
func (s *AgentWorkflowService) SetRedisClient(rdb *redis.Client) {
	if s == nil {
		return
	}
	s.cancelMu.Lock()
	s.redis = rdb
	if s.instanceID == "" {
		s.instanceID = uuid.NewString()
	}
	origin := s.instanceID
	s.cancelMu.Unlock()

	if rdb != nil && s.hub != nil {
		s.hub.mu.Lock()
		s.hub.forward = func(evt types.WorkflowRunEvent) {
			raw, err := json.Marshal(workflowEventClusterEnvelope{Origin: origin, Event: evt})
			if err != nil {
				return
			}
			pctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
			defer cancel()
			_ = rdb.Publish(pctx, workflowEventsPubSubChannel, raw).Err()
		}
		s.hub.mu.Unlock()
	}
}

// StartRedisBridge subscribes to cluster workflow SSE events and CancelRun signals until ctx is cancelled.
func (s *AgentWorkflowService) StartRedisBridge(ctx context.Context) {
	if s == nil {
		return
	}
	s.cancelMu.Lock()
	rdb := s.redis
	selfID := s.instanceID
	s.cancelMu.Unlock()
	if rdb == nil {
		return
	}
	s.redisBridgeOnce.Do(func() {
		pubsub := rdb.Subscribe(ctx, workflowEventsPubSubChannel, workflowCancelPubSubChannel)
		_, _ = pubsub.ReceiveTimeout(ctx, 200*time.Millisecond)
		ch := pubsub.Channel()
		go func() {
			defer func() { _ = pubsub.Close() }()
			for {
				select {
				case <-ctx.Done():
					return
				case msg, ok := <-ch:
					if !ok {
						return
					}
					switch msg.Channel {
					case workflowEventsPubSubChannel:
						var env workflowEventClusterEnvelope
						if err := json.Unmarshal([]byte(msg.Payload), &env); err == nil && env.Origin != "" && env.Origin != selfID {
							s.hub.publishLocal(env.Event)
						}
					case workflowCancelPubSubChannel:
						var env workflowCancelClusterEnvelope
						if err := json.Unmarshal([]byte(msg.Payload), &env); err == nil && env.Origin != "" && env.Origin != selfID && env.RunID != "" {
							s.cancelMu.Lock()
							if fn, exists := s.activeCancels[env.RunID]; exists {
								fn()
							}
							s.cancelMu.Unlock()
						}
					}
				}
			}
		}()
	})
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
	cleanGraph := normalizeWorkflowGraphHeaderRows(in.Graph)
	val := ValidateWorkflowGraph(cleanGraph)
	if !val.Valid {
		return nil, &val, ErrWorkflowValidationFailed
	}

	triggerType, triggerCfg := extractTriggerMeta(cleanGraph)
	def := &types.WorkflowDefinition{
		ID:            uuid.NewString(),
		TenantID:      tenantID,
		Name:          name,
		Description:   strings.TrimSpace(in.Description),
		Graph:         cleanGraph,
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
	return redactWorkflowDefinitionCopy(def), &val, nil
}

// Get retrieves one workflow definition strictly scoped to tenantID, hiding other users' unpublished
// drafts and masking static HTTP header secrets over the wire (任务203/R1-#8).
func (s *AgentWorkflowService) Get(
	ctx context.Context, tenantID uint64, id string,
) (*types.WorkflowDefinition, error) {
	def, err := s.repo.GetDefinition(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	actorID, role, hasRole := s.resolveCallerIdentity(ctx, tenantID)
	if !def.IsPublished && !s.isWorkflowOwnerOrAdmin(ctx, tenantID, actorID, def.CreatedBy) &&
		!s.canApproverReadWorkflowDef(ctx, tenantID, def, actorID, role, hasRole) {
		return nil, ErrWorkflowForbidden
	}
	return redactWorkflowDefinitionCopy(def), nil
}

// List returns paginated workflow definitions for tenantID, filtering out other users' unpublished
// drafts for non-admins and masking static HTTP header secrets (任务203/R1-#8).
func (s *AgentWorkflowService) List(
	ctx context.Context, tenantID uint64, publishedOnly bool, page, pageSize int,
) ([]types.WorkflowDefinition, int64, error) {
	actorID, role, hasRole := s.resolveCallerIdentity(ctx, tenantID)
	isAdmin := hasRole && s.isAdminRole(ctx, role)
	items, total, err := s.repo.ListDefinitionsScoped(ctx, tenantID, actorID, isAdmin, publishedOnly, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	for i := range items {
		cp := redactWorkflowDefinitionCopy(&items[i])
		items[i] = *cp
	}
	return items, total, nil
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
	mergedGraph := restoreRedactedWorkflowHeaders(in.Graph, existing.Graph)
	val := ValidateWorkflowGraph(mergedGraph)
	if !val.Valid {
		return nil, &val, ErrWorkflowValidationFailed
	}
	triggerType, triggerCfg := extractTriggerMeta(mergedGraph)
	wasPublished := existing.IsPublished
	existing.Name = name
	existing.Description = strings.TrimSpace(in.Description)
	existing.Graph = mergedGraph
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
	return redactWorkflowDefinitionCopy(existing), &val, nil
}

// Delete soft-deletes a workflow definition in tenantID: published workflows require Admin/Owner,
// while unpublished drafts may be deleted by their creator or Admin/Owner (任务203/R4-#20).
func (s *AgentWorkflowService) Delete(ctx context.Context, tenantID uint64, actorID, id string) error {
	existing, err := s.repo.GetDefinition(ctx, tenantID, id)
	if err != nil {
		return err
	}
	if existing.IsPublished {
		_, role, hasRole := s.resolveCallerIdentity(ctx, tenantID)
		if !hasRole || !s.isAdminRole(ctx, role) {
			return ErrWorkflowForbidden
		}
	} else if !s.isWorkflowOwnerOrAdmin(ctx, tenantID, actorID, existing.CreatedBy) {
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
	return &WorkflowPublishResult{Workflow: redactWorkflowDefinitionCopy(updated), WebhookSecret: exposedSecret}, nil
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
	def.Graph = normalizeWorkflowGraphHeaderRows(def.Graph)
	// 任务203/R1-#8：未发布草稿仅允许创建者本人或管理员试运行，禁止同空间其他 Contributor 借用草稿凭据执行。
	if !def.IsPublished && !s.isWorkflowOwnerOrAdmin(runCtx, tenantID, actorID, def.CreatedBy) {
		return nil, ErrWorkflowForbidden
	}
	if val := ValidateWorkflowGraph(def.Graph); !val.Valid {
		return nil, fmt.Errorf("%w: %s", ErrWorkflowValidationFailed, val.Errors[0].Message)
	}
	// 任务203/R1-#5：无论发布或手动草稿运行，统一强制执行致命三角门禁，禁止借草稿试运行绕过人工审批外发敏感数据。
	if secErr := validatePublishLethalTrifecta(def.Graph); secErr != nil {
		return nil, fmt.Errorf("%w: %s", ErrWorkflowValidationFailed, secErr.Error())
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
	if len(reqID) > 128 {
		reqID = reqID[:128]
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
	observability.DefaultCollector.IncWorkflowRuns()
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

// ListRuns returns paginated runs for a workflow in tenantID; non-Admin callers see their own runs
// plus runs where they are an eligible designated human_approval approver (P0-2 + X-P1-14).
func (s *AgentWorkflowService) ListRuns(
	ctx context.Context, tenantID uint64, workflowID string, page, pageSize int,
) ([]types.WorkflowRun, int64, error) {
	def, err := s.repo.GetDefinition(ctx, tenantID, workflowID)
	if err != nil {
		return nil, 0, err
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	callerID, role, hasRole := s.resolveCallerIdentity(ctx, tenantID)
	if s.isAdminRole(ctx, role) || (!hasRole && s.memberService == nil && callerID == "") {
		return s.repo.ListRuns(ctx, tenantID, workflowID, page, pageSize)
	}
	if callerID == "" && !hasRole {
		return []types.WorkflowRun{}, 0, nil
	}
	if explicitCaller, ok := ctx.Value(types.CallerContextKey).(types.Caller); ok &&
		explicitCaller.TenantID != 0 && explicitCaller.TenantID != tenantID && !types.IsSystemAdminFromContext(ctx) {
		return []types.WorkflowRun{}, 0, nil
	}

	const scanBatchSize = 100
	var visible []types.WorkflowRun
	for batchPage := 1; ; batchPage++ {
		batch, totalAll, lErr := s.repo.ListRuns(ctx, tenantID, workflowID, batchPage, scanBatchSize)
		if lErr != nil {
			return nil, 0, lErr
		}
		for i := range batch {
			run := &batch[i]
			if (callerID != "" && run.CreatedBy == callerID) ||
				s.isCallerEligibleApproverForRun(ctx, tenantID, callerID, role, hasRole, run, def) {
				visible = append(visible, *run)
			}
		}
		if len(batch) < scanBatchSize || int64(batchPage*scanBatchSize) >= totalAll {
			break
		}
	}

	total := int64(len(visible))
	offset := (page - 1) * pageSize
	if offset >= len(visible) {
		return []types.WorkflowRun{}, total, nil
	}
	end := offset + pageSize
	if end > len(visible) {
		end = len(visible)
	}
	return visible[offset:end], total, nil
}

// CancelRun cancels a pending, running, or waiting_approval run (initiator, workflow owner, or Admin) and logs audit.
func (s *AgentWorkflowService) CancelRun(ctx context.Context, tenantID uint64, runID string) error {
	run, err := s.repo.GetRun(ctx, tenantID, runID)
	if err != nil {
		return err
	}
	if !s.canCallerCancelRun(ctx, tenantID, run) {
		return ErrWorkflowForbidden
	}
	graph := run.GraphSnapshot
	if len(graph.Nodes) == 0 {
		if def, defErr := s.repo.GetDefinition(ctx, tenantID, run.WorkflowID); defErr == nil && def != nil {
			graph = def.Graph
		}
	}
	cancelled, err := s.repo.CancelRun(ctx, tenantID, runID, "cancelled by user", graph)
	if err != nil {
		return err
	}
	if !cancelled {
		return nil
	}
	s.cancelMu.Lock()
	if cancelFn, ok := s.activeCancels[runID]; ok {
		cancelFn()
	}
	rdb := s.redis
	origin := s.instanceID
	s.cancelMu.Unlock()
	if rdb != nil {
		if raw, mErr := json.Marshal(workflowCancelClusterEnvelope{Origin: origin, RunID: runID}); mErr == nil {
			pctx, pCancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
			_ = rdb.Publish(pctx, workflowCancelPubSubChannel, raw).Err()
			pCancel()
		}
	}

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

	// 任务203/R2-#12：无论批准还是驳回，都必须通过 waiting_approval -> running 原子 CAS 抢占，
	// 避免并行审批波次中两次并发驳回或一批准一驳回同时拉起两个 executeRun 重复触发外部副作用。
	claimed, claimErr := s.repo.TryClaimResumeAfterApproval(ctx, tenantID, runID)
	if claimErr != nil {
		return nil, claimErr
	}
	if !claimed {
		return s.repo.GetRun(ctx, tenantID, runID)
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

// HasPublishedWorkflows reports whether tenantID has at least one published
// workflow. registerTools uses it to hide run_agent_workflow when there is
// nothing to run. A lookup error counts as available so a transient database
// problem does not silently remove the tool.
func (s *AgentWorkflowService) HasPublishedWorkflows(ctx context.Context, tenantID uint64) bool {
	if s == nil || s.repo == nil || tenantID == 0 {
		return false
	}
	defs, total, err := s.repo.ListDefinitions(ctx, tenantID, true, 1, 1)
	if err != nil {
		logger.Warnf(ctx, "[AgentWorkflow] published workflow check failed for tenant %d: %v", tenantID, err)
		return true
	}
	return total > 0 || len(defs) > 0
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

	run, err := s.StartRun(ctx, tenantID, actorID, def.ID, types.WorkflowTriggerAgentTool, inputs, false)
	if err != nil {
		return nil, err
	}
	events, cancelSub := s.hub.Subscribe(run.ID)
	defer cancelSub()

	buildRunSummary := func(r *types.WorkflowRun) *tools.AgentWorkflowRunSummary {
		return &tools.AgentWorkflowRunSummary{
			RunID:        r.ID,
			WorkflowID:   r.WorkflowID,
			WorkflowName: def.Name,
			Status:       r.Status,
			Output:       map[string]any(r.Output),
			ErrorMessage: r.ErrorMessage,
		}
	}

	// Check immediately in case fast workflow already finished before subscription.
	if latest, getErr := s.repo.GetRun(ctx, tenantID, run.ID); getErr == nil && latest != nil {
		if types.WorkflowRunTerminal(latest.Status) || latest.Status == types.WorkflowRunWaitingApproval {
			return buildRunSummary(latest), nil
		}
	}

	timer := time.NewTimer(waitLimit)
	defer timer.Stop()
	// 任务203/R2-#11：增加跨实例/独立 Asynq Worker 场景下的轻量 DB 终态轮询兜底，避免仅靠本机内存 hub 卡满 30s。
	pollTicker := time.NewTicker(500 * time.Millisecond)
	defer pollTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-pollTicker.C:
			if latest, getErr := s.repo.GetRun(ctx, tenantID, run.ID); getErr == nil && latest != nil {
				if types.WorkflowRunTerminal(latest.Status) || latest.Status == types.WorkflowRunWaitingApproval {
					return buildRunSummary(latest), nil
				}
			}
		case <-timer.C:
			latest, _ := s.repo.GetRun(ctx, tenantID, run.ID)
			if latest != nil && (types.WorkflowRunTerminal(latest.Status) || latest.Status == types.WorkflowRunWaitingApproval) {
				return buildRunSummary(latest), nil
			}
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
				return buildRunSummary(latest), nil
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
) (runErr error) {
	run, err := s.repo.GetRun(ctx, tenantID, runID)
	if err != nil {
		return err
	}
	if types.WorkflowRunTerminal(run.Status) {
		return nil
	}
	// A competing terminal write wins. Do not retry this task or publish a stale transition.
	defer func() {
		if errors.Is(runErr, repository.ErrWorkflowRunTerminal) {
			runErr = nil
		}
	}()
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
	defer func() {
		if errors.Is(runErr, context.Canceled) || errors.Is(runErr, context.DeadlineExceeded) {
			runErr = s.handleCancellationOrTimeout(run, activeGraph, runErr)
		}
	}()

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
	// Re-check in case CancelRun won the race while the task was still queued.
	if cur, gErr := s.repo.GetRun(context.WithoutCancel(ctx), tenantID, runID); gErr == nil && cur != nil && types.WorkflowRunTerminal(cur.Status) {
		return nil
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
			return execCtx.Err()
		}
		latest, err := s.repo.GetRun(execCtx, tenantID, run.ID)
		if err != nil {
			return err
		}
		if types.WorkflowRunTerminal(latest.Status) {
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
					if err := s.repo.UpsertNodeExecution(execCtx, &types.WorkflowNodeExecution{
						RunID:       run.ID,
						TenantID:    tenantID,
						NodeID:      n.ID,
						NodeType:    n.Type,
						NodeLabel:   n.Label,
						Status:      types.WorkflowNodeStatusSkipped,
						StartedAt:   &nowSkip,
						CompletedAt: &nowSkip,
					}); err != nil {
						return err
					}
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
				select {
				case sem <- struct{}{}:
				case <-execCtx.Done():
					return
				}
				defer func() { <-sem }()

				started := time.Now()
				// PROD-P0-08: Pre-generate a single execution UUID shared across running -> waiting_approval/completed/failed
				// upserts so IM approval card BusinessID always matches workflow_node_executions.id in DB.
				execID := uuid.NewString()
				runRec := &types.WorkflowNodeExecution{
					ID:        execID,
					RunID:     run.ID,
					TenantID:  tenantID,
					NodeID:    n.ID,
					NodeType:  n.Type,
					NodeLabel: n.Label,
					Status:    types.WorkflowNodeStatusRunning,
					StartedAt: &started,
				}
				if writeErr := s.repo.UpsertNodeExecution(execCtx, runRec); writeErr != nil {
					results[i] = nodeOutcome{node: n, err: writeErr}
					return
				}
				if runRec.ID != "" {
					execID = runRec.ID
				}
				if execCtx.Err() != nil {
					return
				}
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
						ID:             execID,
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
					if writeErr := s.repo.UpsertNodeExecution(execCtx, waitExec); writeErr != nil {
						results[i] = nodeOutcome{node: n, err: writeErr}
						return
					}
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
					writeErr := s.repo.UpsertNodeExecution(execCtx, &types.WorkflowNodeExecution{
						ID:           execID,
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
					if writeErr != nil {
						results[i] = nodeOutcome{node: n, err: writeErr}
						return
					}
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
				writeErr := s.repo.UpsertNodeExecution(execCtx, &types.WorkflowNodeExecution{
					ID:          execID,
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
				if writeErr != nil {
					results[i] = nodeOutcome{node: n, err: writeErr}
					return
				}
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
		if execCtx.Err() != nil {
			return execCtx.Err()
		}

		var firstErr error
		var firstErrNode string
		for _, res := range results {
			if errors.Is(res.err, repository.ErrWorkflowRunTerminal) {
				return nil
			}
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
			approvalStatus := ""
			if res.node.Type == types.WorkflowNodeHumanApproval {
				approvalStatus = getConfigString(res.out, "approval_status", "")
			}
			applyNodeOutgoingEdges(res.node, approvalStatus, res.out, outEdges[res.node.ID], edgeState)
		}

		if firstErr != nil {
			checkCtx := context.WithoutCancel(ctx)
			run.Variables = state.SnapshotVars()
			return s.failRun(checkCtx, run, fmt.Sprintf("node %s failed: %v", firstErrNode, firstErr))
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
	if err := s.repo.UpdateRun(ctx, run); err != nil {
		return err
	}
	s.hub.Publish(types.WorkflowRunEvent{
		Type:   "run_failed",
		RunID:  run.ID,
		Status: types.WorkflowRunFailed,
		Error:  msg,
	})
	return nil
}

func (s *AgentWorkflowService) handleCancellationOrTimeout(
	run *types.WorkflowRun, graph types.WorkflowGraph, ctxErr error,
) error {
	ctx := context.Background()
	if errors.Is(ctxErr, context.DeadlineExceeded) {
		return s.failRun(ctx, run, "workflow run timed out")
	}
	const reason = "workflow run cancelled"
	cancelled, err := s.repo.CancelRun(ctx, run.TenantID, run.ID, reason, graph)
	if err != nil || !cancelled {
		return err
	}
	s.hub.Publish(types.WorkflowRunEvent{
		Type:   "run_cancelled",
		RunID:  run.ID,
		Status: types.WorkflowRunCancelled,
		Error:  reason,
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
				// PROD-P0-09: Allow Company Root Owners/Admins to run cross-department workflows
				// (e.g., release-gate golden evaluation of child-department workflows).
				authorizedViaRoot := false
				if s.tenantService != nil {
					targetTenant, tErr := s.tenantService.GetTenantByID(ctx, tenantID)
					rootTenant, rErr := s.tenantService.GetCompanyRootTenant(ctx)
					if tErr == nil && rErr == nil && targetTenant != nil && rootTenant != nil &&
						targetTenant.ParentID != nil && *targetTenant.ParentID == rootTenant.ID {
						if rm, rmErr := s.memberService.GetMembership(ctx, actorID, rootTenant.ID); rmErr == nil && rm != nil &&
							rm.Status == types.TenantMemberStatusActive &&
							(rm.Role == types.TenantRoleOwner || rm.Role == types.TenantRoleAdmin) {
							role = rm.Role
							authorizedViaRoot = true
						}
					}
				}
				if !authorizedViaRoot {
					return ctx, ErrWorkflowOwnerUnavailable
				}
			} else {
				role = m.Role
			}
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

func (s *AgentWorkflowService) canCallerCancelRun(
	ctx context.Context, tenantID uint64, run *types.WorkflowRun,
) bool {
	if run == nil {
		return false
	}
	if explicitCaller, ok := ctx.Value(types.CallerContextKey).(types.Caller); ok &&
		explicitCaller.TenantID != 0 && explicitCaller.TenantID != tenantID && !types.IsSystemAdminFromContext(ctx) {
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

func (s *AgentWorkflowService) canCallerViewRun(
	ctx context.Context, tenantID uint64, run *types.WorkflowRun,
) bool {
	if run == nil {
		return false
	}
	if s.canCallerCancelRun(ctx, tenantID, run) {
		return true
	}
	callerID, role, hasRole := s.resolveCallerIdentity(ctx, tenantID)
	return s.isCallerEligibleApproverForRun(ctx, tenantID, callerID, role, hasRole, run, nil)
}

func isNodeCfgDesignatedApprover(
	nodeCfg map[string]any,
	callerID string,
	callerRole types.TenantRole,
	hasRole bool,
	hasMemberSvc bool,
) bool {
	if len(nodeCfg) == 0 {
		return false
	}
	if (hasRole || hasMemberSvc) && (!hasRole || !callerRole.HasPermission(types.TenantRoleContributor)) {
		return false
	}
	approverIDs := getConfigStringSlice(nodeCfg, "approver_ids")
	approverRoles := getConfigStringSlice(nodeCfg, "approver_roles")
	if callerID != "" {
		for _, allowedID := range approverIDs {
			if strings.TrimSpace(allowedID) == callerID {
				return true
			}
		}
	}
	if callerRole != "" {
		for _, r := range approverRoles {
			if strings.EqualFold(strings.TrimSpace(r), string(callerRole)) {
				return true
			}
		}
	}
	return false
}

func isCallerDesignatedApproverOnGraph(
	graph types.WorkflowGraph,
	callerID string,
	callerRole types.TenantRole,
	hasRole bool,
	hasMemberSvc bool,
) bool {
	for _, n := range graph.Nodes {
		if n.Type == types.WorkflowNodeHumanApproval {
			if isNodeCfgDesignatedApprover(n.Config, callerID, callerRole, hasRole, hasMemberSvc) {
				return true
			}
			continue
		}
		if n.Type == types.WorkflowNodeLoop {
			stepType, stepCfg := extractLoopNestedStep(n.Config)
			if stepType == types.WorkflowNodeHumanApproval &&
				isNodeCfgDesignatedApprover(stepCfg, callerID, callerRole, hasRole, hasMemberSvc) {
				return true
			}
		}
	}
	return false
}

func (s *AgentWorkflowService) isCallerEligibleApproverForRun(
	ctx context.Context,
	tenantID uint64,
	callerID string,
	role types.TenantRole,
	hasRole bool,
	run *types.WorkflowRun,
	def *types.WorkflowDefinition,
) bool {
	if run == nil {
		return false
	}
	if explicitCaller, ok := ctx.Value(types.CallerContextKey).(types.Caller); ok &&
		explicitCaller.TenantID != 0 && explicitCaller.TenantID != tenantID && !types.IsSystemAdminFromContext(ctx) {
		return false
	}
	hasMemberSvc := s.memberService != nil
	for i := range run.Nodes {
		if callerID != "" && run.Nodes[i].ApprovedBy == callerID {
			return true
		}
		if run.Nodes[i].NodeType == types.WorkflowNodeHumanApproval &&
			isNodeCfgDesignatedApprover(map[string]any(run.Nodes[i].Input), callerID, role, hasRole, hasMemberSvc) {
			return true
		}
	}
	graph := run.GraphSnapshot
	if len(graph.Nodes) == 0 {
		if def != nil {
			graph = def.Graph
		} else if run.WorkflowID != "" {
			if d, err := s.repo.GetDefinition(ctx, tenantID, run.WorkflowID); err == nil && d != nil {
				graph = d.Graph
			}
		}
	}
	if isCallerDesignatedApproverOnGraph(graph, callerID, role, hasRole, hasMemberSvc) {
		return true
	}
	if len(run.Nodes) == 0 && run.ID != "" {
		if execs, err := s.repo.ListNodeExecutions(ctx, tenantID, run.ID); err == nil {
			for i := range execs {
				if callerID != "" && execs[i].ApprovedBy == callerID {
					return true
				}
				if execs[i].NodeType == types.WorkflowNodeHumanApproval &&
					isNodeCfgDesignatedApprover(map[string]any(execs[i].Input), callerID, role, hasRole, hasMemberSvc) {
					return true
				}
			}
		}
	}
	return false
}

func (s *AgentWorkflowService) canApproverReadWorkflowDef(
	ctx context.Context,
	tenantID uint64,
	def *types.WorkflowDefinition,
	callerID string,
	role types.TenantRole,
	hasRole bool,
) bool {
	if def == nil {
		return false
	}
	if explicitCaller, ok := ctx.Value(types.CallerContextKey).(types.Caller); ok &&
		explicitCaller.TenantID != 0 && explicitCaller.TenantID != tenantID && !types.IsSystemAdminFromContext(ctx) {
		return false
	}
	if isCallerDesignatedApproverOnGraph(def.Graph, callerID, role, hasRole, s.memberService != nil) {
		return true
	}
	const scanBatchSize = 100
	for batchPage := 1; ; batchPage++ {
		batch, totalAll, err := s.repo.ListRuns(ctx, tenantID, def.ID, batchPage, scanBatchSize)
		if err != nil {
			return false
		}
		for i := range batch {
			if s.isCallerEligibleApproverForRun(ctx, tenantID, callerID, role, hasRole, &batch[i], def) {
				return true
			}
		}
		if len(batch) < scanBatchSize || int64(batchPage*scanBatchSize) >= totalAll {
			break
		}
	}
	return false
}

const redactedWorkflowHeaderPlaceholder = "******"

func isSensitiveWorkflowHeaderName(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	if low == "" {
		return false
	}
	switch low {
	case "authorization", "proxy-authorization", "cookie", "set-cookie":
		return true
	}
	for _, kw := range []string{"key", "token", "secret", "password", "passwd", "credential", "sig"} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

func redactHeadersMap(raw any) map[string]any {
	src, ok := raw.(map[string]any)
	if !ok || len(src) == 0 {
		return nil
	}
	cp := make(map[string]any, len(src))
	for k, v := range src {
		valStr := strings.TrimSpace(workflowValueToString(v))
		if isSensitiveWorkflowHeaderName(k) && valStr != "" && !(strings.HasPrefix(valStr, "{{") && strings.HasSuffix(valStr, "}}")) {
			cp[k] = redactedWorkflowHeaderPlaceholder
		} else {
			cp[k] = v
		}
	}
	return cp
}

func extractWorkflowHeaderRowsMap(raw any) map[string]any {
	if raw == nil {
		return nil
	}
	out := make(map[string]any)
	addRow := func(k string, v any) {
		trimmed := strings.TrimSpace(k)
		if trimmed != "" {
			out[trimmed] = v
		}
	}
	switch rows := raw.(type) {
	case []any:
		for _, item := range rows {
			switch m := item.(type) {
			case map[string]any:
				addRow(workflowValueToString(m["key"]), m["value"])
			case map[string]string:
				addRow(m["key"], m["value"])
			}
		}
	case []map[string]any:
		for _, m := range rows {
			addRow(workflowValueToString(m["key"]), m["value"])
		}
	case []map[string]string:
		for _, m := range rows {
			addRow(m["key"], m["value"])
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func normalizeAndScrubWorkflowHeaderRows(cfg map[string]any) {
	if len(cfg) == 0 {
		return
	}
	hasHeaders := false
	switch h := cfg["headers"].(type) {
	case map[string]any:
		hasHeaders = len(h) > 0
	case map[string]string:
		if len(h) > 0 {
			converted := make(map[string]any, len(h))
			for k, v := range h {
				converted[k] = v
			}
			cfg["headers"] = converted
			hasHeaders = true
		}
	}
	if !hasHeaders {
		if extracted := extractWorkflowHeaderRowsMap(cfg["header_rows"]); len(extracted) > 0 {
			cfg["headers"] = extracted
		}
	}
	delete(cfg, "header_rows")

	if bodyNode, ok := cfg["body_node"].(map[string]any); ok && len(bodyNode) > 0 {
		bodyCp := make(map[string]any, len(bodyNode))
		for bk, bv := range bodyNode {
			bodyCp[bk] = bv
		}
		normalizeAndScrubWorkflowHeaderRows(bodyCp)
		cfg["body_node"] = bodyCp
	}
}

func cloneAndNormalizeWorkflowNodeConfig(cfg map[string]any) map[string]any {
	if len(cfg) == 0 {
		return cfg
	}
	cp := make(map[string]any, len(cfg))
	for k, v := range cfg {
		if k == "headers" {
			if hm, ok := v.(map[string]any); ok {
				hcp := make(map[string]any, len(hm))
				for hk, hv := range hm {
					hcp[hk] = hv
				}
				cp[k] = hcp
				continue
			}
		}
		if k == "body_node" {
			if bm, ok := v.(map[string]any); ok {
				cp[k] = cloneAndNormalizeWorkflowNodeConfig(bm)
				continue
			}
		}
		cp[k] = v
	}
	normalizeAndScrubWorkflowHeaderRows(cp)
	return cp
}

func normalizeWorkflowGraphHeaderRows(graph types.WorkflowGraph) types.WorkflowGraph {
	if len(graph.Nodes) == 0 {
		return graph
	}
	cp := graph
	nodes := make([]types.WorkflowNode, len(graph.Nodes))
	for i, n := range graph.Nodes {
		nodes[i] = n
		if len(n.Config) > 0 {
			nodes[i].Config = cloneAndNormalizeWorkflowNodeConfig(n.Config)
		}
	}
	cp.Nodes = nodes
	return cp
}

func redactWorkflowDefinitionCopy(def *types.WorkflowDefinition) *types.WorkflowDefinition {
	if def == nil {
		return nil
	}
	cp := *def
	if len(def.Graph.Nodes) > 0 {
		nodes := make([]types.WorkflowNode, len(def.Graph.Nodes))
		for i, n := range def.Graph.Nodes {
			nodes[i] = n
			if len(n.Config) == 0 {
				continue
			}
			cfgCp := cloneAndNormalizeWorkflowNodeConfig(n.Config)
			if masked := redactHeadersMap(cfgCp["headers"]); masked != nil {
				cfgCp["headers"] = masked
			}
			if bodyNode, ok := cfgCp["body_node"].(map[string]any); ok && len(bodyNode) > 0 {
				bodyCp := make(map[string]any, len(bodyNode))
				for bk, bv := range bodyNode {
					bodyCp[bk] = bv
				}
				if masked := redactHeadersMap(bodyCp["headers"]); masked != nil {
					bodyCp["headers"] = masked
				}
				cfgCp["body_node"] = bodyCp
			}
			nodes[i].Config = cfgCp
		}
		cp.Graph.Nodes = nodes
	}
	return &cp
}

func canonicalStaticWorkflowOrigin(rawURL any) (string, bool) {
	s := strings.TrimSpace(workflowValueToString(rawURL))
	if s == "" || strings.Contains(s, "{{") || strings.Contains(s, "}}") {
		return "", false
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	return scheme + "://" + strings.ToLower(u.Host), true
}

func sameStaticWorkflowOrigin(incomingURL, existingURL any) bool {
	inOrig, okIn := canonicalStaticWorkflowOrigin(incomingURL)
	exOrig, okEx := canonicalStaticWorkflowOrigin(existingURL)
	return okIn && okEx && inOrig == exOrig
}

func mergePreservedHeaders(incomingRaw, existingRaw any, allowRestore bool) {
	inMap, okIn := incomingRaw.(map[string]any)
	exMap, okEx := existingRaw.(map[string]any)
	if !okIn {
		return
	}
	for k, v := range inMap {
		if strings.TrimSpace(workflowValueToString(v)) == redactedWorkflowHeaderPlaceholder {
			if allowRestore && okEx {
				if prev, exists := exMap[k]; exists {
					inMap[k] = prev
					continue
				}
			}
			// Origin changed or node type changed: drop redacted placeholder instead of restoring stored secret!
			delete(inMap, k)
		}
	}
}

func restoreRedactedWorkflowHeaders(incoming, existing types.WorkflowGraph) types.WorkflowGraph {
	incoming = normalizeWorkflowGraphHeaderRows(incoming)
	if len(incoming.Nodes) == 0 || len(existing.Nodes) == 0 {
		return incoming
	}
	exByID := make(map[string]types.WorkflowNode, len(existing.Nodes))
	for _, n := range existing.Nodes {
		nCp := n
		if len(n.Config) > 0 {
			nCp.Config = cloneAndNormalizeWorkflowNodeConfig(n.Config)
		}
		exByID[n.ID] = nCp
	}
	for i := range incoming.Nodes {
		exNode, ok := exByID[incoming.Nodes[i].ID]
		if !ok || incoming.Nodes[i].Config == nil || exNode.Config == nil {
			continue
		}
		sameType := incoming.Nodes[i].Type == "" || incoming.Nodes[i].Type == exNode.Type
		sameStepSubtype := workflowValueToString(incoming.Nodes[i].Config["step_type"]) == "" ||
			workflowValueToString(incoming.Nodes[i].Config["step_type"]) == workflowValueToString(exNode.Config["step_type"])
		allowTopHeaders := sameType && sameStepSubtype && sameStaticWorkflowOrigin(incoming.Nodes[i].Config["url"], exNode.Config["url"])
		mergePreservedHeaders(incoming.Nodes[i].Config["headers"], exNode.Config["headers"], allowTopHeaders)
		if inBody, okIn := incoming.Nodes[i].Config["body_node"].(map[string]any); okIn {
			var exBody map[string]any
			if eb, okEx := exNode.Config["body_node"].(map[string]any); okEx {
				exBody = eb
			}
			sameBodyType := exBody != nil && (workflowValueToString(inBody["type"]) == "" ||
				workflowValueToString(inBody["type"]) == workflowValueToString(exBody["type"]))
			allowBodyHeaders := sameType && sameBodyType && sameStaticWorkflowOrigin(inBody["url"], exBody["url"])
			mergePreservedHeaders(inBody["headers"], exBody["headers"], allowBodyHeaders)
		}
	}
	return incoming
}

func sanitizeWorkflowDebugMap(in map[string]any) map[string]any {
	if len(in) == 0 {
		return in
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		lk := strings.ToLower(strings.TrimSpace(k))
		if lk == "headers" {
			if m, ok := v.(map[string]any); ok {
				masked := make(map[string]any, len(m))
				for hk := range m {
					masked[hk] = redactedWorkflowHeaderPlaceholder
				}
				out[k] = masked
				continue
			}
			if mStr, ok := v.(map[string]string); ok {
				masked := make(map[string]string, len(mStr))
				for hk := range mStr {
					masked[hk] = redactedWorkflowHeaderPlaceholder
				}
				out[k] = masked
				continue
			}
		}
		if strings.Contains(lk, "secret") || strings.Contains(lk, "token") || strings.Contains(lk, "authorization") || strings.Contains(lk, "api_key") || strings.Contains(lk, "cookie") {
			out[k] = redactedWorkflowHeaderPlaceholder
			continue
		}
		if sub, ok := v.(map[string]any); ok {
			out[k] = sanitizeWorkflowDebugMap(sub)
			continue
		}
		out[k] = v
	}
	return out
}

// validatePublishLethalTrifecta blocks workflows where an external HTTP egress node (http_request,
// top-level or nested inside loop) is reachable downstream from sensitive internal data
// (kb_retrieval / external_db) in combination with untrusted input or LLM generation
// (webhook / llm / sub_agent) without passing through a human_approval gate on the path (任务203/R1-#5).
func validatePublishLethalTrifecta(graph types.WorkflowGraph) error {
	hasUntrustedOrLLM := false
	sensitiveIDs := make([]string, 0)
	egressSet := make(map[string]bool)
	approvalSet := make(map[string]bool)

	for _, n := range graph.Nodes {
		if n.Type == types.WorkflowNodeTrigger {
			if strings.TrimSpace(getConfigString(n.Config, "trigger_type", "")) == types.WorkflowTriggerWebhook {
				hasUntrustedOrLLM = true
			}
		}
		isSensitive := false
		for _, effType := range collectEffectiveNodeTypes(n) {
			switch effType {
			case types.WorkflowNodeKBRetrieval, types.WorkflowNodeExternalDB:
				isSensitive = true
			case types.WorkflowNodeLLM, types.WorkflowNodeSubAgent:
				hasUntrustedOrLLM = true
			case types.WorkflowNodeHTTPRequest:
				egressSet[n.ID] = true
			case types.WorkflowNodeHumanApproval:
				approvalSet[n.ID] = true
			}
		}
		if isSensitive {
			sensitiveIDs = append(sensitiveIDs, n.ID)
		}
	}
	if len(sensitiveIDs) == 0 || len(egressSet) == 0 || !hasUntrustedOrLLM {
		return nil
	}

	adj := make(map[string][]string, len(graph.Nodes))
	for _, e := range graph.Edges {
		if e.Source != "" && e.Target != "" {
			adj[e.Source] = append(adj[e.Source], e.Target)
		}
	}

	for _, src := range sensitiveIDs {
		visited := map[string]bool{src: true}
		queue := []string{src}
		for len(queue) > 0 {
			curr := queue[0]
			queue = queue[1:]
			if curr != src && egressSet[curr] {
				return errors.New("流程存在从敏感数据源（知识库/外部库）通往对外 HTTP 请求的未审批路径，存在数据外泄风险，必须在路径中添加人工审批（human_approval）节点")
			}
			for _, nxt := range adj[curr] {
				if approvalSet[nxt] || visited[nxt] {
					continue
				}
				visited[nxt] = true
				queue = append(queue, nxt)
			}
		}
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
	if len(approverIDs) > 0 || len(approverRoles) > 0 {
		if actorID != "" {
			for _, allowedID := range approverIDs {
				if strings.TrimSpace(allowedID) == actorID {
					return nil
				}
			}
		}
		if callerRole != "" {
			for _, r := range approverRoles {
				if strings.EqualFold(strings.TrimSpace(r), string(callerRole)) {
					return nil
				}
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
		trigType := strings.TrimSpace(item.RunTriggerType)
		if trigType == "" {
			trigType = types.WorkflowTriggerManual
		}
		fakeRun := &types.WorkflowRun{
			ID:          item.RunID,
			WorkflowID:  item.WorkflowID,
			TenantID:    item.TenantID,
			TriggerType: trigType,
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

// WorkflowNodeDebugInput carries mock input variables and an optional unsaved node config override for `DebugRunNode`.
type WorkflowNodeDebugInput struct {
	MockInputs   map[string]any            `json:"mock_inputs"`
	MockVars     map[string]any            `json:"mock_vars,omitempty"`
	UpstreamData map[string]map[string]any `json:"upstream,omitempty"`
	NodeOverride *types.WorkflowNode       `json:"node_override,omitempty"`
}

// WorkflowNodeDebugResult is the ephemeral single-node execution result (does not pollute `workflow_runs`).
type WorkflowNodeDebugResult struct {
	NodeID     string         `json:"node_id"`
	NodeType   string         `json:"node_type"`
	Status     string         `json:"status"`
	Input      map[string]any `json:"input,omitempty"`
	Output     map[string]any `json:"output,omitempty"`
	DurationMs int64          `json:"duration_ms"`
	Error      string         `json:"error,omitempty"`
}

// DebugRunNode executes a single workflow node in an isolated 30s sandbox using mock upstream inputs
// while strictly enforcing department status, owner/admin RBAC, SSRF, and lethal-trifecta guards (Task 219 / A125).
func (s *AgentWorkflowService) DebugRunNode(
	ctx context.Context,
	tenantID uint64,
	actorID, workflowID, nodeID string,
	in WorkflowNodeDebugInput,
) (*WorkflowNodeDebugResult, error) {
	if err := s.checkDepartmentEnabled(ctx, tenantID); err != nil {
		return nil, err
	}
	runCtx, err := s.validateAndHydrateActorContext(ctx, tenantID, actorID)
	if err != nil {
		return nil, err
	}
	def, err := s.repo.GetDefinition(runCtx, tenantID, workflowID)
	if err != nil {
		return nil, err
	}
	def.Graph = normalizeWorkflowGraphHeaderRows(def.Graph)
	// Published workflows require Admin/Owner to debug-run (mirroring Delete & design.md §D3);
	// unpublished drafts allow creator or Admin/Owner.
	if def.IsPublished {
		_, role, hasRole := s.resolveCallerIdentity(runCtx, tenantID)
		if !hasRole || !s.isAdminRole(runCtx, role) {
			return nil, ErrWorkflowForbidden
		}
	} else if !s.isWorkflowOwnerOrAdmin(runCtx, tenantID, actorID, def.CreatedBy) {
		return nil, ErrWorkflowForbidden
	}

	effectiveGraph := normalizeWorkflowGraphHeaderRows(def.Graph)
	var targetNode *types.WorkflowNode
	nodeIndex := -1
	for i := range effectiveGraph.Nodes {
		if effectiveGraph.Nodes[i].ID == nodeID {
			nodeIndex = i
			cp := effectiveGraph.Nodes[i]
			targetNode = &cp
			break
		}
	}
	if targetNode == nil {
		if in.NodeOverride != nil && strings.TrimSpace(in.NodeOverride.ID) == nodeID {
			cp := *in.NodeOverride
			targetNode = &cp
			effectiveGraph.Nodes = append(append([]types.WorkflowNode(nil), effectiveGraph.Nodes...), cp)
		} else {
			return nil, fmt.Errorf("workflow node %q not found", nodeID)
		}
	} else if in.NodeOverride != nil {
		// Lock NodeOverride.Type to the stored node's Type BEFORE restoring headers so a caller
		// can never transmute an `http_request` node into `condition`/`variable` to echo secrets.
		lockedOverride := *in.NodeOverride
		lockedOverride.ID = nodeID
		lockedOverride.Type = targetNode.Type
		overrideGraph := types.WorkflowGraph{
			Nodes: []types.WorkflowNode{lockedOverride},
		}
		restored := restoreRedactedWorkflowHeaders(overrideGraph, def.Graph)
		cp := restored.Nodes[0]
		targetNode = &cp
		nodesCopy := append([]types.WorkflowNode(nil), effectiveGraph.Nodes...)
		nodesCopy[nodeIndex] = cp
		effectiveGraph.Nodes = nodesCopy
	}

	if secErr := validatePublishLethalTrifecta(effectiveGraph); secErr != nil {
		return nil, fmt.Errorf("%w: %s", ErrWorkflowValidationFailed, secErr.Error())
	}

	inputVars := make(map[string]any)
	runtimeVars := make(map[string]any)
	for k, v := range in.MockVars {
		runtimeVars[k] = v
	}
	nodeIDSet := make(map[string]struct{}, len(effectiveGraph.Nodes))
	for _, n := range effectiveGraph.Nodes {
		nodeIDSet[n.ID] = struct{}{}
	}
	for k, v := range in.MockInputs {
		if k == "vars" {
			if sub, ok := v.(map[string]any); ok {
				for vk, vv := range sub {
					runtimeVars[vk] = vv
				}
				continue
			}
		}
		if _, isNode := nodeIDSet[k]; isNode {
			if sub, ok := v.(map[string]any); ok {
				if in.UpstreamData == nil {
					in.UpstreamData = make(map[string]map[string]any)
				}
				in.UpstreamData[k] = sub
				continue
			}
		}
		inputVars[k] = v
	}

	state := newWorkflowRuntimeState(inputVars, runtimeVars)
	for upNodeID, upOut := range in.UpstreamData {
		state.SetNodeOutput(upNodeID, upOut)
	}

	started := time.Now()
	if targetNode.Type == types.WorkflowNodeHumanApproval {
		dur := time.Since(started).Milliseconds()
		out := map[string]any{
			"preview_only": true,
			"title":        getConfigString(targetNode.Config, "title", targetNode.Label),
			"status":       types.WorkflowNodeStatusWaitingApproval,
		}
		s.recordAudit(runCtx, tenantID, actorID, "workflow.node_debug_run", def.ID, map[string]any{
			"node_id": nodeID, "node_type": targetNode.Type, "status": types.WorkflowNodeStatusWaitingApproval,
		})
		return &WorkflowNodeDebugResult{
			NodeID:     nodeID,
			NodeType:   targetNode.Type,
			Status:     types.WorkflowNodeStatusWaitingApproval,
			Input:      inputVars,
			Output:     out,
			DurationMs: dur,
		}, nil
	}

	debugCtx, cancel := context.WithTimeout(runCtx, 30*time.Second)
	defer cancel()
	ec := &workflowExecContext{
		TenantID: tenantID,
		ActorID:  actorID,
		RunID:    "debug-" + uuid.NewString(),
		Trigger:  types.WorkflowTriggerManual,
		State:    state,
	}

	nodeIn, nodeOut, execErr := s.executeNode(debugCtx, ec, *targetNode)
	safeNodeIn := sanitizeWorkflowDebugMap(nodeIn)
	safeNodeOut := sanitizeWorkflowDebugMap(nodeOut)
	dur := time.Since(started).Milliseconds()
	if execErr != nil {
		s.recordAudit(runCtx, tenantID, actorID, "workflow.node_debug_run", def.ID, map[string]any{
			"node_id": nodeID, "node_type": targetNode.Type, "status": types.WorkflowNodeStatusFailed,
		})
		return &WorkflowNodeDebugResult{
			NodeID:     nodeID,
			NodeType:   targetNode.Type,
			Status:     types.WorkflowNodeStatusFailed,
			Input:      safeNodeIn,
			Output:     safeNodeOut,
			DurationMs: dur,
			Error:      execErr.Error(),
		}, nil
	}

	s.recordAudit(runCtx, tenantID, actorID, "workflow.node_debug_run", def.ID, map[string]any{
		"node_id": nodeID, "node_type": targetNode.Type, "status": types.WorkflowNodeStatusCompleted, "duration_ms": dur,
	})
	return &WorkflowNodeDebugResult{
		NodeID:     nodeID,
		NodeType:   targetNode.Type,
		Status:     types.WorkflowNodeStatusCompleted,
		Input:      safeNodeIn,
		Output:     safeNodeOut,
		DurationMs: dur,
	}, nil
}

func generateWebhookSecret() string {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return strings.ReplaceAll(uuid.NewString(), "-", "")
	}
	return "wfsec_" + hex.EncodeToString(buf)
}
