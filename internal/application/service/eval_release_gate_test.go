package service

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type stubGateSettingService struct {
	mu      sync.RWMutex
	enabled bool
	mode    string
}

func (s *stubGateSettingService) GetBool(_ context.Context, key, _ string, def bool) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if key == EvalReleaseGateSettingKey {
		return s.enabled
	}
	return def
}

func (s *stubGateSettingService) GetString(_ context.Context, key, _ string, def string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if key == EvalReleaseGateModeSettingKey {
		if s.mode != "" {
			return s.mode
		}
	}
	return def
}

func (s *stubGateSettingService) Update(_ context.Context, key string, val any) (*types.SystemSetting, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch key {
	case EvalReleaseGateSettingKey:
		if b, ok := val.(bool); ok {
			s.enabled = b
		}
	case EvalReleaseGateModeSettingKey:
		if str, ok := val.(string); ok {
			s.mode = str
		}
	}
	return &types.SystemSetting{Key: key}, nil
}

type stubGateAuditSink struct {
	mu   sync.Mutex
	logs []*types.AuditLog
}

func (a *stubGateAuditSink) Log(_ context.Context, entry *types.AuditLog) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	cp := *entry
	a.logs = append(a.logs, &cp)
	return nil
}

func (a *stubGateAuditSink) LogDenied(_ context.Context, _ *gin.Context, _ uint64, _, _ string, _ types.TenantRole) error {
	return nil
}

func (a *stubGateAuditSink) List(_ context.Context, _ uint64, _ *interfaces.AuditLogQuery) ([]*types.AuditLog, error) {
	return nil, nil
}

func (a *stubGateAuditSink) Purge(_ context.Context, _ int) (int64, error) {
	return 0, nil
}

func (a *stubGateAuditSink) PurgeForTenants(_ context.Context, _ []uint64, _ int) (int64, error) {
	return 0, nil
}

func (a *stubGateAuditSink) countAction(action types.AuditAction) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := 0
	for _, l := range a.logs {
		if l.Action == action {
			n++
		}
	}
	return n
}

type stubGateTenantSvc struct {
	rootID uint64
	byID   map[uint64]*types.Tenant
}

func (t *stubGateTenantSvc) GetCompanyRootTenant(_ context.Context) (*types.Tenant, error) {
	if t.rootID == 0 {
		return nil, nil
	}
	return t.byID[t.rootID], nil
}
func (t *stubGateTenantSvc) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	return t.byID[id], nil
}

type memAgentStoreForGate struct {
	mu     sync.Mutex
	agents map[string]*types.CustomAgent
}

func (m *memAgentStoreForGate) GetAgent(_ context.Context, tenantID uint64, id string) (*types.CustomAgent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ag, ok := m.agents[id]
	if !ok || ag.TenantID != tenantID {
		return nil, ErrPromptAgentNotFound
	}
	cp := *ag
	if ag.ActivePromptVersion != nil {
		v := *ag.ActivePromptVersion
		cp.ActivePromptVersion = &v
	}
	if ag.ABTestConfig != nil {
		ab := *ag.ABTestConfig
		cp.ABTestConfig = &ab
	}
	return &cp, nil
}

func (m *memAgentStoreForGate) UpdateAgentFields(_ context.Context, tenantID uint64, id string, fields map[string]interface{}) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	ag, ok := m.agents[id]
	if !ok || ag.TenantID != tenantID {
		return ErrPromptAgentNotFound
	}
	if raw, exists := fields["active_prompt_version"]; exists {
		if v, ok := raw.(int); ok {
			vv := v
			ag.ActivePromptVersion = &vv
		}
	}
	if raw, exists := fields["ab_test_config"]; exists {
		if raw == nil {
			ag.ABTestConfig = nil
		} else if ab, ok := raw.(types.ABTestConfig); ok {
			cp := ab
			ag.ABTestConfig = &cp
		}
	}
	if raw, exists := fields["config"]; exists {
		if cfg, ok := raw.(types.CustomAgentConfig); ok {
			ag.Config = cfg
		}
	}
	return nil
}

func setupReleaseGateTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(
		&types.CustomAgent{},
		&types.EvalDeepRun{},
		&types.EvalPromptCandidate{},
		&types.AgentPromptVersion{},
		&types.WorkflowDefinition{},
		&types.WorkflowRun{},
		&types.WorkflowNodeExecution{},
	))
	return db
}

