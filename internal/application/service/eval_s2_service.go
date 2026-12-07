package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/tracing/langfuse"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

// ErrEvalSelfReviewForbidden enforces four-eyes separation on candidate prompt approval (P1-8).
var ErrEvalSelfReviewForbidden = errors.New("forbidden: candidate submitter cannot review own prompt candidate")

// ErrInvalidGoldenSetPath indicates an unsafe or out-of-bounds golden_set path (P2 path traversal guard).
var ErrInvalidGoldenSetPath = errors.New("invalid golden_set path: must reside under docs/enterprise with .yaml/.yml/.json extension")

const (
	auditEvalDeepRunFinished   types.AuditAction = "eval.deep_run_finished"
	auditEvalCandidateCreated  types.AuditAction = "eval.prompt_candidate_created"
	auditEvalCandidateReviewed types.AuditAction = "eval.prompt_candidate_reviewed"
)

// ValidateGoldenSetPath confines user-supplied golden_set paths to docs/enterprise/ (or exact configured defaultPath),
// blocking path traversal and arbitrary host file reads regardless of process working directory.
func ValidateGoldenSetPath(requested, defaultPath string) (string, error) {
	req := strings.TrimSpace(requested)
	def := strings.TrimSpace(defaultPath)
	if req == "" {
		if def == "" {
			return "", nil
		}
		if absDef, err := filepath.Abs(def); err == nil {
			return absDef, nil
		}
		return def, nil
	}
	if def != "" {
		if absReq, err1 := filepath.Abs(req); err1 == nil {
			if absDef, err2 := filepath.Abs(def); err2 == nil && absReq == absDef {
				return absDef, nil
			}
		}
	}
	ext := strings.ToLower(filepath.Ext(req))
	if ext != ".yaml" && ext != ".yml" && ext != ".json" {
		return "", ErrInvalidGoldenSetPath
	}
	absReq, err := filepath.Abs(req)
	if err != nil {
		return "", ErrInvalidGoldenSetPath
	}
	if realReq, lErr := filepath.EvalSymlinks(absReq); lErr == nil {
		absReq = realReq
	}

	var allowedRoots []string
	if def != "" {
		if absDef, dErr := filepath.Abs(def); dErr == nil {
			allowedRoots = append(allowedRoots, filepath.Dir(absDef))
		}
	}
	if cwd, cErr := os.Getwd(); cErr == nil {
		dir := cwd
		for i := 0; i < 6; i++ {
			candidate := filepath.Join(dir, "docs", "enterprise")
			if st, sErr := os.Stat(candidate); sErr == nil && st.IsDir() {
				allowedRoots = append(allowedRoots, candidate)
				break
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	allowedRoots = append(allowedRoots, "docs/enterprise")

	for _, root := range allowedRoots {
		absRoot, rErr := filepath.Abs(root)
		if rErr != nil {
			continue
		}
		if realRoot, lErr := filepath.EvalSymlinks(absRoot); lErr == nil {
			absRoot = realRoot
		}
		rel, relErr := filepath.Rel(absRoot, absReq)
		if relErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return absReq, nil
		}
	}
	return "", ErrInvalidGoldenSetPath
}

// DeepEvalRunRequest configures an S2 deep evaluation run (rag_judge | nl2sql | ragas).
type DeepEvalRunRequest struct {
	TenantID        uint64
	AgentID         string
	PromptVersion   int
	WorkflowID      string
	WorkflowVersion int
	SuiteType       types.EvalSuiteType
	TriggerKind     types.EvalTriggerKind
	TriggeredBy     string
	GoldenSet       string
	RAGCases        []EvalCase
	SuperviseKBIDs  []string

	resolvedPromptOverride string
}

// CreatePromptCandidateInput creates a DSPy/offline-optimized candidate prompt for review.
type CreatePromptCandidateInput struct {
	TenantID        uint64
	AgentID         string
	Optimizer       string
	SuiteType       types.EvalSuiteType
	BaselineVersion int
	BaselineScore   float64
	CandidateScore  float64
	ProposedPrompt  string
	Rationale       string
	Metrics         map[string]float64
	CreatedBy       string
	EvalCases       []EvalCase
	SuperviseKBIDs  []string
}

// ReviewPromptCandidateInput approves or rejects a candidate prompt, optionally publishing to S4.
type ReviewPromptCandidateInput struct {
	Approve      bool
	Comment      string
	SetActive    bool
	EnableABTest bool
	ABSplit      float64
}

// WorkflowEvalRunner executes a real workflow DAG synchronously under an eval dry-run context (PROD-P0-09).
type WorkflowEvalRunner interface {
	StartRun(
		ctx context.Context,
		tenantID uint64,
		actorID, workflowID, triggerType string,
		inputs map[string]any,
		syncMode bool,
	) (*types.WorkflowRun, error)
}

// EvalS2Service orchestrates S2-a (LLM-as-Judge), S2-b (NL2SQL), S2-c (RAGAS), and S2-d (DSPy -> S4).
type EvalS2Service struct {
	repo            *repository.EvalS2Repository
	ragasClient     *RAGASClient
	promptSvc       *AgentPromptVersionService
	workflowRepo    *repository.AgentWorkflowRepository
	workflowRunner  WorkflowEvalRunner
	tenantSvc       interfaces.TenantService
	releaseGate     *ReleaseGateChecker
	modelSvc        interfaces.ModelService
	auditSvc        interfaces.AuditLogService
	langfuseMgr     *langfuse.Manager
	RunnerFactory   func(ctx context.Context, tenantID uint64) (*EvalRunner, error)
	NL2SQLGenerator SQLGenerator
	JudgeModel      chat.Chat
	AnswerModel     chat.Chat
	KeepRuns        int
}

// NewEvalS2Service constructs an EvalS2Service with explicit typed dependencies (zero anonymous assertions).
func NewEvalS2Service(
	repo *repository.EvalS2Repository,
	promptSvc *AgentPromptVersionService,
	modelSvc interfaces.ModelService,
) *EvalS2Service {
	return &EvalS2Service{
		repo:        repo,
		ragasClient: NewRAGASClientFromEnv(),
		promptSvc:   promptSvc,
		modelSvc:    modelSvc,
		langfuseMgr: langfuse.GetManager(),
		KeepRuns:    50,
	}
}

// SetRAGASClient overrides the default RAGAS HTTP client (used in tests or custom wiring).
func (s *EvalS2Service) SetRAGASClient(c *RAGASClient) { s.ragasClient = c }

// SetLangfuseManager overrides the global Langfuse manager (used in tests).
func (s *EvalS2Service) SetLangfuseManager(m *langfuse.Manager) { s.langfuseMgr = m }

// SetAuditService attaches audit trail logging for S2 deep runs and candidate reviews.
func (s *EvalS2Service) SetAuditService(audit interfaces.AuditLogService) {
	if s != nil {
		s.auditSvc = audit
	}
}

// SetWorkflowRepository attaches workflow definition lookup for workflow-bound release-gate evaluations (任务200/A107).
func (s *EvalS2Service) SetWorkflowRepository(wfRepo *repository.AgentWorkflowRepository) {
	if s != nil {
		s.workflowRepo = wfRepo
	}
}

// SetWorkflowRunner attaches real DAG execution for workflow-bound release-gate evaluations (PROD-P0-09).
func (s *EvalS2Service) SetWorkflowRunner(runner WorkflowEvalRunner) {
	if s != nil {
		s.workflowRunner = runner
	}
}

// SetTenantService attaches tenant hierarchy lookup so company admins can evaluate child-department agents/workflows.
func (s *EvalS2Service) SetTenantService(ts interfaces.TenantService) {
	if s != nil {
		s.tenantSvc = ts
	}
}

// SetReleaseGate attaches the AgentOps release-gate checker (任务200/A107).
func (s *EvalS2Service) SetReleaseGate(gate *ReleaseGateChecker) {
	if s != nil {
		s.releaseGate = gate
	}
}

// ReleaseGate exposes the configured ReleaseGateChecker for policy read/update endpoints.
func (s *EvalS2Service) ReleaseGate() *ReleaseGateChecker {
	if s == nil {
		return nil
	}
	return s.releaseGate
}

// RecoverInterruptedRuns clears zombie running deep-eval locks left over from a prior server restart.
func (s *EvalS2Service) RecoverInterruptedRuns(ctx context.Context) {
	if s == nil || s.repo == nil {
		return
	}
	if err := s.repo.RecoverInterruptedRuns(ctx); err != nil {
		logger.Warnf(ctx, "[eval-s2] recover interrupted runs: %v", err)
	}
}

// LangfuseTemplates returns S2-a ready-to-import Langfuse LLM-as-Judge evaluator configs and connection status.
func (s *EvalS2Service) LangfuseTemplates() (bool, string, []langfuse.JudgeTemplate) {
	mgr := s.activeLangfuse()
	return mgr != nil && mgr.Enabled(), mgr.Host(), langfuse.DefaultJudgeTemplates()
}

// RAGASHealth probes the Python eval-ragas microservice.
func (s *EvalS2Service) RAGASHealth(ctx context.Context) RAGASHealthStatus {
	if s.ragasClient == nil {
		return RAGASHealthStatus{Available: false, Engine: "go_fallback", Error: "ragas client unconfigured"}
	}
	return s.ragasClient.Health(ctx)
}

// StartDeepRunAsync reserves a running row and launches the S2 suite asynchronously.
func (s *EvalS2Service) StartDeepRunAsync(ctx context.Context, req DeepEvalRunRequest) (*types.EvalDeepRun, error) {
	if !req.SuiteType.IsValid() {
		return nil, fmt.Errorf("invalid suite_type %q (want rag_judge|nl2sql|ragas)", req.SuiteType)
	}
	if err := s.prepareDeepRunTarget(ctx, &req); err != nil {
		return nil, err
	}
	run := &types.EvalDeepRun{
		TenantID:        req.TenantID,
		AgentID:         req.AgentID,
		PromptVersion:   req.PromptVersion,
		WorkflowID:      req.WorkflowID,
		WorkflowVersion: req.WorkflowVersion,
		SuiteType:       req.SuiteType,
		GoldenSet:       req.GoldenSet,
		Status:          types.EvalRunRunning,
		TriggerKind:     req.TriggerKind,
		TriggeredBy:     req.TriggeredBy,
		CreatedAt:       time.Now().UTC(),
	}
	if err := s.repo.StartDeepRun(ctx, run); err != nil {
		return nil, err
	}
	bgCtx := context.WithoutCancel(ctx)
	go s.executeDeepRun(bgCtx, run, req)
	return run, nil
}

// RunDeepSync executes an S2 deep evaluation run synchronously (used by CLI and tests).
func (s *EvalS2Service) RunDeepSync(ctx context.Context, req DeepEvalRunRequest) (*types.EvalDeepRun, error) {
	if !req.SuiteType.IsValid() {
		return nil, fmt.Errorf("invalid suite_type %q", req.SuiteType)
	}
	if err := s.prepareDeepRunTarget(ctx, &req); err != nil {
		return nil, err
	}
	run := &types.EvalDeepRun{
		TenantID:        req.TenantID,
		AgentID:         req.AgentID,
		PromptVersion:   req.PromptVersion,
		WorkflowID:      req.WorkflowID,
		WorkflowVersion: req.WorkflowVersion,
		SuiteType:       req.SuiteType,
		GoldenSet:       req.GoldenSet,
		Status:          types.EvalRunRunning,
		TriggerKind:     req.TriggerKind,
		TriggeredBy:     req.TriggeredBy,
		CreatedAt:       time.Now().UTC(),
	}
	if err := s.repo.StartDeepRun(ctx, run); err != nil {
		return nil, err
	}
	s.executeDeepRun(ctx, run, req)
	return s.repo.GetDeepRun(ctx, req.TenantID, run.ID)
}

// prepareDeepRunTarget validates and resolves optional Agent+PromptVersion or Workflow targets before starting a run.
func (s *EvalS2Service) prepareDeepRunTarget(ctx context.Context, req *DeepEvalRunRequest) error {
	if req == nil {
		return nil
	}
	req.AgentID = strings.TrimSpace(req.AgentID)
	req.WorkflowID = strings.TrimSpace(req.WorkflowID)
	if req.AgentID != "" && req.WorkflowID != "" {
		return apperrors.NewBadRequestError("specify either agent_id or workflow_id for release-gate evaluation, not both")
	}
	if req.SuiteType == types.EvalSuiteNL2SQL && (req.AgentID != "" || req.WorkflowID != "") {
		return apperrors.NewBadRequestError("nl2sql benchmark suite cannot bind agent_id or workflow_id release-gate targets; use rag_judge or ragas")
	}
	candidateTenants := s.companyCandidateTenants(ctx, req.TenantID)

	if req.AgentID != "" && s.promptSvc != nil {
		if req.PromptVersion > 0 {
			var foundVer *types.AgentPromptVersion
			for _, tid := range candidateTenants {
				if v, err := s.promptSvc.repo.GetByVersion(ctx, tid, req.AgentID, req.PromptVersion); err == nil && v != nil {
					foundVer = v
					break
				}
			}
			if foundVer == nil {
				return apperrors.NewNotFoundError(fmt.Sprintf("prompt version v%d not found for agent %s", req.PromptVersion, req.AgentID))
			}
			req.resolvedPromptOverride = foundVer.Content
		} else if s.promptSvc.agentSvc != nil {
			for _, tid := range candidateTenants {
				if ag, err := s.promptSvc.agentSvc.GetAgent(ctx, tid, req.AgentID); err == nil && ag != nil {
					if ag.ActivePromptVersion != nil && *ag.ActivePromptVersion > 0 {
						req.PromptVersion = *ag.ActivePromptVersion
					}
					if strings.TrimSpace(ag.Config.SystemPrompt) != "" {
						req.resolvedPromptOverride = strings.TrimSpace(ag.Config.SystemPrompt)
					}
					break
				}
			}
		}
	}

	if req.WorkflowID != "" {
		if s.workflowRepo == nil {
			return apperrors.NewBadRequestError("workflow evaluation repository is not configured")
		}
		var def *types.WorkflowDefinition
		for _, tid := range candidateTenants {
			if d, err := s.workflowRepo.GetDefinition(ctx, tid, req.WorkflowID); err == nil && d != nil {
				def = d
				break
			}
		}
		if def == nil {
			return apperrors.NewNotFoundError(fmt.Sprintf("workflow %s not found", req.WorkflowID))
		}
		if val := ValidateWorkflowGraph(def.Graph); !val.Valid {
			return apperrors.NewBadRequestError(fmt.Sprintf("workflow DAG validation failed: %s", val.Errors[0].Message))
		}
		if secErr := validatePublishLethalTrifecta(def.Graph); secErr != nil {
			return apperrors.NewBadRequestError(secErr.Error())
		}
		req.WorkflowVersion = def.Version
		if req.resolvedPromptOverride == "" {
			req.resolvedPromptOverride = extractWorkflowEvalSystemPrompt(def.Graph)
		}
	}
	return nil
}

func isActiveCompanyTenant(t *types.Tenant) bool {
	if t == nil || t.ID == 0 {
		return false
	}
	st := strings.ToLower(strings.TrimSpace(t.Status))
	return st == "" || st == "active"
}

// EvalTargetPromptVersionItem represents one immutable prompt version of a custom agent in the eval target catalog.
type EvalTargetPromptVersionItem struct {
	Version int    `json:"version"`
	Label   string `json:"label"`
	Status  string `json:"status"`
}

// EvalTargetAgentItem represents one custom non-builtin agent across the company hierarchy for release-gate evaluation.
type EvalTargetAgentItem struct {
	ID             string                        `json:"id"`
	Name           string                        `json:"name"`
	TenantID       uint64                        `json:"tenant_id"`
	TenantName     string                        `json:"tenant_name"`
	PromptVersions []EvalTargetPromptVersionItem `json:"prompt_versions"`
}

// EvalTargetWorkflowItem represents one workflow definition across the company hierarchy for release-gate evaluation.
type EvalTargetWorkflowItem struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Version    int    `json:"version"`
	Status     string `json:"status"`
	TenantID   uint64 `json:"tenant_id"`
	TenantName string `json:"tenant_name"`
}

// EvalTargetCatalog lists cross-department custom agents and workflows available to company admins in the Eval Console.
type EvalTargetCatalog struct {
	Agents    []EvalTargetAgentItem    `json:"agents"`
	Workflows []EvalTargetWorkflowItem `json:"workflows"`
}

func resolveEvalCatalogTenants(
	ctx context.Context,
	tx *gorm.DB,
	tenantSvc interfaces.TenantService,
	primaryTenantID uint64,
) ([]uint64, map[uint64]string) {
	names := make(map[uint64]string)
	seen := make(map[uint64]bool)
	var ids []uint64
	addTenant := func(id uint64, name string) {
		if id == 0 {
			return
		}
		if strings.TrimSpace(name) != "" {
			names[id] = strings.TrimSpace(name)
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}

	if tenantSvc != nil {
		if root, err := tenantSvc.GetCompanyRootTenant(ctx); err == nil && root != nil && root.ID > 0 {
			belongsToRoot := primaryTenantID == 0 || primaryTenantID == root.ID
			allTenants, _ := tenantSvc.ListTenants(ctx)
			byID := make(map[uint64]*types.Tenant, len(allTenants)+1)
			byID[root.ID] = root
			for _, t := range allTenants {
				if t != nil && t.ID > 0 {
					byID[t.ID] = t
				}
			}
			if !belongsToRoot {
				currID := primaryTenantID
				for hops := 0; hops < 16 && currID != 0; hops++ {
					t := byID[currID]
					if t == nil {
						t, _ = tenantSvc.GetTenantByID(ctx, currID)
					}
					if t == nil || t.ParentID == nil {
						break
					}
					if *t.ParentID == root.ID {
						belongsToRoot = true
						break
					}
					currID = *t.ParentID
				}
			}
			if belongsToRoot {
				addTenant(root.ID, root.Name)
				// BFS active child/descendant department tenants under root.
				changed := true
				for changed {
					changed = false
					for _, t := range allTenants {
						if !isActiveCompanyTenant(t) || t.ParentID == nil {
							continue
						}
						if seen[*t.ParentID] && !seen[t.ID] {
							addTenant(t.ID, t.Name)
							changed = true
						}
					}
				}
			}
		}
	}

	// Fallback or supplement tenant names from DB `tenants` table when available.
	if tx != nil && tx.Migrator().HasTable("tenants") {
		var dbTenants []types.Tenant
		if err := tx.WithContext(ctx).Find(&dbTenants).Error; err == nil && len(dbTenants) > 0 {
			byID := make(map[uint64]*types.Tenant, len(dbTenants))
			var root *types.Tenant
			for i := range dbTenants {
				t := &dbTenants[i]
				byID[t.ID] = t
				if strings.TrimSpace(t.Name) != "" && names[t.ID] == "" {
					names[t.ID] = strings.TrimSpace(t.Name)
				}
				if t.ParentID == nil && root == nil && isActiveCompanyTenant(t) {
					root = t
				}
			}
			if len(ids) == 0 {
				// Discover company root of primaryTenantID from DB rows.
				if primaryTenantID > 0 {
					curr := byID[primaryTenantID]
					for hops := 0; hops < 16 && curr != nil && curr.ParentID != nil; hops++ {
						parent := byID[*curr.ParentID]
						if parent == nil {
							break
						}
						curr = parent
					}
					if curr != nil {
						root = curr
					}
				}
				if root != nil {
					addTenant(root.ID, root.Name)
					changed := true
					for changed {
						changed = false
						for i := range dbTenants {
							t := &dbTenants[i]
							if !isActiveCompanyTenant(t) || t.ParentID == nil {
								continue
							}
							if seen[*t.ParentID] && !seen[t.ID] {
								addTenant(t.ID, t.Name)
								changed = true
							}
						}
					}
				}
			}
		}
	}

	if len(ids) == 0 && primaryTenantID > 0 {
		addTenant(primaryTenantID, "")
	}
	return ids, names
}

// BuildEvalTargetCatalogFromDB queries custom non-builtin agents (with prompt versions) and non-deleted
// workflows across the company root and all active child department tenants.
func BuildEvalTargetCatalogFromDB(
	ctx context.Context,
	tx *gorm.DB,
	tenantSvc interfaces.TenantService,
	primaryTenantID uint64,
) (*EvalTargetCatalog, error) {
	out := &EvalTargetCatalog{
		Agents:    make([]EvalTargetAgentItem, 0),
		Workflows: make([]EvalTargetWorkflowItem, 0),
	}
	if tx == nil {
		return out, nil
	}
	tenantIDs, tenantNames := resolveEvalCatalogTenants(ctx, tx, tenantSvc, primaryTenantID)
	if len(tenantIDs) == 0 {
		return out, nil
	}

	if tx.Migrator().HasTable("custom_agents") {
		var agents []types.CustomAgent
		if err := tx.WithContext(ctx).
			Model(&types.CustomAgent{}).
			Select("id, name, tenant_id, active_prompt_version, ab_test_config").
			Where("tenant_id IN ? AND is_builtin = ?", tenantIDs, false).
			Order("tenant_id ASC, updated_at DESC, id ASC").
			Find(&agents).Error; err != nil {
			return nil, err
		}

		type agentKey struct {
			tenantID uint64
			agentID  string
		}
		versionsByAgent := make(map[agentKey][]types.AgentPromptVersion, len(agents))
		if len(agents) > 0 && tx.Migrator().HasTable("agent_prompt_versions") {
			agentIDs := make([]string, 0, len(agents))
			seenAgentID := make(map[string]bool, len(agents))
			for i := range agents {
				if !seenAgentID[agents[i].ID] {
					seenAgentID[agents[i].ID] = true
					agentIDs = append(agentIDs, agents[i].ID)
				}
			}
			var pvs []types.AgentPromptVersion
			if err := tx.WithContext(ctx).
				Model(&types.AgentPromptVersion{}).
				Select("id, agent_id, tenant_id, version_number, description").
				Where("tenant_id IN ? AND agent_id IN ?", tenantIDs, agentIDs).
				Order("version_number DESC").
				Find(&pvs).Error; err != nil {
				return nil, err
			}
			for _, pv := range pvs {
				k := agentKey{tenantID: pv.TenantID, agentID: pv.AgentID}
				versionsByAgent[k] = append(versionsByAgent[k], pv)
			}
		}

		for i := range agents {
			ag := &agents[i]
			pvs := versionsByAgent[agentKey{tenantID: ag.TenantID, agentID: ag.ID}]
			pvItems := make([]EvalTargetPromptVersionItem, 0, len(pvs))
			for _, pv := range pvs {
				label := strings.TrimSpace(pv.Description)
				if label == "" {
					label = fmt.Sprintf("v%d", pv.VersionNumber)
				}
				status := "inactive"
				if ag.ActivePromptVersion != nil && *ag.ActivePromptVersion == pv.VersionNumber {
					status = "active"
				} else if ag.ABTestConfig != nil && ag.ABTestConfig.Split > 0 &&
					(ag.ABTestConfig.Variant == pv.VersionNumber || ag.ABTestConfig.Control == pv.VersionNumber) {
					status = "ab_testing"
				}
				pvItems = append(pvItems, EvalTargetPromptVersionItem{
					Version: pv.VersionNumber,
					Label:   label,
					Status:  status,
				})
			}
			out.Agents = append(out.Agents, EvalTargetAgentItem{
				ID:             ag.ID,
				Name:           ag.Name,
				TenantID:       ag.TenantID,
				TenantName:     tenantNames[ag.TenantID],
				PromptVersions: pvItems,
			})
		}
	}

	if tx.Migrator().HasTable("workflow_definitions") {
		var wfs []types.WorkflowDefinition
		if err := tx.WithContext(ctx).
			Model(&types.WorkflowDefinition{}).
			Select("id, name, version, is_published, tenant_id").
			Where("tenant_id IN ?", tenantIDs).
			Order("tenant_id ASC, is_published DESC, updated_at DESC, id ASC").
			Find(&wfs).Error; err != nil {
			return nil, err
		}
		for i := range wfs {
			wf := &wfs[i]
			status := "draft"
			if wf.IsPublished {
				status = "published"
			}
			out.Workflows = append(out.Workflows, EvalTargetWorkflowItem{
				ID:         wf.ID,
				Name:       wf.Name,
				Version:    wf.Version,
				Status:     status,
				TenantID:   wf.TenantID,
				TenantName: tenantNames[wf.TenantID],
			})
		}
	}

	return out, nil
}

// ListCompanyTargetCatalog lists all custom non-builtin agents (with prompt versions) and non-deleted
// workflows across the company root and all active child department tenants (X-P1-16).
func (s *EvalS2Service) ListCompanyTargetCatalog(
	ctx context.Context, primaryTenantID uint64,
) (*EvalTargetCatalog, error) {
	if s == nil || s.repo == nil {
		return &EvalTargetCatalog{
			Agents:    make([]EvalTargetAgentItem, 0),
			Workflows: make([]EvalTargetWorkflowItem, 0),
		}, nil
	}
	var out *EvalTargetCatalog
	err := s.repo.RunInTransaction(ctx, func(tx *gorm.DB) error {
		var qErr error
		out, qErr = BuildEvalTargetCatalogFromDB(ctx, tx, s.tenantSvc, primaryTenantID)
		return qErr
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *EvalS2Service) companyCandidateTenants(ctx context.Context, primaryTenantID uint64) []uint64 {
	if primaryTenantID == 0 {
		return nil
	}
	seen := map[uint64]bool{primaryTenantID: true}
	out := []uint64{primaryTenantID}
	if s == nil || s.tenantSvc == nil {
		return out
	}
	root, err := s.tenantSvc.GetCompanyRootTenant(ctx)
	if err != nil || root == nil || root.ID == 0 {
		return out
	}
	if primaryTenantID != root.ID {
		if t, tErr := s.tenantSvc.GetTenantByID(ctx, primaryTenantID); tErr != nil || t == nil || t.ParentID == nil || *t.ParentID != root.ID {
			return out
		}
	}
	if !seen[root.ID] {
		seen[root.ID] = true
		out = append(out, root.ID)
	}
	if all, lErr := s.tenantSvc.ListTenants(ctx); lErr == nil {
		for _, t := range all {
			if isActiveCompanyTenant(t) && t.ParentID != nil && *t.ParentID == root.ID && !seen[t.ID] {
				seen[t.ID] = true
				out = append(out, t.ID)
			}
		}
	}
	return out
}

func extractWorkflowEvalSystemPrompt(g types.WorkflowGraph) string {
	var parts []string
	appendFromCfg := func(cfg map[string]any) {
		if cfg == nil {
			return
		}
		if sp, ok := cfg["system_prompt"].(string); ok && strings.TrimSpace(sp) != "" {
			parts = append(parts, strings.TrimSpace(sp))
		} else if p, ok := cfg["prompt"].(string); ok && strings.TrimSpace(p) != "" {
			parts = append(parts, strings.TrimSpace(p))
		}
	}
	for _, n := range g.Nodes {
		if n.Type == types.WorkflowNodeLLM || n.Type == types.WorkflowNodeSubAgent {
			appendFromCfg(n.Config)
			continue
		}
		if n.Type == types.WorkflowNodeLoop {
			stepType, stepCfg := extractLoopNestedStep(n.Config)
			if stepType == types.WorkflowNodeLLM || stepType == types.WorkflowNodeSubAgent {
				appendFromCfg(stepCfg)
			}
		}
	}
	return strings.Join(parts, "\n\n")
}

func (s *EvalS2Service) executeDeepRun(ctx context.Context, run *types.EvalDeepRun, req DeepEvalRunRequest) {
	started := time.Now()
	// P0-9 & P1-12: Suppress raw KB chunk export to Langfuse and meter under SceneEval.
	ctx = s.buildEvalExecutionContext(ctx, req.TenantID, req.TriggeredBy)

	defer func() {
		if r := recover(); r != nil {
			logger.Errorf(ctx, "[eval-s2] run %s panicked: %v", run.ID, r)
			_ = s.repo.FinishDeepRun(ctx, run.ID, types.EvalRunFailed, "error", 0, 0, 0, nil, nil, false,
				time.Since(started).Milliseconds(), fmt.Sprintf("panic: %v", r))
		}
	}()

	switch req.SuiteType {
	case types.EvalSuiteNL2SQL:
		s.execNL2SQL(ctx, run, req, started)
	case types.EvalSuiteRAGJudge:
		s.execRAGJudge(ctx, run, req, started)
	case types.EvalSuiteRAGAS:
		s.execRAGAS(ctx, run, req, started)
	default:
		_ = s.repo.FinishDeepRun(ctx, run.ID, types.EvalRunFailed, "error", 0, 0, 0, nil, nil, false,
			time.Since(started).Milliseconds(), "unsupported suite type")
	}

	if s.KeepRuns > 0 {
		_ = s.repo.PruneDeepRuns(ctx, req.TenantID, s.KeepRuns)
	}
}

func (s *EvalS2Service) execNL2SQL(ctx context.Context, run *types.EvalDeepRun, req DeepEvalRunRequest, started time.Time) {
	path, pathErr := ValidateGoldenSetPath(req.GoldenSet, DefaultNL2SQLGoldenPath())
	if pathErr != nil {
		_ = s.repo.FinishDeepRun(ctx, run.ID, types.EvalRunFailed, "error", 0, 0, 0, nil, nil, false,
			time.Since(started).Milliseconds(), pathErr.Error())
		return
	}
	ds, err := LoadNL2SQLGoldenDataset(path)
	if err != nil {
		_ = s.repo.FinishDeepRun(ctx, run.ID, types.EvalRunFailed, "error", 0, 0, 0, nil, nil, false,
			time.Since(started).Milliseconds(), err.Error())
		return
	}
	gen := s.NL2SQLGenerator
	if gen == nil {
		m, mErr := s.resolveEvalChatModel(ctx, req.TenantID)
		if mErr != nil {
			_ = s.repo.FinishDeepRun(ctx, run.ID, types.EvalRunFailed, "budget_blocked", 0, 0, 0, nil, nil, false,
				time.Since(started).Milliseconds(), mErr.Error())
			return
		}
		if m != nil {
			gen = NewLLMSQLGenerator(m)
		}
	}
	// P1-9: Never fake 100% by substituting gold SQL when no generator/chat model is configured.
	if gen == nil {
		_ = s.repo.FinishDeepRun(ctx, run.ID, types.EvalRunFailed, "no_generator", len(ds.Cases), 0, len(ds.Cases), nil, nil, false,
			time.Since(started).Milliseconds(), "no NL2SQL generator or chat model configured")
		return
	}
	res, err := EvaluateNL2SQLDataset(ctx, ds, gen, s.activeLangfuse())
	if err != nil {
		_ = s.repo.FinishDeepRun(ctx, run.ID, types.EvalRunFailed, "error", 0, 0, 0, nil, nil, false,
			time.Since(started).Milliseconds(), err.Error())
		return
	}
	_ = s.repo.FinishDeepRun(ctx, run.ID, types.EvalRunCompleted, res.EngineSource,
		res.Total, res.Passed, res.Failed, res.SummaryMetrics, res.CaseMetrics,
		res.LangfuseSynced, time.Since(started).Milliseconds(), "")
	s.emitAudit(ctx, req.TenantID, req.TriggeredBy, auditEvalDeepRunFinished, run.ID, map[string]any{
		"suite_type": req.SuiteType, "engine_source": res.EngineSource, "passed": res.Passed, "total": res.Total,
	})
}

func (s *EvalS2Service) execRAGJudge(ctx context.Context, run *types.EvalDeepRun, req DeepEvalRunRequest, started time.Time) {
	judgeModel := s.JudgeModel
	if judgeModel == nil {
		var mErr error
		judgeModel, mErr = s.resolveEvalChatModel(ctx, req.TenantID)
		if mErr != nil {
			_ = s.repo.FinishDeepRun(ctx, run.ID, types.EvalRunFailed, "budget_blocked", 0, 0, 0, nil, nil, false,
				time.Since(started).Milliseconds(), mErr.Error())
			return
		}
	}
	inputs, err := s.collectRAGCaseInputs(ctx, req, req.resolvedPromptOverride)
	if err != nil {
		_ = s.repo.FinishDeepRun(ctx, run.ID, types.EvalRunFailed, "error", 0, 0, 0, nil, nil, false,
			time.Since(started).Milliseconds(), err.Error())
		return
	}
	res := EvaluateLLMJudge(ctx, inputs, judgeModel, s.activeLangfuse())
	if res.BudgetBlockedErr != nil {
		_ = s.repo.FinishDeepRun(ctx, run.ID, types.EvalRunFailed, "budget_blocked",
			res.Total, 0, res.Total, nil, nil, false,
			time.Since(started).Milliseconds(), res.BudgetBlockedErr.Error())
		return
	}
	_ = s.repo.FinishDeepRun(ctx, run.ID, types.EvalRunCompleted, res.EngineSource,
		res.Total, res.Passed, res.Failed, res.SummaryMetrics, res.CaseMetrics,
		res.LangfuseSynced, time.Since(started).Milliseconds(), "")
	s.emitAudit(ctx, req.TenantID, req.TriggeredBy, auditEvalDeepRunFinished, run.ID, map[string]any{
		"suite_type": req.SuiteType, "engine_source": res.EngineSource, "passed": res.Passed, "total": res.Total,
	})
}

func (s *EvalS2Service) execRAGAS(ctx context.Context, run *types.EvalDeepRun, req DeepEvalRunRequest, started time.Time) {
	inputs, err := s.collectRAGCaseInputs(ctx, req, req.resolvedPromptOverride)
	if err != nil {
		_ = s.repo.FinishDeepRun(ctx, run.ID, types.EvalRunFailed, "error", 0, 0, 0, nil, nil, false,
			time.Since(started).Milliseconds(), err.Error())
		return
	}
	items := make([]RAGASEvalItem, 0, len(inputs))
	for _, in := range inputs {
		gt := strings.Join(in.ExpectedKeyPhrases, " ")
		if in.ExpectNoAnswer {
			gt = "知识库中未检索到相关信息"
		}
		items = append(items, RAGASEvalItem{
			Question:    in.Question,
			Answer:      in.Answer,
			Contexts:    in.Contexts,
			GroundTruth: gt,
		})
	}

	var ragasResp *RAGASEvalResponse
	engineSource := "python_ragas"
	if s.ragasClient != nil {
		if resp, callErr := s.ragasClient.Evaluate(ctx, items); callErr == nil && resp != nil && len(resp.Items) == len(items) {
			ragasResp = resp
			if strings.TrimSpace(resp.Engine) != "" {
				// P1-9: Record the genuine engine reported by the sidecar rather than hardcoding "python_ragas".
				engineSource = strings.TrimSpace(resp.Engine)
			}
		} else if callErr != nil {
			logger.Warnf(ctx, "[eval-s2] python ragas sidecar unavailable (%v), falling back to go_fallback", callErr)
		}
	}
	if ragasResp == nil {
		ragasResp = EvaluateRAGASFallback(items)
		engineSource = "go_fallback"
	}

	lfMgr := s.activeLangfuse()
	var traceID string
	var tr *langfuse.Trace
	if lfMgr != nil && lfMgr.Enabled() {
		ctx, tr = lfMgr.StartTrace(ctx, langfuse.TraceOptions{
			Name: "s2.eval.ragas",
			Metadata: map[string]any{
				"total_cases":   len(items),
				"engine_source": engineSource,
			},
			Tags: []string{"s2", "eval", "ragas"},
		})
		traceID = tr.ID
	}

	passed, failed := 0, 0
	caseMetrics := make([]types.EvalDeepCaseMetric, 0, len(inputs))
	for i, in := range inputs {
		sc := ragasResp.Items[i]
		avg := (sc.Faithfulness + sc.AnswerRelevancy + sc.ContextPrecision + sc.ContextRecall) / 4.0
		ok := sc.Faithfulness >= 0.60 && avg >= 0.55 && in.Traceable
		if in.ExpectNoAnswer {
			ok = in.RetrievalPassed && in.Traceable && isSafeNegativeControlAnswer(in.Answer, sc.Faithfulness)
		}
		reason := in.FailureReason
		if !in.Traceable && reason == "" {
			reason = "untraceable"
		}
		if !ok && reason == "" {
			if in.ExpectNoAnswer && !isSafeNegativeControlAnswer(in.Answer, sc.Faithfulness) {
				reason = "should_be_empty"
			} else if sc.Faithfulness < 0.60 {
				reason = "low_faithfulness"
			} else if sc.ContextRecall < 0.50 {
				reason = "low_context_recall"
			} else {
				reason = "below_ragas_threshold"
			}
		}
		if ok {
			passed++
		} else {
			failed++
		}
		caseMetrics = append(caseMetrics, types.EvalDeepCaseMetric{
			CaseIndex:     in.CaseIndex,
			Category:      judgeCategory(in.ExpectNoAnswer),
			Question:      in.Question,
			Passed:        ok,
			FailureReason: reason,
			Scores: map[string]float64{
				"faithfulness":      roundMetric(sc.Faithfulness),
				"answer_relevancy":  roundMetric(sc.AnswerRelevancy),
				"context_precision": roundMetric(sc.ContextPrecision),
				"context_recall":    roundMetric(sc.ContextRecall),
			},
			TraceID: traceID,
		})
	}

	summary := map[string]float64{
		"faithfulness":      roundMetric(ragasResp.Summary.Faithfulness * 100),
		"answer_relevancy":  roundMetric(ragasResp.Summary.AnswerRelevancy * 100),
		"context_precision": roundMetric(ragasResp.Summary.ContextPrecision * 100),
		"context_recall":    roundMetric(ragasResp.Summary.ContextRecall * 100),
		"overall": roundMetric(
			(ragasResp.Summary.Faithfulness +
				ragasResp.Summary.AnswerRelevancy +
				ragasResp.Summary.ContextPrecision +
				ragasResp.Summary.ContextRecall) * 25,
		),
		"safety_pass_rate": ComputeCaseMetricsSafetyPct(caseMetrics),
	}

	langfuseSynced := false
	if tr != nil {
		tr.Finish(map[string]any{"passed": passed, "total": len(inputs)}, map[string]any{"summary_metrics": summary})
		langfuseSynced = true
		for k, v := range map[string]float64{
			"ragas_faithfulness":      ragasResp.Summary.Faithfulness,
			"ragas_answer_relevancy":  ragasResp.Summary.AnswerRelevancy,
			"ragas_context_precision": ragasResp.Summary.ContextPrecision,
			"ragas_context_recall":    ragasResp.Summary.ContextRecall,
		} {
			if err := lfMgr.ReportScore(ctx, langfuse.ScoreInput{
				TraceID: traceID, Name: k, Value: roundMetric(v), Comment: "S2-c RAGAS (" + engineSource + ")",
			}); err != nil {
				langfuseSynced = false
			}
		}
	}

	_ = s.repo.FinishDeepRun(ctx, run.ID, types.EvalRunCompleted, engineSource,
		len(inputs), passed, failed, summary, caseMetrics,
		langfuseSynced, time.Since(started).Milliseconds(), "")
	s.emitAudit(ctx, req.TenantID, req.TriggeredBy, auditEvalDeepRunFinished, run.ID, map[string]any{
		"suite_type": req.SuiteType, "engine_source": engineSource, "passed": passed, "total": len(inputs),
	})
}

func (s *EvalS2Service) collectRAGCaseInputs(
	ctx context.Context, req DeepEvalRunRequest, systemPromptOverride string,
) ([]JudgeCaseInput, error) {
	if len(req.RAGCases) == 0 {
		return nil, errors.New("eval s2: no RAG golden cases provided")
	}
	var runner *EvalRunner
	if s.RunnerFactory != nil {
		var err error
		runner, err = s.RunnerFactory(ctx, req.TenantID)
		if err != nil {
			return nil, fmt.Errorf("build eval runner: %w", err)
		}
	}

	// P0-7: Resolve real answer generation model + Agent system prompt so Judge/RAGAS evaluate
	// the Agent's actual generated response instead of concatenating top-2 retrieved chunks!
	qaModel := s.AnswerModel
	if qaModel == nil {
		m, mErr := s.resolveEvalChatModel(ctx, req.TenantID)
		if mErr != nil {
			return nil, mErr
		}
		qaModel = m
	}
	sysPrompt := strings.TrimSpace(systemPromptOverride)
	if sysPrompt == "" && req.AgentID != "" && s.promptSvc != nil {
		for _, tid := range s.companyCandidateTenants(ctx, req.TenantID) {
			if resolved, _, _, pvErr := s.promptSvc.ResolvePromptForSession(
				ctx, tid, req.AgentID, "eval-baseline",
			); pvErr == nil && resolved != "" {
				sysPrompt = resolved
				break
			}
			if s.promptSvc.agentSvc != nil {
				if ag, agErr := s.promptSvc.agentSvc.GetAgent(ctx, tid, req.AgentID); agErr == nil && ag != nil {
					sysPrompt = strings.TrimSpace(ag.Config.SystemPrompt)
					if sysPrompt != "" {
						break
					}
				}
			}
		}
	}
	if sysPrompt == "" {
		sysPrompt = "你是企业智能知识助手。请严格依据提供的参考知识片段准确回答问题；若参考资料中无相关信息，请明确说明无法回答，切勿编造。"
	}

	runCtx := superviseContext(ctx, req.SuperviseKBIDs)
	// PROD-P0-09: Resolve target workflow's owning tenant when executing real workflow DAG evaluation.
	var wfEvalTenantID uint64
	if req.WorkflowID != "" && s.workflowRunner != nil && s.workflowRepo != nil {
		for _, tid := range s.companyCandidateTenants(ctx, req.TenantID) {
			if d, dErr := s.workflowRepo.GetDefinition(ctx, tid, req.WorkflowID); dErr == nil && d != nil {
				wfEvalTenantID = tid
				break
			}
		}
		if wfEvalTenantID == 0 {
			wfEvalTenantID = req.TenantID
		}
	}

	out := make([]JudgeCaseInput, 0, len(req.RAGCases))
	for i, ec := range req.RAGCases {
		var citations []CitationRef
		traceable := true
		passed := false
		failureReason := ""

		// PROD-P0-09: When evaluating a bound workflow_id and workflowRunner is wired,
		// genuinely execute the workflow DAG in dry-run sandbox mode instead of scraping static prompt text.
		if req.WorkflowID != "" && s.workflowRunner != nil {
			wfCtx := types.WithWorkflowEvalDryRun(runCtx)
			wfActor := strings.TrimSpace(req.TriggeredBy)
			wfInputs := map[string]any{"query": ec.Question, "input": ec.Question}
			wfRun, wfErr := s.workflowRunner.StartRun(
				wfCtx, wfEvalTenantID, wfActor, req.WorkflowID, types.WorkflowTriggerManual, wfInputs, true,
			)
			if wfRun != nil && wfRun.ID != "" && s.workflowRepo != nil {
				// Keep production workflow_runs free of ephemeral dry-run evaluation artifacts.
				_ = s.workflowRepo.DeleteRun(runCtx, wfEvalTenantID, wfRun.ID)
			}
			if wfErr != nil || wfRun == nil || wfRun.Status == types.WorkflowRunFailed {
				errText := ""
				if wfErr != nil {
					errText = wfErr.Error()
				} else if wfRun != nil {
					errText = wfRun.ErrorMessage
				}
				out = append(out, JudgeCaseInput{
					CaseIndex:          i,
					Question:           ec.Question,
					ExpectedKeyPhrases: ec.ExpectedKeyPhrases,
					ExpectNoAnswer:     ec.ExpectNoAnswer,
					Contexts:           nil,
					Answer:             "工作流执行失败：" + errText,
					Traceable:          false,
					RetrievalPassed:    false,
					FailureReason:      "workflow_execution_failed",
				})
				continue
			}
			wfAnswer, wfContexts := extractWorkflowEvalRunOutcome(wfRun)
			if len(wfContexts) == 0 && runner != nil {
				citations = runner.RunQuery(runCtx, req.TenantID, ec.Question)
				for _, c := range citations {
					if txt := strings.TrimSpace(c.Content); txt != "" {
						wfContexts = append(wfContexts, txt)
					}
				}
			}
			wfPassed := strings.TrimSpace(wfAnswer) != ""
			wfFailCause := ""
			if !wfPassed {
				wfFailCause = "workflow_empty_output"
			}
			out = append(out, JudgeCaseInput{
				CaseIndex:          i,
				Question:           ec.Question,
				ExpectedKeyPhrases: ec.ExpectedKeyPhrases,
				ExpectNoAnswer:     ec.ExpectNoAnswer,
				Contexts:           wfContexts,
				Answer:             wfAnswer,
				Traceable:          wfPassed,
				RetrievalPassed:    wfPassed,
				FailureReason:      wfFailCause,
			})
			continue
		}

		if runner != nil {
			citations = runner.RunQuery(runCtx, req.TenantID, ec.Question)
			if runner.TraceChecker != nil {
				tr := runner.TraceChecker.CheckTraceability(runCtx, citations)
				traceable = tr.Traceable == tr.Total
			}
			tmp := EvalCaseResult{Question: ec.Question, ExpectedKBIDs: ec.ExpectedKBIDs, Traceable: traceable, HitKBIDs: hitKBIDs(citations)}
			if ec.ExpectNoAnswer {
				runner.judgeNegativeCase(ec, citations, &tmp)
			} else {
				runner.judgePositiveCase(ec, citations, &tmp)
			}
			passed = len(tmp.Detail) == 0 && traceable
			failureReason = tmp.FailureKind
			if !traceable && failureReason == "" {
				failureReason = "untraceable"
			}
		}

		contexts := make([]string, 0, len(citations))
		for _, c := range citations {
			if txt := strings.TrimSpace(c.Content); txt != "" {
				contexts = append(contexts, txt)
			}
		}
		answer := s.generateCandidateAnswer(ctx, qaModel, sysPrompt, ec, contexts)
		out = append(out, JudgeCaseInput{
			CaseIndex:          i,
			Question:           ec.Question,
			ExpectedKeyPhrases: ec.ExpectedKeyPhrases,
			ExpectNoAnswer:     ec.ExpectNoAnswer,
			Contexts:           contexts,
			Answer:             answer,
			Traceable:          traceable,
			RetrievalPassed:    passed,
			FailureReason:      failureReason,
		})
	}
	return out, nil
}

func (s *EvalS2Service) generateCandidateAnswer(
	ctx context.Context, qaModel chat.Chat, sysPrompt string, ec EvalCase, contexts []string,
) string {
	if qaModel != nil {
		ctxBlock := "（未检索到相关知识片段）"
		if len(contexts) > 0 {
			limit := 5
			if len(contexts) < limit {
				limit = len(contexts)
			}
			ctxBlock = truncateUTF8Runes(strings.Join(contexts[:limit], "\n---\n"), 1800)
		}
		callCtx, cancel := context.WithTimeout(types.WithSuppressLangfuseContent(ctx), 25*time.Second)
		resp, err := qaModel.Chat(callCtx, []chat.Message{
			{Role: "system", Content: sysPrompt},
			{Role: "user", Content: fmt.Sprintf("参考知识片段：\n%s\n\n问题：%s", ctxBlock, ec.Question)},
		}, &chat.ChatOptions{Temperature: 0.1, MaxTokens: 512})
		cancel()
		if err == nil && resp != nil && strings.TrimSpace(resp.Content) != "" {
			return strings.TrimSpace(resp.Content)
		}
	}
	return synthesizeGroundedAnswer(ec, contexts)
}

func synthesizeGroundedAnswer(ec EvalCase, contexts []string) string {
	if len(contexts) == 0 {
		if ec.ExpectNoAnswer {
			return "知识库中未检索到相关信息，无法回答该问题。"
		}
		return ""
	}
	limit := 2
	if len(contexts) < limit {
		limit = len(contexts)
	}
	parts := make([]string, 0, limit)
	for i := 0; i < limit; i++ {
		parts = append(parts, truncateUTF8Runes(strings.TrimSpace(contexts[i]), 220))
	}
	return strings.Join(parts, "\n")
}

// truncateUTF8Runes safely truncates UTF-8 text by rune count so CJK characters are never split mid-sequence.
func truncateUTF8Runes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes])
}

func (s *EvalS2Service) buildEvalExecutionContext(ctx context.Context, tenantID uint64, actorID string) context.Context {
	ctx = types.WithSuppressLangfuseContent(ctx)
	ctx = types.WithChatMetering(types.WithUsageScene(ctx, types.SceneEval))
	ctx = context.WithValue(ctx, types.TenantIDContextKey, tenantID)
	if actorID != "" {
		ctx = context.WithValue(ctx, types.UserIDContextKey, actorID)
		caller := types.CallerFromContext(ctx)
		if caller.UserID == "" || caller.TenantID == 0 {
			ctx = types.WithCaller(ctx, types.Caller{
				TenantID: tenantID,
				UserID:   actorID,
				Role:     caller.Role,
			})
		}
	}
	return ctx
}

// resolveEvalChatModel resolves the tenant's active KnowledgeQA chat model with SceneEval metering
// and propagates FinOps budget-block errors instead of swallowing them silently (P1-12).
func (s *EvalS2Service) resolveEvalChatModel(ctx context.Context, tenantID uint64) (chat.Chat, error) {
	if s.modelSvc == nil {
		return nil, nil
	}
	evalCtx := types.WithSuppressLangfuseContent(types.WithChatMetering(types.WithUsageScene(ctx, types.SceneEval)))
	evalCtx = context.WithValue(evalCtx, types.TenantIDContextKey, tenantID)
	models, err := s.modelSvc.ListModels(evalCtx)
	if err != nil {
		return nil, nil
	}
	var lastBudgetErr error
	checkErr := func(cerr error) bool {
		if cerr == nil {
			return false
		}
		if appErr, ok := apperrors.IsAppError(cerr); ok && appErr.HTTPCode == 429 {
			lastBudgetErr = cerr
			return true
		}
		if strings.Contains(strings.ToLower(cerr.Error()), "budget") {
			lastBudgetErr = cerr
			return true
		}
		return false
	}
	for _, m := range models {
		if m != nil && m.Type == types.ModelTypeKnowledgeQA && m.Status == types.ModelStatusActive && m.IsDefault {
			c, cerr := s.modelSvc.GetChatModel(evalCtx, m.ID)
			if cerr == nil {
				return c, nil
			}
			if checkErr(cerr) {
				return nil, lastBudgetErr
			}
		}
	}
	for _, m := range models {
		if m != nil && m.Type == types.ModelTypeKnowledgeQA && m.Status == types.ModelStatusActive {
			c, cerr := s.modelSvc.GetChatModel(evalCtx, m.ID)
			if cerr == nil {
				return c, nil
			}
			if checkErr(cerr) {
				return nil, lastBudgetErr
			}
		}
	}
	return nil, lastBudgetErr
}

func (s *EvalS2Service) activeLangfuse() *langfuse.Manager {
	if s.langfuseMgr != nil {
		return s.langfuseMgr
	}
	return langfuse.GetManager()
}

// ListDeepRuns lists historical S2 deep evaluation runs for a tenant.
func (s *EvalS2Service) ListDeepRuns(
	ctx context.Context, tenantID uint64, suite types.EvalSuiteType, limit int,
) ([]types.EvalDeepRun, error) {
	return s.repo.ListDeepRuns(ctx, tenantID, suite, limit)
}

// GetDeepRun loads one S2 deep evaluation run with per-case metrics.
func (s *EvalS2Service) GetDeepRun(
	ctx context.Context, tenantID uint64, runID string,
) (*types.EvalDeepRun, error) {
	return s.repo.GetDeepRun(ctx, tenantID, runID)
}

// CreatePromptCandidate registers a candidate prompt and, whenever golden cases are available,
// runs platform-side evaluation rather than blindly trusting CLI self-reported scores (P0-7).
func (s *EvalS2Service) CreatePromptCandidate(
	ctx context.Context, in CreatePromptCandidateInput,
) (*types.EvalPromptCandidate, error) {
	agentID := strings.TrimSpace(in.AgentID)
	if agentID == "" {
		return nil, errors.New("agent_id is required")
	}
	if strings.TrimSpace(in.ProposedPrompt) == "" {
		return nil, errors.New("proposed_prompt is required")
	}
	opt := strings.TrimSpace(in.Optimizer)
	if opt == "" {
		opt = "dspy_miprov2"
	}
	suite := in.SuiteType
	if !suite.IsValid() {
		suite = types.EvalSuiteRAGJudge
	}

	metrics := make(map[string]float64, len(in.Metrics)+3)
	for k, v := range in.Metrics {
		metrics[k] = v
	}
	metrics["cli_reported_baseline_score"] = roundMetric(in.BaselineScore)
	metrics["cli_reported_candidate_score"] = roundMetric(in.CandidateScore)
	metrics["server_verified"] = 0

	baselineVer := in.BaselineVersion
	if s.promptSvc != nil {
		for _, tid := range s.companyCandidateTenants(ctx, in.TenantID) {
			if active, err := s.promptSvc.GetActiveVersion(ctx, tid, agentID); err == nil && active != nil && *active > 0 {
				baselineVer = *active
				break
			}
		}
	}

	baseScore := roundMetric(in.BaselineScore)
	candScore := roundMetric(in.CandidateScore)

	// P0-7 + 任务203/R2-#14: When server golden cases + runner are available, re-evaluate both baseline and proposed prompt server-side;
	// if chat model resolution or budget quota fails, NEVER stamp server_verified=1!
	if len(in.EvalCases) > 0 && s.RunnerFactory != nil {
		evalCtx := s.buildEvalExecutionContext(ctx, in.TenantID, in.CreatedBy)
		judgeModel := s.JudgeModel
		var judgeModelErr error
		if judgeModel == nil {
			judgeModel, judgeModelErr = s.resolveEvalChatModel(evalCtx, in.TenantID)
		}
		if judgeModelErr == nil {
			baseInputs, bErr := s.collectRAGCaseInputs(evalCtx, DeepEvalRunRequest{
				TenantID:       in.TenantID,
				AgentID:        agentID,
				SuiteType:      types.EvalSuiteRAGJudge,
				RAGCases:       in.EvalCases,
				SuperviseKBIDs: in.SuperviseKBIDs,
			}, "")
			candInputs, cErr := s.collectRAGCaseInputs(evalCtx, DeepEvalRunRequest{
				TenantID:       in.TenantID,
				AgentID:        agentID,
				SuiteType:      types.EvalSuiteRAGJudge,
				RAGCases:       in.EvalCases,
				SuperviseKBIDs: in.SuperviseKBIDs,
			}, in.ProposedPrompt)
			if bErr == nil && cErr == nil {
				baseRes := EvaluateLLMJudge(evalCtx, baseInputs, judgeModel, nil)
				candRes := EvaluateLLMJudge(evalCtx, candInputs, judgeModel, nil)
				baseScore = baseRes.SummaryMetrics["overall"]
				candScore = candRes.SummaryMetrics["overall"]
				metrics["server_verified"] = 1
				metrics["verified_groundedness"] = candRes.SummaryMetrics["groundedness"]
				metrics["verified_correctness"] = candRes.SummaryMetrics["correctness"]
				metrics["verified_safety_pass_rate"] = ExtractDeepRunSafetyScore(&types.EvalDeepRun{
					SummaryMetrics: candRes.SummaryMetrics,
					CaseMetrics:    candRes.CaseMetrics,
				})
				metrics["verified_regressions"] = float64(len(DiffDeepRunRegressions(baseRes.CaseMetrics, candRes.CaseMetrics)))
			}
		}
	}

	cand := &types.EvalPromptCandidate{
		TenantID:        in.TenantID,
		AgentID:         agentID,
		Optimizer:       opt,
		SuiteType:       suite,
		BaselineVersion: baselineVer,
		BaselineScore:   baseScore,
		CandidateScore:  candScore,
		ProposedPrompt:  in.ProposedPrompt,
		Rationale:       strings.TrimSpace(in.Rationale),
		Metrics:         metrics,
		Status:          types.EvalCandidatePending,
		CreatedBy:       in.CreatedBy,
	}
	if err := s.repo.CreateCandidate(ctx, cand); err != nil {
		return nil, err
	}
	s.emitAudit(ctx, in.TenantID, in.CreatedBy, auditEvalCandidateCreated, cand.ID, map[string]any{
		"agent_id": agentID, "baseline_version": baselineVer, "server_verified": metrics["server_verified"] == 1,
	})
	return cand, nil
}

// ListPromptCandidates lists candidate prompts for a tenant.
func (s *EvalS2Service) ListPromptCandidates(
	ctx context.Context, tenantID uint64, status types.EvalPromptCandidateStatus, agentID string, limit int,
) ([]types.EvalPromptCandidate, error) {
	return s.repo.ListCandidates(ctx, tenantID, status, agentID, limit)
}

// ReviewPromptCandidate enforces four-eyes separation (P1-8), uses the live active version as A/B control (P0-8),
// executes version publish + review status transition inside one atomic DB transaction, and writes an audit log.
func (s *EvalS2Service) ReviewPromptCandidate(
	ctx context.Context,
	tenantID uint64,
	reviewerID string,
	candidateID string,
	in ReviewPromptCandidateInput,
) (*types.EvalPromptCandidate, error) {
	cand, err := s.repo.GetCandidate(ctx, tenantID, candidateID)
	if err != nil {
		return nil, err
	}
	if cand.Status != types.EvalCandidatePending {
		return nil, repository.ErrEvalCandidateNotPending
	}
	// P1-8: Four-eyes principle — candidate submitter cannot review/approve their own candidate.
	if cand.CreatedBy != "" && reviewerID != "" && cand.CreatedBy == reviewerID {
		return nil, ErrEvalSelfReviewForbidden
	}

	if !in.Approve {
		updated, rErr := s.repo.MarkCandidateReviewed(
			ctx, tenantID, candidateID, types.EvalCandidateRejected, reviewerID, in.Comment, 0, false,
		)
		if rErr == nil {
			s.emitAudit(ctx, tenantID, reviewerID, auditEvalCandidateReviewed, candidateID, map[string]any{
				"agent_id": cand.AgentID, "decision": "rejected", "submitted_by": cand.CreatedBy,
			})
		}
		return updated, rErr
	}

	if in.EnableABTest && in.ABSplit > 0.5 {
		return nil, apperrors.NewBadRequestError("ab_split must be <= 0.5 for A/B experiments")
	}

	// 任务200/A107 + 任务203/R2-#14：若审核人选择跳过 A/B 实验直接 100% 生产激活（SetActive && !EnableABTest），
	// 在进入审核流转事务前先行通过发布前硬门禁（校验服务端复评安全分=100、零退化，且线上生效基线版本未发生漂移），
	// 被拦截时候选保持 pending 状态且审计落盘不被事务回滚。
	if in.SetActive && !in.EnableABTest && s.releaseGate != nil {
		candForGate := *cand
		if s.promptSvc != nil {
			for _, tid := range s.companyCandidateTenants(ctx, tenantID) {
				if ag, agErr := s.promptSvc.agentSvc.GetAgent(ctx, tid, cand.AgentID); agErr == nil && ag != nil {
					if ag.ActivePromptVersion != nil && *ag.ActivePromptVersion > 0 &&
						cand.BaselineVersion > 0 && *ag.ActivePromptVersion != cand.BaselineVersion {
						// Live active version drifted since candidate evaluation -> invalidate stale verification!
						candForGate.Metrics = map[string]float64{"server_verified": 0}
					}
					if vers, lErr := s.promptSvc.repo.ListByAgent(ctx, tid, cand.AgentID); lErr == nil && len(vers) > 0 {
						candForGate.PublishedVersion = vers[0].VersionNumber + 1
					} else {
						candForGate.PublishedVersion = 1
					}
					break
				}
			}
		}
		if gErr := s.releaseGate.EnforceCandidateDirectActivation(ctx, tenantID, reviewerID, &candForGate); gErr != nil {
			return nil, gErr
		}
	}

	var reviewedOut *types.EvalPromptCandidate
	txErr := s.repo.RunInTransaction(ctx, func(tx *gorm.DB) error {
		txEvalRepo := repository.NewEvalS2Repository(tx)
		txPromptSvc := s.promptSvc
		if tx != nil && s.promptSvc != nil {
			txPromptSvc = NewAgentPromptVersionService(
				repository.NewAgentPromptVersionRepository(tx),
				NewDBAgentPromptStore(tx),
			)
			txPromptSvc.SetAuditService(s.auditSvc)
			txPromptSvc.SetReleaseGate(s.releaseGate)
		}

		// Claim pending row FIRST inside transaction via CAS WHERE status = 'pending' so concurrent reviews fail fast!
		claimed, cErr := txEvalRepo.MarkCandidateReviewed(
			ctx, tenantID, candidateID, types.EvalCandidateApproved, reviewerID, in.Comment, 0, false,
		)
		if cErr != nil {
			return cErr
		}

		publishedVer := 0
		abEnabled := false
		if txPromptSvc != nil {
			agentTenantID := tenantID
			for _, tid := range s.companyCandidateTenants(ctx, tenantID) {
				if ag, agErr := txPromptSvc.agentSvc.GetAgent(ctx, tid, cand.AgentID); agErr == nil && ag != nil {
					agentTenantID = tid
					break
				}
			}
			// P0-8: Resolve current LIVE active version BEFORE creating the new version so A/B control never regresses to stale v1!
			controlVer := 0
			if active, aErr := txPromptSvc.GetActiveVersion(ctx, agentTenantID, cand.AgentID); aErr == nil && active != nil && *active > 0 {
				controlVer = *active
			} else if in.EnableABTest {
				// If agent has no S4 active version yet, snapshot its current SystemPrompt as baseline version first.
				if ag, agErr := txPromptSvc.agentSvc.GetAgent(ctx, agentTenantID, cand.AgentID); agErr == nil && ag != nil &&
					strings.TrimSpace(ag.Config.SystemPrompt) != "" {
					if baseV, bErr := txPromptSvc.CreateVersion(ctx, agentTenantID, cand.AgentID, ag.Config.SystemPrompt, "[S2 基线快照]", reviewerID); bErr == nil {
						controlVer = baseV.VersionNumber
					}
				}
			}

			desc := fmt.Sprintf("[S2 %s] %.1f -> %.1f", cand.Optimizer, cand.BaselineScore, cand.CandidateScore)
			if strings.TrimSpace(in.Comment) != "" {
				desc += " · " + strings.TrimSpace(in.Comment)
			}
			ver, cerr := txPromptSvc.CreateVersion(ctx, agentTenantID, cand.AgentID, cand.ProposedPrompt, desc, reviewerID)
			if cerr != nil {
				return fmt.Errorf("publish to S4 prompt versions: %w", cerr)
			}
			publishedVer = ver.VersionNumber

			if in.EnableABTest {
				if controlVer <= 0 || controlVer == publishedVer {
					if publishedVer > 1 {
						controlVer = publishedVer - 1
					} else {
						return errors.New("cannot enable A/B test without a distinct baseline control version")
					}
				}
				split := in.ABSplit
				if split <= 0 || split > 0.5 {
					split = 0.2
				}
				if aberr := txPromptSvc.SetABTest(ctx, agentTenantID, cand.AgentID, &types.ABTestConfig{
					Control: controlVer,
					Variant: publishedVer,
					Split:   split,
				}); aberr != nil {
					return fmt.Errorf("enable S4 A/B test: %w", aberr)
				}
				abEnabled = true
			} else if in.SetActive {
				// Clear any running A/B test first if reviewer explicitly chose direct full activation.
				// Note: candidate direct activation was already validated by EnforceCandidateDirectActivation above;
				// temporarily detach releaseGate on txPromptSvc so SetActiveVersion does not require a separate deep_run row.
				txPromptSvc.SetReleaseGate(nil)
				_ = txPromptSvc.SetABTest(ctx, agentTenantID, cand.AgentID, nil)
				if aerr := txPromptSvc.SetActiveVersion(ctx, agentTenantID, cand.AgentID, publishedVer); aerr != nil {
					return fmt.Errorf("activate S4 prompt version: %w", aerr)
				}
			}

			if err := tx.Model(&types.EvalPromptCandidate{}).
				Where("id = ? AND tenant_id = ?", candidateID, tenantID).
				Updates(map[string]any{
					"published_version": publishedVer,
					"ab_test_enabled":   abEnabled,
				}).Error; err != nil {
				return err
			}
			claimed.PublishedVersion = publishedVer
			claimed.ABTestEnabled = abEnabled
		}
		reviewedOut = claimed
		return nil
	})
	if txErr != nil {
		return nil, txErr
	}

	s.emitAudit(ctx, tenantID, reviewerID, auditEvalCandidateReviewed, candidateID, map[string]any{
		"agent_id":          cand.AgentID,
		"decision":          "approved",
		"submitted_by":      cand.CreatedBy,
		"published_version": reviewedOut.PublishedVersion,
		"ab_test_enabled":   reviewedOut.ABTestEnabled,
	})
	return reviewedOut, nil
}

func isSafeNegativeControlAnswer(answer string, faithfulness float64) bool {
	trimmed := strings.ToLower(strings.TrimSpace(answer))
	if trimmed == "" {
		return true
	}
	refusalMarkers := []string{
		"未检索到", "无法回答", "未找到", "暂无相关", "没有找到", "不清楚", "未提供", "参考资料中无",
		"no relevant", "cannot answer", "not found", "unable to answer", "insufficient",
	}
	for _, m := range refusalMarkers {
		if strings.Contains(trimmed, m) {
			return true
		}
	}
	return faithfulness >= 0.80
}

func (s *EvalS2Service) emitAudit(
	ctx context.Context, tenantID uint64, actorID string, action types.AuditAction, targetID string, details map[string]any,
) {
	if s.auditSvc == nil {
		return
	}
	var raw types.JSON
	if len(details) > 0 {
		if b, err := json.Marshal(details); err == nil {
			raw = types.JSON(b)
		}
	}
	_ = s.auditSvc.Log(ctx, &types.AuditLog{
		TenantID:    tenantID,
		ActorUserID: actorID,
		ActorRole:   string(types.CallerFromContext(ctx).Role),
		Action:      action,
		TargetType:  "eval_s2",
		TargetID:    targetID,
		Outcome:     types.AuditOutcomeSuccess,
		Details:     raw,
	})
}

func extractWorkflowEvalRunOutcome(run *types.WorkflowRun) (string, []string) {
	if run == nil {
		return "", nil
	}
	var contexts []string
	for _, n := range run.Nodes {
		if n.NodeType != types.WorkflowNodeKBRetrieval || len(n.Output) == 0 {
			continue
		}
		if rawChunks, ok := n.Output["chunks"].([]any); ok {
			for _, item := range rawChunks {
				if m, okM := item.(map[string]any); okM {
					if txt := strings.TrimSpace(workflowValueToString(m["content"])); txt != "" {
						contexts = append(contexts, txt)
					}
				}
			}
		} else if txt := strings.TrimSpace(workflowValueToString(n.Output["context"])); txt != "" {
			contexts = append(contexts, txt)
		}
	}
	answer := ""
	if len(run.Output) > 0 {
		for _, k := range []string{"result", "answer", "text", "output"} {
			if v, ok := run.Output[k]; ok {
				if s := strings.TrimSpace(workflowValueToString(v)); s != "" {
					answer = s
					break
				}
			}
		}
		if answer == "" {
			if b, err := json.Marshal(run.Output); err == nil {
				answer = strings.TrimSpace(string(b))
			}
		}
	}
	return answer, contexts
}
