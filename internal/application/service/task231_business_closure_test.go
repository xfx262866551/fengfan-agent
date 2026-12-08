package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type spyApprovalDispatcher struct {
	mu   sync.Mutex
	reqs []DispatchApprovalCardRequest
}

func (s *spyApprovalDispatcher) DispatchApprovalCard(_ context.Context, req DispatchApprovalCardRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reqs = append(s.reqs, req)
	return nil
}

func (s *spyApprovalDispatcher) lastReq() (DispatchApprovalCardRequest, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.reqs) == 0 {
		return DispatchApprovalCardRequest{}, false
	}
	return s.reqs[len(s.reqs)-1], true
}

type spyWorkflowSubAgentRunner struct {
	mu    sync.Mutex
	calls []string
}

func (s *spyWorkflowSubAgentRunner) RunWorkflowSubAgent(
	_ context.Context, _ uint64, _ string, ag *types.CustomAgent, prompt string,
) (string, []map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, ag.ID+":"+prompt)
	return "SUBAGENT_OK:" + ag.Name + ":" + prompt, []map[string]any{{"title": "法务指引"}}, nil
}

// TestTask231WorkflowApprovalUUIDMatchesDB covers PROD-P0-08:
// the approval card BusinessID dispatched when pausing at human_approval must match the
// persisted workflow_node_executions.id in DB so ReviewByExecutionID succeeds cleanly.
func TestTask231WorkflowApprovalUUIDMatchesDB(t *testing.T) {
	svc, repo := newTestWorkflowService(t)
	dispatcher := &spyApprovalDispatcher{}
	svc.SetIMApprovalDispatcher(dispatcher)
	ctx := context.Background()

	graph := types.WorkflowGraph{
		Nodes: []types.WorkflowNode{
			{ID: "t1", Type: types.WorkflowNodeTrigger, Label: "触发", Config: map[string]any{"trigger_type": types.WorkflowTriggerManual}},
			{ID: "ap1", Type: types.WorkflowNodeHumanApproval, Label: "法务审批", Config: map[string]any{"prompt": "请确认放行"}},
			{ID: "out1", Type: types.WorkflowNodeOutput, Label: "输出", Config: map[string]any{"template": "DONE:{{ap1.approval_status}}"}},
		},
		Edges: []types.WorkflowEdge{
			{ID: "e1", Source: "t1", Target: "ap1"},
			{ID: "e2", Source: "ap1", Target: "out1"},
		},
	}

	def, val, err := svc.Create(ctx, 10, "user-creator", WorkflowCreateInput{Name: "审批UUID对齐流", Graph: graph})
	require.NoError(t, err)
	require.True(t, val.Valid)

	run, err := svc.StartRun(ctx, 10, "user-creator", def.ID, types.WorkflowTriggerManual, map[string]any{"query": "合同"}, true)
	require.NoError(t, err)
	require.Equal(t, types.WorkflowRunWaitingApproval, run.Status)

	req, ok := dispatcher.lastReq()
	require.True(t, ok, "approval card must be dispatched")
	require.Equal(t, types.IMApprovalTypeAgentWorkflow, req.ApprovalType)
	require.NotEmpty(t, req.BusinessID)

	execRow, err := repo.GetNodeExecutionByID(ctx, 10, req.BusinessID)
	require.NoError(t, err, "dispatched approval_id must exist verbatim in workflow_node_executions")
	require.NotNil(t, execRow)
	assert.Equal(t, "ap1", execRow.NodeID)
	assert.Equal(t, types.WorkflowNodeStatusWaitingApproval, execRow.Status)

	// Approve via ReviewByExecutionID (non-self-approver) using the dispatched BusinessID -> must resume to completed.
	approverCtx := types.WithCaller(ctx, types.Caller{UserID: "user-approver", TenantID: 10, Role: types.TenantRoleAdmin})
	require.NoError(t, svc.ReviewByExecutionID(approverCtx, 10, "user-approver", req.BusinessID, true, "同意放行"))
	require.Eventually(t, func() bool {
		cur, gErr := repo.GetRun(ctx, 10, run.ID)
		return gErr == nil && cur != nil && cur.Status == types.WorkflowRunCompleted
	}, 3*time.Second, 20*time.Millisecond)
	finalRun, err := repo.GetRun(ctx, 10, run.ID)
	require.NoError(t, err)
	finalOutJSON, _ := json.Marshal(finalRun.Output)
	assert.Contains(t, string(finalOutJSON), "DONE:approved")
}

