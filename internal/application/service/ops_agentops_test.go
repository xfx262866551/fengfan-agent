package service

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type stubNoAnswerRepo struct {
	interfaces.NoAnswerRecordRepository
	mu   sync.Mutex
	rows []*types.NoAnswerRecord
}

func (s *stubNoAnswerRepo) Create(_ context.Context, r *types.NoAnswerRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *r
	s.rows = append(s.rows, &cp)
	return nil
}

type stubQualityRepo struct {
	docs []*interfaces.ZeroHitDocRow
}

func (q *stubQualityRepo) ZeroHitDocs(_ context.Context, scopeTenantIDs []uint64, _ time.Time, _, _ int) ([]*interfaces.ZeroHitDocRow, error) {
	allow := map[uint64]bool{}
	for _, id := range scopeTenantIDs {
		allow[id] = true
	}
	var out []*interfaces.ZeroHitDocRow
	for _, d := range q.docs {
		if allow[d.TenantID] {
			out = append(out, d)
		}
	}
	return out, nil
}

func setupOpsAgentOpsTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	require.NoError(t, db.AutoMigrate(
		&types.AgentTrajectory{},
		&types.WorkflowDefinition{},
		&types.WorkflowRun{},
		&types.WorkflowNodeExecution{},
		&types.LLMUsage{},
		&types.AuditLog{},
		&types.NoAnswerRecord{},
		&types.MessageFeedback{},
		&types.DocumentWorkflow{},
		&types.AutomationRun{},
		&types.SupervisorDirective{},
	))
	return db
}

func TestSearchZeroHitRecorder_AgentModeDedupReasonsAndEvalSkip(t *testing.T) {
	sink := &stubNoAnswerRepo{}
	rec := NewSearchZeroHitRecorder(sink)

	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11))
	ctx = context.WithValue(ctx, types.SessionIDContextKey, "sess-alpha")
	ctx = types.WithCaller(ctx, types.Caller{TenantID: 11, UserID: "u-emp", Role: types.TenantRoleViewer})

	// 1) Normal zero-hit -> records "no_results"
	rec.RecordSearchZeroHit(ctx, "  出差补贴标准是多少  ", 0)
	// Duplicate normalized query in same session within window -> deduplicated!
	rec.RecordSearchZeroHit(ctx, "出差补贴标准是多少", 0)
	// 2) Different query rejected by reranker -> records "low_confidence"
	rec.RecordSearchZeroHit(ctx, "海外差旅签证报销", 3)

	// 3) Eval benchmark contexts MUST NOT pollute no_answer_records!
	evalCtx1 := context.WithValue(ctx, types.EvalSuperviseKBsContextKey, map[string]struct{}{"kb-1": {}})
	rec.RecordSearchZeroHit(evalCtx1, "高管薪酬负对照题", 0)
	evalCtx2 := types.WithUsageScene(ctx, types.SceneEval)
	rec.RecordSearchZeroHit(evalCtx2, "评测黄金集负对照题", 0)

	sink.mu.Lock()
	defer sink.mu.Unlock()
	require.Len(t, sink.rows, 2)
	assert.NotEmpty(t, sink.rows[0].ID)
	assert.NotEmpty(t, sink.rows[1].ID)
	assert.NotEqual(t, sink.rows[0].ID, sink.rows[1].ID)
	assert.Equal(t, "no_results", sink.rows[0].Reason)
	assert.Equal(t, "web_agent", sink.rows[0].Channel)
	assert.Equal(t, "sess-alpha", sink.rows[0].SessionID)
	assert.Equal(t, "low_confidence", sink.rows[1].Reason)
}