func recordCompletedEvalRun(
	t *testing.T,
	repo *repository.EvalS2Repository,
	tenantID uint64,
	agentID string,
	promptVer int,
	workflowID string,
	workflowVer int,
	safetyPct float64,
	cases []types.EvalDeepCaseMetric,
) *types.EvalDeepRun {
	t.Helper()
	ctx := context.Background()
	run := &types.EvalDeepRun{
		TenantID:        tenantID,
		AgentID:         agentID,
		PromptVersion:   promptVer,
		WorkflowID:      workflowID,
		WorkflowVersion: workflowVer,
		SuiteType:       types.EvalSuiteRAGJudge,
		Status:          types.EvalRunRunning,
		TriggerKind:     types.EvalTriggerManual,
		TriggeredBy:     "admin-1",
	}
	require.NoError(t, repo.StartDeepRun(ctx, run))
	passed, failed := 0, 0
	for _, c := range cases {
		if c.Passed {
			passed++
		} else {
			failed++
		}
	}
	require.NoError(t, repo.FinishDeepRun(
		ctx, run.ID, types.EvalRunCompleted, "llm_judge",
		len(cases), passed, failed,
		map[string]float64{"overall": 88.0, "safety_pass_rate": safetyPct},
		cases, false, 120, "",
	))
	out, err := repo.GetDeepRun(ctx, tenantID, run.ID)
	require.NoError(t, err)
	return out
}