// TestTask231WorkflowEventTriggerRejectedAndScheduledApprovalsVisible covers PROD-P1-03① and PROD-P1-04.
func TestTask231WorkflowEventTriggerRejectedAndScheduledApprovalsVisible(t *testing.T) {
	svc, repo := newTestWorkflowService(t)
	ctx := context.Background()

	// 1. PROD-P1-03①: event trigger must be rejected by ValidateWorkflowGraph.
	eventGraph := types.WorkflowGraph{
		Nodes: []types.WorkflowNode{
			{ID: "t1", Type: types.WorkflowNodeTrigger, Label: "事件触发", Config: map[string]any{"trigger_type": types.WorkflowTriggerEvent}},
			{ID: "out1", Type: types.WorkflowNodeOutput, Label: "输出", Config: map[string]any{"template": "ok"}},
		},
		Edges: []types.WorkflowEdge{{ID: "e1", Source: "t1", Target: "out1"}},
	}
	res := ValidateWorkflowGraph(eventGraph)
	assert.False(t, res.Valid)
	assert.NotEmpty(t, res.Errors)

	// 2. PROD-P1-04: scheduled / webhook runs paused at human_approval must surface to publisher even when
	// RunCreatedBy == publisher (previously hidden because RunTriggerType defaulted to manual self-approval ban).
	schedGraph := types.WorkflowGraph{
		Nodes: []types.WorkflowNode{
			{ID: "t1", Type: types.WorkflowNodeTrigger, Label: "定时触发", Config: map[string]any{"trigger_type": types.WorkflowTriggerScheduled, "cron": "0 * * * *"}},
			{ID: "ap1", Type: types.WorkflowNodeHumanApproval, Label: "人工审核", Config: map[string]any{"prompt": "审核定时报表"}},
			{ID: "out1", Type: types.WorkflowNodeOutput, Label: "输出", Config: map[string]any{"template": "ok"}},
		},
		Edges: []types.WorkflowEdge{
			{ID: "e1", Source: "t1", Target: "ap1"},
			{ID: "e2", Source: "ap1", Target: "out1"},
		},
	}
	def, _, err := svc.Create(ctx, 10, "user-publisher", WorkflowCreateInput{Name: "定时审批流", Graph: schedGraph})
	require.NoError(t, err)
	require.NoError(t, repo.SetPublished(ctx, 10, def.ID, true, "user-publisher", nil))

	// Triggered by scheduler under EffectivePublisher() == "user-publisher".
	run, err := svc.StartRun(ctx, 10, "user-publisher", def.ID, types.WorkflowTriggerScheduled, map[string]any{"query": "日报"}, true)
	require.NoError(t, err)
	require.Equal(t, types.WorkflowRunWaitingApproval, run.Status)

	pubCtx := types.WithCaller(ctx, types.Caller{UserID: "user-publisher", TenantID: 10, Role: types.TenantRoleAdmin})
	pending, err := svc.ListPendingWorkflowApprovalsForUser(pubCtx, 20)
	require.NoError(t, err)
	require.Len(t, pending, 1, "publisher/admin must see pending approval from scheduled workflow run")
	assert.Equal(t, run.ID, pending[0].RunID)

	// Unrelated non-admin user must NOT see another publisher's scheduled approval.
	otherCtx := types.WithCaller(ctx, types.Caller{UserID: "user-unrelated", TenantID: 10, Role: types.TenantRoleContributor})
	otherPending, err := svc.ListPendingWorkflowApprovalsForUser(otherCtx, 20)
	require.NoError(t, err)
	assert.Empty(t, otherPending)

	// 3. PROD-P1-04: sub_agent node delegates to wired WorkflowSubAgentRunner and enforces depth < 2.
	subRunner := &spyWorkflowSubAgentRunner{}
	svc.SetSubAgentRunner(subRunner)
	subGraph := types.WorkflowGraph{
		Nodes: []types.WorkflowNode{
			{ID: "t1", Type: types.WorkflowNodeTrigger, Label: "触发", Config: map[string]any{"trigger_type": types.WorkflowTriggerManual}},
			{ID: "sub1", Type: types.WorkflowNodeSubAgent, Label: "调用专家", Config: map[string]any{"agent_id": "ag-expert", "prompt": "审核{{input.query}}"}},
			{ID: "out1", Type: types.WorkflowNodeOutput, Label: "输出", Config: map[string]any{"template": "{{sub1.text}}"}},
		},
		Edges: []types.WorkflowEdge{
			{ID: "e1", Source: "t1", Target: "sub1"},
			{ID: "e2", Source: "sub1", Target: "out1"},
		},
	}
	subDef, _, err := svc.Create(ctx, 10, "user-creator", WorkflowCreateInput{Name: "子智能体流", Graph: subGraph})
	require.NoError(t, err)
	subRun, err := svc.StartRun(ctx, 10, "user-creator", subDef.ID, types.WorkflowTriggerManual, map[string]any{"query": "保密协议"}, true)
	require.NoError(t, err)
	require.Equal(t, types.WorkflowRunCompleted, subRun.Status)
	subOutJSON, _ := json.Marshal(subRun.Output)
	assert.Contains(t, string(subOutJSON), "SUBAGENT_OK:法务专家:审核保密协议")

	// Depth guard: depth >= 2 must fail fast to prevent infinite recursion.
	deepCtx := types.WithWorkflowSubAgentDepth(ctx, 2)
	deepRun, err := svc.StartRun(deepCtx, 10, "user-creator", subDef.ID, types.WorkflowTriggerManual, map[string]any{"query": "递归"}, true)
	require.NoError(t, err)
	assert.Equal(t, types.WorkflowRunFailed, deepRun.Status)
}