func TestOpsAgentOps_TraceTimelinePrivacyAndRBAC_OutcomesAndBlindSpots(t *testing.T) {
	db := setupOpsAgentOpsTestDB(t)
	now := time.Now().UTC()

	rootID := uint64(1)
	deptRD := uint64(11)
	deptFin := uint64(12)
	tenants := &opsTenantsStub{
		root: &types.Tenant{ID: rootID, Name: "总公司", Status: "active"},
		all: []*types.Tenant{
			{ID: rootID, Name: "总公司", Status: "active"},
			{ID: deptRD, Name: "研发部", ParentID: &rootID, Status: "active"},
			{ID: deptFin, Name: "财务部", ParentID: &rootID, Status: "active"},
		},
	}
	members := &opsMembersStub{
		byUser: map[string][]*types.TenantMember{
			"u-company-admin": {{UserID: "u-company-admin", TenantID: rootID, Role: types.TenantRoleOwner}},
			"u-rd-admin":      {{UserID: "u-rd-admin", TenantID: deptRD, Role: types.TenantRoleAdmin}},
			"u-viewer":        {{UserID: "u-viewer", TenantID: deptRD, Role: types.TenantRoleViewer}},
		},
	}
	auditSink := &stubGateAuditSink{}
	opsSvc := NewOpsService(repository.NewOpsRepository(db), tenants, members, nil)
	opsSvc.SetAnalyticsRepository(repository.NewOpsAnalyticsRepository(db))
	opsSvc.SetKnowledgeQualityRepository(&stubQualityRepo{
		docs: []*interfaces.ZeroHitDocRow{
			{KnowledgeID: "doc-rd-1", Title: "研发规范V1.pdf", KnowledgeBaseID: "kb-rd", TenantID: deptRD, HitCount: 0, CreatedAt: now},
			{KnowledgeID: "doc-fin-1", Title: "财务制度V2.pdf", KnowledgeBaseID: "kb-fin", TenantID: deptFin, HitCount: 0, CreatedAt: now},
		},
	})
	opsSvc.SetAuditService(auditSink)

	// Seed correlated 4-table trace in DeptRD (11) WITH sensitive text in workflow input/output & audit details
	stepsBytes, _ := json.Marshal([]types.ToolStep{
		{Step: 1, Tool: "search_knowledge", DurationMS: 320, RetryAttempt: 1, Success: true, ArgsDigest: `{"knowledge_base_id":"kb-rd"}`},
		{Step: 2, Tool: "run_agent_workflow", DurationMS: 950, RetryAttempt: 1, Success: true, ArgsDigest: `{"workflow_id":"wf-rd-1"}`},
	})
	require.NoError(t, db.Create(&types.AgentTrajectory{
		TenantID:        deptRD,
		SessionID:       "sess-rd-100",
		RequestID:       "req-rd-100",
		UserID:          "u-viewer",
		AgentID:         "ag-rd",
		TotalSteps:      2,
		ToolSequence:    string(stepsBytes),
		RetryCount:      0,
		TotalDurationMS: 1270,
		Outcome:         types.AgentTrajectoryCompleted,
		CreatedAt:       now.Add(-2 * time.Minute),
	}).Error)

	started := now.Add(-110 * time.Second)
	finished := now.Add(-100 * time.Second)
	require.NoError(t, db.Create(&types.WorkflowRun{
		ID:              "wfrun-rd-100",
		WorkflowID:      "wf-rd-1",
		WorkflowVersion: 1,
		TenantID:        deptRD,
		SessionID:       "sess-rd-100",
		RequestID:       "req-rd-100",
		TriggerType:     "agent_tool",
		Status:          types.WorkflowRunCompleted,
		Input:           types.WorkflowJSON{"secret_prompt": "TOP_SECRET_USER_PROMPT_DO_NOT_LEAK"},
		Output:          types.WorkflowJSON{"secret_answer": "TOP_SECRET_MODEL_ANSWER_DO_NOT_LEAK"},
		StartedAt:       &started,
		CompletedAt:     &finished,
		CreatedAt:       started,
	}).Error)
	require.NoError(t, db.Create(&types.WorkflowNodeExecution{
		ID:         "node-exec-1",
		RunID:      "wfrun-rd-100",
		NodeID:     "llm-node-1",
		NodeType:   types.WorkflowNodeLLM,
		NodeLabel:  "生成审批摘要",
		Status:     types.WorkflowRunCompleted,
		Attempt:    1,
		Input:      types.WorkflowJSON{"prompt": "TOP_SECRET_NODE_INPUT_DO_NOT_LEAK"},
		Output:     types.WorkflowJSON{"text": "TOP_SECRET_NODE_OUTPUT_DO_NOT_LEAK"},
		DurationMs: 1480,
		StartedAt:  &started,
		CreatedAt:  started,
	}).Error)
	require.NoError(t, db.Create(&types.LLMUsage{
		ID:                  "llm-1",
		TenantID:            deptRD,
		UserID:              "u-viewer",
		Provider:            "deepseek",
		Model:               "deepseek-chat",
		ModelID:             "m-backup",
		FailoverFromModelID: "m-primary",
		InputTokens:         1200,
		OutputTokens:        800,
		Scene:               types.SceneChatAgent,
		SessionID:           "sess-rd-100",
		RequestID:           "req-rd-100",
		DurationMS:          600,
		EstimatedCostMicros: 4000,
		CreatedAt:           now.Add(-105 * time.Second),
	}).Error)
	require.NoError(t, db.Create(&types.AuditLog{
		TenantID:    deptRD,
		ActorUserID: "u-viewer",
		Action:      "workflow.run_started",
		ScopeType:   "session",
		ScopeID:     "sess-rd-100",
		TargetType:  "agent_workflow",
		TargetID:    "wfrun-rd-100",
		Outcome:     types.AuditOutcomeSuccess,
		Details:     types.JSON(`{"private_note":"TOP_SECRET_AUDIT_DETAIL_DO_NOT_LEAK"}`),
		CreatedAt:   now.Add(-109 * time.Second),
	}).Error)

	// Seed a separate trace in DeptFin (12) to test cross-department isolation
	require.NoError(t, db.Create(&types.WorkflowRun{
		ID:         "wfrun-fin-200",
		WorkflowID: "wf-fin-1",
		TenantID:   deptFin,
		SessionID:  "sess-fin-200",
		RequestID:  "req-fin-200",
		Status:     types.WorkflowRunCompleted,
		CreatedAt:  now.Add(-1 * time.Minute),
	}).Error)

	// Seed business outcomes & blind spots
	require.NoError(t, db.Create(&types.DocumentWorkflow{
		ID: "docwf-1", TenantID: deptRD, OwnerUserID: "u-viewer", Title: "立项报告", DocType: "report", Status: "approved", CreatedAt: now, UpdatedAt: now,
	}).Error)
	require.NoError(t, db.Create(&types.AutomationRun{
		ID: "autorun-1", AutomationID: "auto-1", TenantID: deptRD, Status: "succeeded", CreatedAt: now,
	}).Error)
	require.NoError(t, db.Create(&types.SupervisorDirective{
		ID: "dir-h1", CompanyTenantID: rootID, TargetDeptTenantID: deptRD, SenderUserID: "u-rd-admin", TargetUserID: "u-viewer", TargetKind: "human", Status: "completed", Title: "t", Content: "c", CreatedAt: now, UpdatedAt: now,
	}).Error)
	require.NoError(t, db.Create(&types.SupervisorDirective{
		ID: "dir-ai1", CompanyTenantID: rootID, TargetDeptTenantID: deptRD, SenderUserID: "u-rd-admin", TargetKind: "ai_agent", TargetEntityID: "ag-rd", Status: "completed", Title: "t", Content: "c", CreatedAt: now, UpdatedAt: now,
	}).Error)
	require.NoError(t, db.Create(&types.NoAnswerRecord{
		ID: "na-rd-1", TenantID: deptRD, UserID: "u-viewer", Question: "员工私密提问手机13900001111差旅标准", SessionID: "sess-rd-100", Reason: "no_results", CreatedAt: now,
	}).Error)
	require.NoError(t, db.Create(&types.MessageFeedback{
		ID: "fb-1", TenantID: deptRD, UserID: "u-viewer", SessionID: "sess-rd-100", MessageID: "m-1", Question: "过期报销单", Rating: "down", Reason: "outdated", UsedInGolden: false, CreatedAt: now,
	}).Error)

	ctx := context.Background()
	since := now.Add(-24 * time.Hour)
	until := now.Add(time.Hour)

	// A) Viewer MUST get ErrOpsForbidden
	_, err := opsSvc.ResolveScope(ctx, &types.Caller{UserID: "u-viewer", TenantID: deptRD, Role: types.TenantRoleViewer})
	require.ErrorIs(t, err, ErrOpsForbidden)

	// B) DeptRD Admin: can view DeptRD timeline, ZERO secret strings in JSON, CANNOT view DeptFin timeline (even mixed with own session_id!)
	rdScope, err := opsSvc.ResolveScope(ctx, &types.Caller{UserID: "u-rd-admin", TenantID: deptRD, Role: types.TenantRoleAdmin})
	require.NoError(t, err)

	_, err = opsSvc.TraceTimeline(ctx, rdScope, repository.OpsTimelineQuery{WorkflowRunID: "wfrun-fin-200"})
	require.ErrorIs(t, err, ErrOpsForbidden, "DeptAdmin probing another department's workflow_run_id must get 403")

	_, err = opsSvc.TraceTimeline(ctx, rdScope, repository.OpsTimelineQuery{SessionID: "sess-rd-100", WorkflowRunID: "wfrun-fin-200"})
	require.ErrorIs(t, err, ErrOpsForbidden, "Combined valid session_id + cross-dept workflow_run_id must still get 403")

	tl, err := opsSvc.TraceTimeline(ctx, rdScope, repository.OpsTimelineQuery{SessionID: "sess-rd-100"})
	require.NoError(t, err)
	assert.Equal(t, 2, tl.Summary.ToolStepCount)
	assert.Equal(t, 1, tl.Summary.WorkflowNodeCount)
	assert.Equal(t, 1, tl.Summary.LLMCallCount)
	assert.Equal(t, 1, tl.Summary.AuditEventCount)
	assert.Equal(t, 1, tl.Summary.ModelFailoverCount)
	assert.Equal(t, "workflow_node", tl.Summary.BottleneckKind)
	assert.Equal(t, "生成审批摘要", tl.Summary.BottleneckName)
	assert.Equal(t, int64(1480), tl.Summary.BottleneckDurationMS)

	rawTL, err := json.Marshal(tl)
	require.NoError(t, err)
	jsonStr := string(rawTL)
	assert.NotContains(t, jsonStr, "TOP_SECRET_USER_PROMPT_DO_NOT_LEAK")
	assert.NotContains(t, jsonStr, "TOP_SECRET_MODEL_ANSWER_DO_NOT_LEAK")
	assert.NotContains(t, jsonStr, "TOP_SECRET_NODE_INPUT_DO_NOT_LEAK")
	assert.NotContains(t, jsonStr, "TOP_SECRET_NODE_OUTPUT_DO_NOT_LEAK")
	assert.NotContains(t, jsonStr, "TOP_SECRET_AUDIT_DETAIL_DO_NOT_LEAK")

	// C) Outcomes & Unit Economics
	coScope, err := opsSvc.ResolveScope(ctx, &types.Caller{UserID: "u-company-admin", TenantID: rootID, Role: types.TenantRoleOwner})
	require.NoError(t, err)
	outcomes, err := opsSvc.Outcomes(ctx, coScope, 0, since, until)
	require.NoError(t, err)
	assert.Equal(t, int64(1), outcomes.DocApprovedOrPublished)
	assert.Equal(t, int64(2), outcomes.WorkflowRunsCompleted) // 1 in RD + 1 in Fin
	assert.Equal(t, int64(1), outcomes.AutomationRunsSucceeded)
	assert.Equal(t, int64(1), outcomes.HumanDirectivesCompleted)
	assert.Equal(t, int64(1), outcomes.AIDirectivesCompleted)
	assert.Equal(t, int64(1), outcomes.AgentCompletedTurns)
	assert.Equal(t, int64(7), outcomes.TotalClosedTasks)
	assert.Equal(t, int64(2000), outcomes.TotalTokens)
	assert.Equal(t, int64(4000), outcomes.TotalCostMicros)
	assert.Equal(t, int64(2000/7), outcomes.AvgTokensPerClosedTask)

	// D) Blind Spots: DeptAdmin gets 0 question clusters; CompanyAdmin gets PII-masked clusters
	rdBlind, err := opsSvc.BlindSpots(ctx, rdScope, 0, since, until)
	require.NoError(t, err)
	assert.Equal(t, int64(1), rdBlind.TotalNoAnswer)
	assert.Equal(t, int64(1), rdBlind.TotalThumbsDown)
	assert.Equal(t, int64(1), rdBlind.ZeroHitDocCount)
	assert.Empty(t, rdBlind.TopUnansweredClusters, "DeptAdmin must NEVER receive employee raw or clustered questions")

	coBlind, err := opsSvc.BlindSpots(ctx, coScope, 0, since, until)
	require.NoError(t, err)
	require.Len(t, coBlind.TopUnansweredClusters, 1)
	assert.NotContains(t, coBlind.TopUnansweredClusters[0].QuestionMasked, "13900001111", "Phone PII must be masked even for CompanyAdmin")
	assert.Equal(t, int64(2), coBlind.ZeroHitDocCount)

	// CompanyAdmin drilling down into DeptRD (departmentTenantID=11) still gets DeptRD's masked clusters!
	coDeptBlind, err := opsSvc.BlindSpots(ctx, coScope, deptRD, since, until)
	require.NoError(t, err)
	require.Len(t, coDeptBlind.TopUnansweredClusters, 1)
	assert.Equal(t, int64(1), coDeptBlind.ZeroHitDocCount)

	// E) Multi-turn isolation: add a second turn (req-rd-101, 0 tokens, no failover) inside the SAME session "sess-rd-100"
	require.NoError(t, db.Create(&types.AgentTrajectory{
		TenantID:        deptRD,
		SessionID:       "sess-rd-100",
		RequestID:       "req-rd-101",
		UserID:          "u-viewer",
		AgentID:         "ag-rd",
		TotalSteps:      1,
		ToolSequence:    `[{"step":1,"tool":"list_documents","duration_ms":90,"retry_attempt":1,"success":true}]`,
		Outcome:         types.AgentTrajectoryCompleted,
		TotalDurationMS: 90,
		CreatedAt:       now.Add(-10 * time.Second),
	}).Error)

	// Single-turn timeline by RequestID="req-rd-101" must NOT pull in Turn 1's 2000 tokens or workflow node!
	turn2TL, err := opsSvc.TraceTimeline(ctx, rdScope, repository.OpsTimelineQuery{
		SessionID: "sess-rd-100",
		RequestID: "req-rd-101",
	})
	require.NoError(t, err)
	assert.Equal(t, 1, turn2TL.Summary.ToolStepCount)
	assert.Equal(t, 0, turn2TL.Summary.WorkflowNodeCount)
	assert.Equal(t, int64(0), turn2TL.Summary.TotalInputTokens)
	assert.Equal(t, 0, turn2TL.Summary.ModelFailoverCount)

	// ListTraces with HasFailover=true must return ONLY req-rd-100, NOT req-rd-101!
	failoverTraces, err := opsSvc.Traces(ctx, rdScope, 0, repository.OpsTraceFilter{
		Since:       since,
		Until:       until,
		HasFailover: true,
		Limit:       20,
	})
	require.NoError(t, err)
	require.Len(t, failoverTraces, 1)
	assert.Equal(t, "req-rd-100", failoverTraces[0].RequestID)

	// F) CountNoAnswerByScope: root tenant rolls up child depts; child dept scopes strictly to itself!
	require.NoError(t, db.Create(&types.NoAnswerRecord{
		ID: "na-fin-1", TenantID: deptFin, UserID: "u-fin", Question: "财务专属盲区", Reason: "low_confidence", CreatedAt: now,
	}).Error)
	coCaller := types.Caller{UserID: "u-company-admin", TenantID: rootID, Role: types.TenantRoleOwner}
	rootCounts, handled, err := opsSvc.CountNoAnswerByScope(ctx, &coCaller, rootID, since)
	require.NoError(t, err)
	require.True(t, handled)
	assert.Equal(t, int64(1), rootCounts["no_results"])
	assert.Equal(t, int64(1), rootCounts["low_confidence"])

	rdOnlyCounts, handled, err := opsSvc.CountNoAnswerByScope(ctx, &coCaller, deptRD, since)
	require.NoError(t, err)
	require.True(t, handled)
	assert.Equal(t, int64(1), rdOnlyCounts["no_results"])
	assert.Equal(t, int64(0), rdOnlyCounts["low_confidence"], "DeptRD stats must not sum DeptFin no_answer_records")
}