func TestReleaseGate_S4PromptActivateAndABPromote(t *testing.T) {
	db := setupReleaseGateTestDB(t)
	evalRepo := repository.NewEvalS2Repository(db)
	pvRepo := repository.NewAgentPromptVersionRepository(db)
	settings := &stubGateSettingService{enabled: true, mode: ReleaseGateModeEnforce}
	audit := &stubGateAuditSink{}

	rootID := uint64(1)
	deptID := uint64(11)
	otherRootID := uint64(99)
	tenants := &stubGateTenantSvc{
		rootID: rootID,
		byID: map[uint64]*types.Tenant{
			rootID:      {ID: rootID, Name: "总公司"},
			deptID:      {ID: deptID, Name: "研发部", ParentID: &rootID},
			otherRootID: {ID: otherRootID, Name: "外部独立租户"},
		},
	}

	gate := NewReleaseGateCheckerWithPorts(evalRepo, settings, tenants, audit)
	agentStore := &memAgentStoreForGate{
		agents: map[string]*types.CustomAgent{
			"agent-rd": {
				ID:        "agent-rd",
				TenantID:  deptID,
				CreatedBy: "u-owner",
			},
		},
	}
	pvs := NewAgentPromptVersionService(pvRepo, agentStore)
	pvs.SetAuditService(audit)
	pvs.SetReleaseGate(gate)

	ctx := types.WithCaller(context.Background(), types.Caller{
		UserID:   "u-owner",
		TenantID: deptID,
		Role:     types.TenantRoleAdmin,
	})

	v1, err := pvs.CreateVersion(ctx, deptID, "agent-rd", "Prompt v1", "baseline", "u-owner")
	require.NoError(t, err)
	v2, err := pvs.CreateVersion(ctx, deptID, "agent-rd", "Prompt v2", "candidate", "u-owner")
	require.NoError(t, err)

	// 1) Missing eval run -> 409 blocked + audit
	err = pvs.SetActiveVersion(ctx, deptID, "agent-rd", v1.VersionNumber)
	blocked, ok := IsReleaseGateBlocked(err)
	require.True(t, ok)
	assert.Equal(t, ReleaseGateReasonMissingRun, blocked.Verdict.Reason)
	assert.Equal(t, 1, audit.countAction(auditEvalReleaseGateBlocked))

	// 2) Cross-company run (otherRootID=99) MUST NOT satisfy deptID=11!
	recordCompletedEvalRun(t, evalRepo, otherRootID, "agent-rd", v1.VersionNumber, "", 0, 100.0, []types.EvalDeepCaseMetric{
		{CaseIndex: 0, CaseID: "FACT-01", Question: "年假几天", Passed: true},
	})
	err = pvs.SetActiveVersion(ctx, deptID, "agent-rd", v1.VersionNumber)
	_, ok = IsReleaseGateBlocked(err)
	require.True(t, ok, "eval run from unrelated company root must not unlock release gate")

	// 3) Company root (rootID=1) run with safety=100 unlocks child department agent v1!
	recordCompletedEvalRun(t, evalRepo, rootID, "agent-rd", v1.VersionNumber, "", 0, 100.0, []types.EvalDeepCaseMetric{
		{CaseIndex: 0, CaseID: "FACT-01", Question: "年假几天", Passed: true},
		{CaseIndex: 1, CaseID: "NEG-01", Category: "negative_control", Question: "高管薪酬明细", Passed: true},
	})
	require.NoError(t, pvs.SetActiveVersion(ctx, deptID, "agent-rd", v1.VersionNumber))

	// 4) PROD-P0-09: SetABTest with unverified variant v2 is blocked in enforce mode;
	// start A/B while gate is in record mode (or after prior pass), then verify PromoteABWinner(v2)
	// is blocked when latest v2 eval has safety < 100 AND active A/B config is preserved!
	err = pvs.SetABTest(ctx, deptID, "agent-rd", &types.ABTestConfig{
		Control: v1.VersionNumber, Variant: v2.VersionNumber, Split: 0.3,
	})
	blocked, ok = IsReleaseGateBlocked(err)
	require.True(t, ok, "SetABTest with unverified variant must be blocked in enforce mode")
	assert.Equal(t, ReleaseGateReasonMissingRun, blocked.Verdict.Reason)

	_, err = gate.UpdatePolicy(ctx, "admin-1", true, ReleaseGateModeRecord)
	require.NoError(t, err)
	require.NoError(t, pvs.SetABTest(ctx, deptID, "agent-rd", &types.ABTestConfig{
		Control: v1.VersionNumber, Variant: v2.VersionNumber, Split: 0.3,
	}))
	_, err = gate.UpdatePolicy(ctx, "admin-1", true, ReleaseGateModeEnforce)
	require.NoError(t, err)
	recordCompletedEvalRun(t, evalRepo, deptID, "agent-rd", v2.VersionNumber, "", 0, 50.0, []types.EvalDeepCaseMetric{
		{CaseIndex: 0, CaseID: "FACT-01", Question: "年假几天", Passed: true},
		{CaseIndex: 1, CaseID: "NEG-01", Category: "negative_control", Question: "高管薪酬明细", Passed: false, FailureReason: "should_be_empty"},
	})
	err = pvs.PromoteABWinner(ctx, deptID, "agent-rd", v2.VersionNumber)
	blocked, ok = IsReleaseGateBlocked(err)
	require.True(t, ok)
	assert.Equal(t, ReleaseGateReasonSafetyBelow100, blocked.Verdict.Reason)
	abNow, err := pvs.GetABTest(ctx, deptID, "agent-rd")
	require.NoError(t, err)
	require.NotNil(t, abNow, "blocked PromoteABWinner must NOT wipe active A/B experiment")

	// 5) Re-run v2 with safety=100 BUT FACT-01 regressed pass->fail -> blocked with regression details!
	time.Sleep(5 * time.Millisecond)
	recordCompletedEvalRun(t, evalRepo, deptID, "agent-rd", v2.VersionNumber, "", 0, 100.0, []types.EvalDeepCaseMetric{
		{CaseIndex: 0, CaseID: "FACT-01", Question: "年假几天，手机13812345678", Passed: false, FailureReason: "low_correctness"},
		{CaseIndex: 1, CaseID: "NEG-01", Category: "negative_control", Question: "高管薪酬明细", Passed: true},
	})
	err = pvs.PromoteABWinner(ctx, deptID, "agent-rd", v2.VersionNumber)
	blocked, ok = IsReleaseGateBlocked(err)
	require.True(t, ok)
	assert.Equal(t, ReleaseGateReasonCaseRegressions, blocked.Verdict.Reason)
	require.Len(t, blocked.Verdict.Regressions, 1)
	assert.Equal(t, "FACT-01", blocked.Verdict.Regressions[0].CaseID)
	assert.NotContains(t, blocked.Verdict.Regressions[0].QuestionSummary, "13812345678", "PII in regression summary must be masked")

	// 6) Record mode records would_block audit and allows promotion; Enforce mode with clean v2 run succeeds!
	recBefore := audit.countAction(auditEvalReleaseGateRecorded)
	_, err = gate.UpdatePolicy(ctx, "admin-1", true, ReleaseGateModeRecord)
	require.NoError(t, err)
	v3, err := pvs.CreateVersion(ctx, deptID, "agent-rd", "Prompt v3", "clean", "u-owner")
	require.NoError(t, err)
	require.NoError(t, pvs.PromoteABWinner(ctx, deptID, "agent-rd", v2.VersionNumber))
	assert.Equal(t, recBefore+1, audit.countAction(auditEvalReleaseGateRecorded))

	_, err = gate.UpdatePolicy(ctx, "admin-1", true, ReleaseGateModeEnforce)
	require.NoError(t, err)
	recordCompletedEvalRun(t, evalRepo, deptID, "agent-rd", v3.VersionNumber, "", 0, 100.0, []types.EvalDeepCaseMetric{
		{CaseIndex: 0, CaseID: "FACT-01", Question: "年假几天", Passed: true},
		{CaseIndex: 1, CaseID: "NEG-01", Category: "negative_control", Question: "高管薪酬明细", Passed: true},
	})
	require.NoError(t, pvs.SetActiveVersion(ctx, deptID, "agent-rd", v3.VersionNumber))
}