// TestTask231ReleaseGateCoversDirectPromptUpdateAndABTestAndWorkflowDryRun covers PROD-P0-09.
func TestTask231ReleaseGateCoversDirectPromptUpdateAndABTestAndWorkflowDryRun(t *testing.T) {
	// Part A: Direct PUT /agents/:id SystemPrompt edit & SetABTest must be gated in enforce mode.
	db := setupReleaseGateTestDB(t)
	evalRepo := repository.NewEvalS2Repository(db)
	pvRepo := repository.NewAgentPromptVersionRepository(db)
	settings := &stubGateSettingService{enabled: true, mode: ReleaseGateModeEnforce}
	audit := &stubGateAuditSink{}
	rootID := uint64(1)
	deptID := uint64(11)
	tenants := &stubGateTenantSvc{
		rootID: rootID,
		byID: map[uint64]*types.Tenant{
			rootID: {ID: rootID, Name: "总公司"},
			deptID: {ID: deptID, Name: "研发部", ParentID: &rootID},
		},
	}
	gate := NewReleaseGateCheckerWithPorts(evalRepo, settings, tenants, audit)
	agentStore := &memAgentStoreForGate{
		agents: map[string]*types.CustomAgent{
			"ag-1": {ID: "ag-1", TenantID: deptID, CreatedBy: "u-admin"},
		},
	}
	pvs := NewAgentPromptVersionService(pvRepo, agentStore)
	pvs.SetAuditService(audit)
	pvs.SetReleaseGate(gate)

	ctx := types.WithCaller(context.Background(), types.Caller{
		UserID: "u-admin", TenantID: deptID, Role: types.TenantRoleAdmin,
	})
	v1, err := pvs.CreateVersion(ctx, deptID, "ag-1", "Prompt v1", "base", "u-admin")
	require.NoError(t, err)
	v2, err := pvs.CreateVersion(ctx, deptID, "ag-1", "Prompt v2 unverified", "cand", "u-admin")
	require.NoError(t, err)
	recordCompletedEvalRun(t, evalRepo, rootID, "ag-1", v1.VersionNumber, "", 0, 100.0, []types.EvalDeepCaseMetric{
		{CaseIndex: 0, CaseID: "C1", Question: "Q1", Passed: true},
	})
	require.NoError(t, pvs.SetActiveVersion(ctx, deptID, "ag-1", v1.VersionNumber))

	// SetABTest with unverified variant v2 MUST be blocked in enforce mode!
	err = pvs.SetABTest(ctx, deptID, "ag-1", &types.ABTestConfig{
		Control: v1.VersionNumber, Variant: v2.VersionNumber, Split: 0.5,
	})
	blocked, ok := IsReleaseGateBlocked(err)
	require.True(t, ok, "SetABTest with unverified variant must be blocked by release gate")
	assert.Equal(t, ReleaseGateReasonMissingRun, blocked.Verdict.Reason)

	// Direct UpdateAgent changing SystemPrompt without passing gate MUST be blocked in enforce mode!
	require.NoError(t, db.AutoMigrate(&types.CustomAgent{}))
	agentRepo := repository.NewCustomAgentRepository(db)
	storedAg := &types.CustomAgent{
		ID: "ag-direct", TenantID: deptID, Name: "直改助手", CreatedBy: "u-admin",
		Visibility: types.AgentVisibilityDepartment,
		Config:     types.CustomAgentConfig{SystemPrompt: "原始安全提示词"},
	}
	require.NoError(t, agentRepo.CreateAgent(ctx, storedAg))
	customSvc := &customAgentService{repo: agentRepo, releaseGate: gate}
	updCtx := context.WithValue(ctx, types.TenantIDContextKey, deptID)
	updCtx = context.WithValue(updCtx, types.UserIDContextKey, "u-admin")

	// Updating Name only (unchanged SystemPrompt) succeeds.
	_, err = customSvc.UpdateAgent(updCtx, &types.CustomAgent{
		ID: "ag-direct", Name: "直改助手-改名",
		Config: types.CustomAgentConfig{SystemPrompt: "原始安全提示词"},
	}, nil, nil)
	require.NoError(t, err)

	// Mutating SystemPrompt directly is blocked with 409 Conflict (mapped cleanly by CustomAgentHandler).
	_, err = customSvc.UpdateAgent(updCtx, &types.CustomAgent{
		ID: "ag-direct", Name: "直改助手-改名",
		Config: types.CustomAgentConfig{SystemPrompt: "绕过门禁的新提示词"},
	}, nil, nil)
	require.Error(t, err, "direct SystemPrompt update must be blocked when release gate is enforced")
	var directGateErr *werrors.AppError
	require.True(t, errors.As(err, &directGateErr))
	assert.Equal(t, http.StatusConflict, directGateErr.HTTPCode)
	assert.Contains(t, directGateErr.Message, "发布门禁")

	// Part B (PROD-P0-09②): EvalS2Service bound to workflow_id genuinely runs DAG in dry-run mode:
	// human_approval auto-approves, mutating POST http_request is dry-run (0 real HTTP hits!).
	var externalHits int32
	extSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&externalHits, 1)
		w.WriteHeader(http.StatusOK)
	}))
	defer extSrv.Close()

	wfSvc, wfRepo := newTestWorkflowService(t)
	wfSvc.allowLoopbackHTTPForTest = true
	wfGraph := types.WorkflowGraph{
		Nodes: []types.WorkflowNode{
			{ID: "t1", Type: types.WorkflowNodeTrigger, Label: "触发", Config: map[string]any{"trigger_type": types.WorkflowTriggerManual}},
			{ID: "ap1", Type: types.WorkflowNodeHumanApproval, Label: "人工审批", Config: map[string]any{"prompt": "是否继续"}},
			{ID: "http1", Type: types.WorkflowNodeHTTPRequest, Label: "外部写入", Config: map[string]any{"method": "POST", "url": extSrv.URL + "/mutate"}},
			{ID: "out1", Type: types.WorkflowNodeOutput, Label: "输出", Config: map[string]any{"template": "WF_ANS:{{input.query}}|{{ap1.approval_status}}|{{http1.dry_run}}"}},
		},
		Edges: []types.WorkflowEdge{
			{ID: "e1", Source: "t1", Target: "ap1"},
			{ID: "e2", Source: "ap1", Target: "http1"},
			{ID: "e3", Source: "http1", Target: "out1"},
		},
	}
	wfDef, _, err := wfSvc.Create(ctx, 10, "u-admin", WorkflowCreateInput{Name: "评测沙箱流", Graph: wfGraph})
	require.NoError(t, err)

	evalS2 := NewEvalS2Service(evalRepo, pvs, nil)
	evalS2.SetWorkflowRepository(wfRepo)
	evalS2.SetWorkflowRunner(wfSvc)

	inputs, err := evalS2.collectRAGCaseInputs(ctx, DeepEvalRunRequest{
		TenantID:    10,
		WorkflowID:  wfDef.ID,
		TriggeredBy: "u-admin",
		RAGCases: []EvalCase{
			{Question: "年假政策", ExpectedKeyPhrases: []string{"年假"}},
		},
	}, "")
	require.NoError(t, err)
	require.Len(t, inputs, 1)
	assert.Equal(t, int32(0), atomic.LoadInt32(&externalHits), "mutating POST http_request must be dry-run simulated with zero real external calls")
	assert.True(t, inputs[0].RetrievalPassed)
	assert.Contains(t, inputs[0].Answer, "WF_ANS:年假政策|approved|true")
}

// TestTask231AutomationAllowsCompanyRootExternalDataSource covers PROD-P1-01.
func TestTask231AutomationAllowsCompanyRootExternalDataSource(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Tenant{}, &types.ExternalDataSource{}))

	rootID := uint64(1)
	require.NoError(t, db.Create(&types.Tenant{ID: 1, Name: "总公司", Status: types.DepartmentStatusActive}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 11, Name: "研发部", ParentID: &rootID, Status: types.DepartmentStatusActive}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 12, Name: "市场部", ParentID: &rootID, Status: types.DepartmentStatusActive}).Error)
	require.NoError(t, db.Create(&types.ExternalDataSource{ID: "ds-company", TenantID: 1, Name: "公司BI库", Driver: types.ExternalDBPostgres, Host: "10.0.0.1", Port: 5432, Database: "bi", Username: "ro", Enabled: true}).Error)
	require.NoError(t, db.Create(&types.ExternalDataSource{ID: "ds-dept12", TenantID: 12, Name: "市场私库", Driver: types.ExternalDBPostgres, Host: "10.0.0.2", Port: 5432, Database: "mkt", Username: "ro", Enabled: true}).Error)

	tenantRepo := repository.NewTenantRepository(db)
	tenantSvc := NewTenantService(tenantRepo, nil, nil)
	assistantDef := &types.CustomAgent{
		ID: types.BuiltinWeKnoraAssistantID, TenantID: 11, Name: "内置助理", IsBuiltin: true,
		Config: types.CustomAgentConfig{AgentMode: types.AgentModeSmartReasoning},
	}
	autoAgents := &stubWorkflowCustomAgentService{
		agents: map[uint64]map[string]*types.CustomAgent{
			11: {
				types.BuiltinWeKnoraAssistantID: assistantDef,
			},
		},
	}
	autoSvc := &AutomationService{db: db, agents: autoAgents, tenants: tenantSvc, cfg: DefaultAutomationConfig, now: time.Now}
	autoCtx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11))

	// Child department (11) referencing company-root (1) ExternalDataSource MUST succeed.
	_, err = autoSvc.validate(autoCtx, &types.Automation{
		TenantID:               11,
		Name:                   "研发部定时查公司BI",
		Instruction:            "查询昨日核心指标",
		Trigger:                types.AutomationTrigger{Type: types.AutomationTriggerCron, Expr: "0 9 * * *"},
		SessionMode:            types.AutomationSessionPerRun,
		MisfirePolicy:          types.AutomationPolicySkip,
		OverlapPolicy:          types.AutomationPolicySkip,
		AccessLevel:            types.AssistantAccessConfirm,
		ApprovalTimeoutMinutes: 60,
		DatasourceID:           "ds-company",
	})
	require.NoError(t, err)

	// Child department (11) referencing sibling department (12) ExternalDataSource MUST fail.
	_, err = autoSvc.validate(autoCtx, &types.Automation{
		TenantID:               11,
		Name:                   "越权查市场私库",
		Instruction:            "查询市场部机密",
		Trigger:                types.AutomationTrigger{Type: types.AutomationTriggerCron, Expr: "0 9 * * *"},
		SessionMode:            types.AutomationSessionPerRun,
		MisfirePolicy:          types.AutomationPolicySkip,
		OverlapPolicy:          types.AutomationPolicySkip,
		AccessLevel:            types.AssistantAccessConfirm,
		ApprovalTimeoutMinutes: 60,
		DatasourceID:           "ds-dept12",
	})
	require.Error(t, err)
}