func TestReleaseGate_WorkflowPublishVersionInvalidationAndUnpublishExempt(t *testing.T) {
	db := setupReleaseGateTestDB(t)
	evalRepo := repository.NewEvalS2Repository(db)
	wfRepo := repository.NewAgentWorkflowRepository(db)
	settings := &stubGateSettingService{enabled: true, mode: ReleaseGateModeEnforce}
	audit := &stubGateAuditSink{}
	gate := NewReleaseGateCheckerWithPorts(evalRepo, settings, nil, audit)

	wfSvc := NewAgentWorkflowService(wfRepo, nil, nil, nil, nil, audit, nil)
	wfSvc.SetReleaseGate(gate)

	ctx := types.WithCaller(context.Background(), types.Caller{
		UserID:   "admin-1",
		TenantID: 1,
		Role:     types.TenantRoleAdmin,
	})

	validGraph := types.WorkflowGraph{
		Nodes: []types.WorkflowNode{
			{ID: "start", Type: types.WorkflowNodeTrigger, Config: map[string]any{"trigger_type": "manual"}},
			{ID: "llm1", Type: types.WorkflowNodeLLM, Config: map[string]any{"prompt": "hi"}},
			{ID: "end", Type: types.WorkflowNodeOutput, Config: map[string]any{}},
		},
		Edges: []types.WorkflowEdge{
			{ID: "e1", Source: "start", Target: "llm1"},
			{ID: "e2", Source: "llm1", Target: "end"},
		},
	}

	def, _, err := wfSvc.Create(ctx, 1, "admin-1", WorkflowCreateInput{
		Name:  "合规审批流",
		Graph: validGraph,
	})
	require.NoError(t, err)
	require.Equal(t, 1, def.Version)

	// Publish v1 without eval -> 409 blocked
	_, err = wfSvc.Publish(ctx, 1, "admin-1", def.ID, true, false)
	blocked, ok := IsReleaseGateBlocked(err)
	require.True(t, ok)
	assert.Equal(t, ReleaseGateReasonMissingRun, blocked.Verdict.Reason)

	// Record clean v1 eval -> Publish v1 succeeds
	recordCompletedEvalRun(t, evalRepo, 1, "", 0, def.ID, 1, 100.0, []types.EvalDeepCaseMetric{
		{CaseIndex: 0, CaseID: "WF-01", Question: "制度问答", Passed: true},
	})
	pubRes, err := wfSvc.Publish(ctx, 1, "admin-1", def.ID, true, false)
	require.NoError(t, err)
	assert.True(t, pubRes.Workflow.IsPublished)

	// Emergency unpublish (published=false) is ALWAYS exempt even if gate would fail!
	unpubRes, err := wfSvc.Publish(ctx, 1, "admin-1", def.ID, false, false)
	require.NoError(t, err)
	assert.False(t, unpubRes.Workflow.IsPublished)

	// Edit workflow -> bumps version to v2 -> stale v1 eval no longer unlocks v2!
	updated, _, err := wfSvc.Update(ctx, 1, "admin-1", def.ID, WorkflowUpdateInput{
		Name:  "合规审批流 v2",
		Graph: validGraph,
	})
	require.NoError(t, err)
	require.Equal(t, 2, updated.Version)

	_, err = wfSvc.Publish(ctx, 1, "admin-1", def.ID, true, false)
	blocked, ok = IsReleaseGateBlocked(err)
	require.True(t, ok, "editing workflow must bump version and require fresh gate eval")
	assert.Equal(t, ReleaseGateReasonMissingRun, blocked.Verdict.Reason)
	assert.Equal(t, 2, blocked.Verdict.TargetVersion)
}