// TestTask231IMApprovalDeptSecretFallbackAndBorrowTarget covers PROD-P1-02, PROD-P1-08, PROD-P1-10.
func TestTask231IMApprovalDeptSecretFallbackAndBorrowTarget(t *testing.T) {
	h := newApprovalTestHarness(t)
	ctx := context.Background()
	require.NoError(t, h.db.Exec(`
		CREATE TABLE IF NOT EXISTS im_channels (
			id VARCHAR(36) PRIMARY KEY,
			tenant_id INTEGER NOT NULL,
			agent_id VARCHAR(36) NOT NULL DEFAULT '',
			platform VARCHAR(20) NOT NULL,
			name VARCHAR(255) NOT NULL DEFAULT '',
			enabled INTEGER NOT NULL DEFAULT 1,
			mode VARCHAR(20) NOT NULL DEFAULT 'websocket',
			output_mode VARCHAR(20) NOT NULL DEFAULT 'stream',
			locale VARCHAR(16) NOT NULL DEFAULT '',
			knowledge_base_id VARCHAR(36) DEFAULT '',
			bot_identity VARCHAR(255) NOT NULL DEFAULT '',
			session_mode VARCHAR(20) NOT NULL DEFAULT 'user',
			credentials TEXT NOT NULL DEFAULT '{}',
			created_at DATETIME,
			updated_at DATETIME,
			deleted_at DATETIME
		);
	`).Error)

	// Create department-scoped DingTalk IMChannels for dept 11 (attacker/unrelated) and dept 12 (owning KB dept).
	dept11Secret := "dept11-unrelated-dingtalk-secret"
	dept12Secret := "dept12-owning-dingtalk-secret"
	cred11JSON, _ := json.Marshal(map[string]any{"client_secret": dept11Secret})
	cred12JSON, _ := json.Marshal(map[string]any{"client_secret": dept12Secret})
	require.NoError(t, h.db.Exec(
		`INSERT INTO im_channels (id, tenant_id, platform, enabled, credentials, updated_at) VALUES (?, ?, 'dingtalk', 1, ?, ?), (?, ?, 'dingtalk', 1, ?, ?)`,
		"im-ch-dept11", 11, string(cred11JSON), time.Now(),
		"im-ch-dept12", 12, string(cred12JSON), time.Now(),
	).Error)

	// Create a department KB in tenant 12 (市场部).
	require.NoError(t, h.db.Create(&types.KnowledgeBase{
		ID: "kb-dept12-borrow", TenantID: 12, Name: "市场资料库", Hierarchy: types.KBHierarchyDepartment,
	}).Error)

	// 1. PROD-P1-10: non-manager employee CANNOT request department-wide borrow target.
	emp1Caller := types.Caller{UserID: "emp-1", TenantID: 11, Role: types.TenantRoleContributor}
	_, err := h.borrowSvc.(*kbBorrowService).CreateBorrowRequestWithTarget(ctx, emp1Caller, []string{"kb-dept12-borrow"}, nil, "个人查资料", types.KBBorrowTargetDepartment)
	require.Error(t, err, "non-manager employee must not request department-wide borrow")

	// 2. Department manager (dept11-mgr) CAN request department-wide borrow target.
	mgr11Caller := types.Caller{UserID: "dept11-mgr", TenantID: 11, Role: types.TenantRoleAdmin}
	reqs, err := h.borrowSvc.(*kbBorrowService).CreateBorrowRequestWithTarget(ctx, mgr11Caller, []string{"kb-dept12-borrow"}, nil, "研发全员查市场资料", types.KBBorrowTargetDepartment)
	require.NoError(t, err)
	require.Len(t, reqs, 1)
	require.NotNil(t, reqs[0].Target)
	assert.Equal(t, types.KBBorrowTargetDepartment, *reqs[0].Target)

	// 3. PROD-P1-02: Borrow card belongs to owning KB's department (TenantID=12).
	card := &types.IMApprovalCard{
		ID:           "card-borrow-dept",
		TenantID:     12,
		ApprovalType: types.IMApprovalTypeBorrowRequest,
		BusinessID:   reqs[0].ID,
		Channel:      types.IMApprovalChannelDingTalk,
		ActionNonce:  "nonce-dept-fallback-1",
		Status:       "pending",
		ExpiresAt:    time.Now().Add(time.Hour),
	}
	require.NoError(t, h.cardRepo.Create(ctx, card))

	// Negative check: Dept 11's secret MUST NOT verify Dept 12's card (anti cross-tenant secret hijack).
	wrongDeptReq := makeSignedDingTalkReq(dept11Secret, "dt-admin", card.ActionNonce, types.IMApprovalDecisionApprove, time.Now())
	_, err = h.svc.HandleCallback(ctx, types.IMApprovalChannelDingTalk, wrongDeptReq)
	require.ErrorIs(t, err, ErrApprovalUnauthorized)

	// Positive check: Dept 12's own im_channels secret verifies Dept 12's card via fallback,
	// Company Root Admin (dt-admin) is authorized to approve, AND the grant preserves Target=="department"!
	rawReq := makeSignedDingTalkReq(dept12Secret, "dt-admin", card.ActionNonce, types.IMApprovalDecisionApprove, time.Now())
	cbRes, err := h.svc.HandleCallback(ctx, types.IMApprovalChannelDingTalk, rawReq)
	require.NoError(t, err, "owning department im_channels secret fallback + company root admin approval must succeed")
	assert.Equal(t, types.IMApprovalDecisionApprove, cbRes.Decision)

	var grants []types.KBBorrowGrant
	require.NoError(t, h.db.Where("kb_id = ? AND revoked_at IS NULL", "kb-dept12-borrow").Find(&grants).Error)
	require.Len(t, grants, 1)
	assert.Nil(t, grants[0].GranteeUserID, "IM approval must preserve department target instead of downgrading to self")
	require.NotNil(t, grants[0].GranteeTenantID)
	assert.Equal(t, uint64(11), *grants[0].GranteeTenantID)

	// 4. PROD-P1-10: Check notification written to requester's tenant (11, not source KB's tenant 12!).
	var notices []types.Notification
	require.NoError(t, h.db.Where("user_id = ?", "dept11-mgr").Find(&notices).Error)
	require.NotEmpty(t, notices)
	assert.Equal(t, uint64(11), notices[0].TenantID, "borrow decision notification must land in recipient's tenant")
}

// TestTask231DisabledDeptDataSourceSyncAndOrgLifecycleCascade covers PROD-P1-06.
func TestTask231DisabledDeptDataSourceSyncAndOrgLifecycleCascade(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Tenant{}, &types.Automation{}, &types.AutomationRun{}))

	rootID := uint64(1)
	require.NoError(t, db.Create(&types.Tenant{ID: 1, Name: "总公司", Status: types.DepartmentStatusActive}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 11, Name: "已停用部门", ParentID: &rootID, Status: types.DepartmentStatusDisabled}).Error)

	// Part A: DataSourceService.ProcessSync cancels sync cleanly when owning child dept is disabled.
	syncLog := &types.SyncLog{ID: "log-disabled-1", DataSourceID: "ds-1", TenantID: 11, Status: types.SyncLogStatusRunning}
	ds := &types.DataSource{ID: "ds-1", TenantID: 11, KnowledgeBaseID: "kb-1", Status: types.DataSourceStatusActive}
	dsSvc := &DataSourceService{
		dsRepo:      &stubTask231DSRepo{ds: ds},
		syncLogRepo: &stubTask231SyncLogRepo{log: syncLog},
		tenantRepo:  repository.NewTenantRepository(db),
	}
	syncPayload, _ := json.Marshal(&types.DataSourceSyncPayload{
		DataSourceID: "ds-1",
		SyncLogID:    "log-disabled-1",
	})
	err = dsSvc.ProcessSync(context.Background(), asynq.NewTask(types.TypeDataSourceSync, syncPayload))
	require.NoError(t, err)
	assert.Equal(t, types.SyncLogStatusCanceled, syncLog.Status)
	assert.Contains(t, syncLog.ErrorMessage, "disabled")

	// Part B: OrgLifecycle offboarding cascades to disable automations and cancel in-flight runs.
	require.NoError(t, db.Create(&types.Automation{
		ID: "auto-u1", TenantID: 11, OwnerUserID: "u-leaving", Name: "离职员工定时任务", Enabled: true,
		Instruction: "每日巡检",
		Trigger:     types.AutomationTrigger{Type: types.AutomationTriggerCron, Expr: "0 9 * * *"},
	}).Error)
	require.NoError(t, db.Create(&types.AutomationRun{
		ID: "run-u1", AutomationID: "auto-u1", TenantID: 11, Status: types.AutomationRunRunning,
	}).Error)

	tx := db.Begin()
	require.NoError(t, revokeWorkflowsAndAPIKeysOnLifecycle(tx, []uint64{11}, "u-leaving", time.Now().UTC(), "员工离职"))
	require.NoError(t, tx.Commit().Error)

	var a types.Automation
	require.NoError(t, db.First(&a, "id = ?", "auto-u1").Error)
	assert.False(t, a.Enabled)

	var r types.AutomationRun
	require.NoError(t, db.First(&r, "id = ?", "run-u1").Error)
	assert.Equal(t, types.AutomationRunCancelled, r.Status)
}

type stubTask231DSRepo struct {
	interfaces.DataSourceRepository
	ds *types.DataSource
}

func (r *stubTask231DSRepo) FindByID(_ context.Context, _ string) (*types.DataSource, error) {
	return r.ds, nil
}

type stubTask231SyncLogRepo struct {
	interfaces.SyncLogRepository
	log *types.SyncLog
}

func (r *stubTask231SyncLogRepo) FindByID(_ context.Context, _ string) (*types.SyncLog, error) {
	return r.log, nil
}
func (r *stubTask231SyncLogRepo) Update(_ context.Context, log *types.SyncLog) error {
	*r.log = *log
	return nil
}