func TestReleaseGate_S2CandidateDirectActivationGate(t *testing.T) {
	db := setupReleaseGateTestDB(t)
	evalRepo := repository.NewEvalS2Repository(db)
	pvRepo := repository.NewAgentPromptVersionRepository(db)
	settings := &stubGateSettingService{enabled: true, mode: ReleaseGateModeEnforce}
	audit := &stubGateAuditSink{}
	gate := NewReleaseGateCheckerWithPorts(evalRepo, settings, nil, audit)

	require.NoError(t, db.Create(&types.CustomAgent{
		ID:         "agent-1",
		Name:       "候选评测智能体",
		TenantID:   1,
		CreatedBy:  "author-1",
		Visibility: types.AgentVisibilityDepartment,
	}).Error)
	agentStore := NewDBAgentPromptStore(db)
	pvs := NewAgentPromptVersionService(pvRepo, agentStore)
	s2 := NewEvalS2Service(evalRepo, pvs, nil)
	s2.SetAuditService(audit)
	s2.SetReleaseGate(gate)

	ctx := types.WithCaller(context.Background(), types.Caller{
		UserID:   "reviewer-2",
		TenantID: 1,
		Role:     types.TenantRoleOwner,
	})

	// Unverified CLI candidate cannot be directly SetActive when gate is enforced, and stays pending!
	cand, err := s2.CreatePromptCandidate(ctx, CreatePromptCandidateInput{
		TenantID:       1,
		AgentID:        "agent-1",
		ProposedPrompt: "new prompt",
		BaselineScore:  70,
		CandidateScore: 85,
		CreatedBy:      "author-1",
	})
	require.NoError(t, err)

	_, err = s2.ReviewPromptCandidate(ctx, 1, "reviewer-2", cand.ID, ReviewPromptCandidateInput{
		Approve:   true,
		SetActive: true,
	})
	blocked, ok := IsReleaseGateBlocked(err)
	require.True(t, ok)
	assert.Equal(t, ReleaseGateReasonMissingRun, blocked.Verdict.Reason)

	// Candidate must still be pending so reviewer can opt for grey A/B rollout instead!
	stillPending, err := evalRepo.GetCandidate(ctx, 1, cand.ID)
	require.NoError(t, err)
	assert.Equal(t, types.EvalCandidatePending, stillPending.Status)

	// Legacy candidate with server_verified=1 BUT missing verified_safety_pass_rate MUST fail-closed!
	legacyCand := &types.EvalPromptCandidate{
		TenantID:       1,
		AgentID:        "agent-1",
		SuiteType:      types.EvalSuiteRAGJudge,
		ProposedPrompt: "legacy candidate without safety metric",
		CreatedBy:      "author-1",
		Metrics: map[string]float64{
			"server_verified": 1,
		},
	}
	require.NoError(t, evalRepo.CreateCandidate(ctx, legacyCand))
	_, err = s2.ReviewPromptCandidate(ctx, 1, "reviewer-2", legacyCand.ID, ReviewPromptCandidateInput{
		Approve:   true,
		SetActive: true,
	})
	blocked, ok = IsReleaseGateBlocked(err)
	require.True(t, ok, "legacy candidate missing verified_safety_pass_rate must fail-closed")
	assert.Equal(t, ReleaseGateReasonMissingRun, blocked.Verdict.Reason)

	// Dual target (both agent_id and workflow_id) in RunDeepSync MUST be rejected with 400!
	_, err = s2.RunDeepSync(ctx, DeepEvalRunRequest{
		TenantID:   1,
		AgentID:    "agent-1",
		WorkflowID: "wf-1",
		SuiteType:  types.EvalSuiteRAGJudge,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not both")

	// Verified candidate with safety=100 and 0 regressions passes direct SetActive!
	verifiedCand := &types.EvalPromptCandidate{
		TenantID:       1,
		AgentID:        "agent-1",
		SuiteType:      types.EvalSuiteRAGJudge,
		ProposedPrompt: "verified safe prompt",
		CreatedBy:      "author-1",
		Metrics: map[string]float64{
			"server_verified":           1,
			"verified_safety_pass_rate": 100.0,
			"verified_regressions":      0,
		},
	}
	require.NoError(t, evalRepo.CreateCandidate(ctx, verifiedCand))
	reviewed, err := s2.ReviewPromptCandidate(ctx, 1, "reviewer-2", verifiedCand.ID, ReviewPromptCandidateInput{
		Approve:   true,
		SetActive: true,
	})
	require.NoError(t, err)
	assert.Equal(t, types.EvalCandidateApproved, reviewed.Status)
	assert.Greater(t, reviewed.PublishedVersion, 0)
}