// TestTask231AliasExpansionCompanyRootAndGraphRecallGrant covers PROD-P1-09.
func TestTask231AliasExpansionCompanyRootAndGraphRecallGrant(t *testing.T) {
	// 1. Child dept caller (tenant 11) searching dept KB (tenant 11) + borrowed KB (tenant 12)
	// must resolve real KB tenants (11, 12) AND include company root (1) for company aliases.
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Tenant{}))
	rootID := uint64(1)
	require.NoError(t, db.Create(&types.Tenant{ID: 1, Name: "总公司", Status: types.DepartmentStatusActive}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 11, Name: "研发部", ParentID: &rootID, Status: types.DepartmentStatusActive}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 12, Name: "市场部", ParentID: &rootID, Status: types.DepartmentStatusActive}).Error)

	kb11 := graphEnabledKB("kb-dept11")
	kb11.TenantID = 11
	kb12 := graphEnabledKB("kb-dept12")
	kb12.TenantID = 12

	var grantVerified bool
	var capturedQueries []string
	graphSpy := &grantCheckingGraphSpy{
		onSearch: func(ctx context.Context, kb *types.KnowledgeBase, req types.GraphSearchRequest) {
			if access.HasKBGrant(ctx, kb.ID, kb.TenantID, types.OrgRoleViewer) {
				grantVerified = true
			}
			capturedQueries = append(capturedQueries, req.Query)
		},
	}

	aliasSpy := &aliasExpansionSpy{result: nil} // 0 alias matches!
	kbSvc := &knowledgeBaseService{
		repo:                     &graphKBLookupStub{kbs: map[string]*types.KnowledgeBase{"kb-dept11": kb11, "kb-dept12": kb12}},
		tenantRepo:               repository.NewTenantRepository(db),
		entityAliasExpander:      aliasSpy,
		graphSubgraph:            graphSpy,
		graphHybridRetrievalGate: func(context.Context) bool { return true },
	}

	callerCtx := types.WithCaller(context.Background(), types.Caller{
		UserID: "u-dept11", TenantID: 11, Role: types.TenantRoleContributor,
	})
	targets := kbSvc.resolveExpansionTargets(callerCtx, []string{"kb-dept11", "kb-dept12"})
	tenantsFound := map[uint64]bool{}
	for _, tgt := range targets {
		tenantsFound[tgt.TenantID] = true
	}
	assert.True(t, tenantsFound[11], "must include dept 11 KB tenant")
	assert.True(t, tenantsFound[12], "must include borrowed dept 12 KB tenant")
	assert.True(t, tenantsFound[1], "must include company root tenant for company-wide aliases")

	// Even when 0 aliases match, applyEntityAliasExpansion must still run recallGraphSubgraph
	// using the original query AND inject access.HasKBGrant on ctx!
	_, _ = kbSvc.applyEntityAliasExpansion(callerCtx, "合同审批流程", []string{"kb-dept11"}, types.SearchParams{}, nil)
	assert.True(t, grantVerified, "recallGraphSubgraph must attach access.KBAccess grant so GraphSearchService does not fail 403")
	assert.Equal(t, []string{"合同审批流程"}, capturedQueries)
}

type grantCheckingGraphSpy struct {
	onSearch func(ctx context.Context, kb *types.KnowledgeBase, req types.GraphSearchRequest)
}

func (g *grantCheckingGraphSpy) Search(
	ctx context.Context, kb *types.KnowledgeBase, req types.GraphSearchRequest,
) (*types.GraphSearchResult, error) {
	if g.onSearch != nil {
		g.onSearch(ctx, kb, req)
	}
	return &types.GraphSearchResult{}, nil
}

// TestTask231MarketingGenerateImageEnforcesBudgetBlock covers PROD-P1-11.
func TestTask231MarketingGenerateImageEnforcesBudgetBlock(t *testing.T) {
	var upstreamHits int32
	imgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&upstreamHits, 1)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"b64_json": "AA=="}}})
	}))
	defer imgSrv.Close()

	svc := newMarketingService(nil, nil, nil)
	svc.SetBudgetService(&BudgetQuotaService{}) // non-nil enables budget gate check
	svc.channels = []imageChannel{{baseURL: imgSrv.URL, apiKey: "k", model: "gpt-image-1", priority: 10, weight: 1}}

	blockedCtx := types.WithBudgetDecision(context.Background(), &types.BudgetDecision{
		Blocked: true,
		Message: "月度预算已耗尽，停止生图",
	})
	_, err := svc.GenerateImage(blockedCtx, types.MarketingImageInput{Prompt: "生成新品海报"})
	require.Error(t, err)
	var appErr *werrors.AppError
	require.True(t, errors.As(err, &appErr))
	assert.Equal(t, http.StatusTooManyRequests, appErr.HTTPCode)
	assert.Equal(t, int32(0), atomic.LoadInt32(&upstreamHits), "budget-blocked GenerateImage must never hit upstream")
}

// TestTask231MyTodoDirectiveOpenExcludesRepliedAndFailed covers PROD-P2-07.
func TestTask231MyTodoDirectiveOpenExcludesRepliedAndFailed(t *testing.T) {
	assert.True(t, isDirectiveOpen(types.DirectiveStatusSent))
	assert.True(t, isDirectiveOpen(types.DirectiveStatusDelivered))
	assert.True(t, isDirectiveOpen(types.DirectiveStatusRead))
	assert.True(t, isDirectiveOpen(types.DirectiveStatusPendingConfirmation))
	assert.True(t, isDirectiveOpen(types.DirectiveStatusExecuting))
	assert.False(t, isDirectiveOpen(types.DirectiveStatusReplied))
	assert.False(t, isDirectiveOpen(types.DirectiveStatusFailed))
	assert.False(t, isDirectiveOpen(types.DirectiveStatusCompleted))
}

type asyncQuickAnswerSessionStub struct {
	interfaces.SessionService
}

func (s *asyncQuickAnswerSessionStub) KnowledgeQA(ctx context.Context, _ *types.QARequest, bus *event.EventBus) error {
	go func() {
		time.Sleep(25 * time.Millisecond)
		_ = bus.Emit(ctx, event.Event{
			Type: event.EventAgentFinalAnswer,
			Data: event.AgentFinalAnswerData{Content: "异步知识库回复", Done: true},
		})
	}()
	return nil
}

// TestTask231QuickAnswerSubAgentWaitsForAsyncStream verifies Blind Review P0-1:
// quick-answer sub-agents wait for KnowledgeQA's async stream completion instead of returning empty / racing.
func TestTask231QuickAnswerSubAgentWaitsForAsyncStream(t *testing.T) {
	runner := NewSessionWorkflowSubAgentRunner(&asyncQuickAnswerSessionStub{})
	ag := &types.CustomAgent{
		ID:       "ag-quick",
		TenantID: 10,
		Name:     "快速问答助手",
		Config:   types.CustomAgentConfig{AgentMode: types.AgentModeQuickAnswer},
	}
	answer, _, err := runner.RunWorkflowSubAgent(context.Background(), 10, "u-1", ag, "什么是年假？")
	require.NoError(t, err)
	assert.Equal(t, "异步知识库回复", answer)
}

// TestTask231CompanyRootAdminRunsChildDeptWorkflowEval verifies Blind Review P1-3:
// non-SystemAdmin Company Root Owners/Admins can run child-department workflows for release-gate eval.
func TestTask231CompanyRootAdminRunsChildDeptWorkflowEval(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Tenant{}, &types.TenantMember{}, &types.User{}))
	rootID := uint64(1)
	require.NoError(t, db.Create(&types.Tenant{ID: 1, Name: "总公司", Status: types.DepartmentStatusActive}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 11, Name: "研发部", ParentID: &rootID, Status: types.DepartmentStatusActive}).Error)
	require.NoError(t, db.Create(&types.User{ID: "u-root-owner", Username: "rootowner", Email: "ro@ff.local", PasswordHash: "x", TenantID: 1, IsActive: true, IsSystemAdmin: false}).Error)
	require.NoError(t, db.Create(&types.TenantMember{UserID: "u-root-owner", TenantID: 1, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive, JoinedAt: time.Now()}).Error)

	tenantRepo := repository.NewTenantRepository(db)
	memberRepo := repository.NewTenantMemberRepository(db)
	userRepo := repository.NewUserRepository(db)
	tenantSvc := NewTenantService(tenantRepo, nil, nil)
	memberSvc := NewTenantMemberService(memberRepo, nil, nil, nil)
	userSvc := NewUserService(nil, userRepo, nil, tenantSvc, memberSvc, nil)

	wfSvc, _ := newTestWorkflowService(t)
	wfSvc.SetTenantService(tenantSvc)
	wfSvc.SetIdentityValidators(userSvc, memberSvc)

	hydrated, err := wfSvc.validateAndHydrateActorContext(context.Background(), 11, "u-root-owner")
	require.NoError(t, err)
	caller := types.CallerFromContext(hydrated)
	assert.Equal(t, uint64(11), caller.TenantID)
	assert.Equal(t, types.TenantRoleOwner, caller.Role)
}

// TestTask231HealthOverviewDecryptsEncryptedIMCredentials verifies Blind Review P1-9:
// probeIMChannels decrypts AES-GCM encrypted im_channels.credentials rows.
func TestTask231HealthOverviewDecryptsEncryptedIMCredentials(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "test-aes-key-32-bytes-stage16-ok")
	t.Setenv("DINGTALK_APPROVAL_CALLBACK_SECRET", "")
	t.Setenv("DINGTALK_APP_SECRET", "")
	t.Setenv("DINGTALK_APPROVAL_CALLBACK_TOKEN", "")
	t.Setenv("DINGTALK_CALLBACK_TOKEN", "")
	t.Setenv("FEISHU_VERIFICATION_TOKEN", "")
	t.Setenv("FEISHU_ENCRYPT_KEY", "")
	t.Setenv("WECOM_TOKEN", "")

	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`
		CREATE TABLE im_channels (
			id VARCHAR(36) PRIMARY KEY,
			tenant_id INTEGER NOT NULL,
			agent_id VARCHAR(36) NOT NULL DEFAULT '',
			platform VARCHAR(20) NOT NULL,
			name VARCHAR(255) NOT NULL DEFAULT '',
			enabled INTEGER NOT NULL DEFAULT 1,
			mode VARCHAR(20) NOT NULL DEFAULT 'websocket',
			output_mode VARCHAR(20) NOT NULL DEFAULT 'stream',
			locale VARCHAR(16) NOT NULL DEFAULT '',
			knowledge_base_id VARCHAR(36) DEFAULT '',
			bot_identity VARCHAR(255) NOT NULL DEFAULT '',
			session_mode VARCHAR(20) NOT NULL DEFAULT 'user',
			credentials TEXT NOT NULL DEFAULT '{}',
			created_at DATETIME,
			updated_at DATETIME,
			deleted_at DATETIME
		);
	`).Error)
	encCreds, encErr := secutils.EncryptJSONCredentialsEnvelope([]byte(`{"app_secret":"dt-secret-val","client_id":"cli-1"}`))
	require.NoError(t, encErr)
	require.NoError(t, db.Exec(
		`INSERT INTO im_channels (id, tenant_id, platform, enabled, credentials, updated_at) VALUES (?, ?, 'dingtalk', 1, ?, ?)`,
		"im-enc-1", 1, string(encCreds), time.Now(),
	).Error)

	// Verify DB row is indeed encrypted at rest
	var raw string
	require.NoError(t, db.Table("im_channels").Select("credentials").Where("id = ?", "im-enc-1").Scan(&raw).Error)
	assert.Contains(t, raw, "__enc_v1")

	ho := &HealthOverviewService{db: db}
	comp := ho.probeIMChannels(context.Background())
	assert.Equal(t, types.HealthStatusHealthy, comp.Status)
}
