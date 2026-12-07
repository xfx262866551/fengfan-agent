package service

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAuditR1R2Remediation_QuotaMultiScopeRollbackAndIdempotentRequest locks #1:
//  1. When a child department block policy rejects a request, any company-level prededuction
//     already reserved in the same Evaluate loop is rolled back immediately (zero leak).
//  2. Multiple Evaluate calls under the same request_id reserve only once, and multi-step
//     RecordUsageDelta calls under that request_id release only once (never eating peer slots).
func TestAuditR1R2Remediation_QuotaMultiScopeRollbackAndIdempotentRequest(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	svc, _, _, _, _ := newTestBudgetQuotaSvc()
	svc.SetRedisClient(rdb)
	ctx := context.Background()

	rootAdmin := types.Caller{TenantID: 1, UserID: "admin"}
	deptAdmin := types.Caller{TenantID: 11, UserID: "zhangsan"}
	empA := types.Caller{TenantID: 11, UserID: "lisi"}

	// Company limit 100K (plenty of room), Dept 11 limit 4K (only 1 slot!).
	_, err := svc.Create(ctx, rootAdmin, BudgetQuotaCreateInput{
		ScopeType: "company", ScopeID: "1",
		MonthlyTokenLimit: 100_000, OverLimitAction: "block",
	})
	require.NoError(t, err)
	_, err = svc.Create(ctx, deptAdmin, BudgetQuotaCreateInput{
		ScopeType: "department", DepartmentTenantID: 11,
		MonthlyTokenLimit: 4_000, OverLimitAction: "block",
	})
	require.NoError(t, err)

	// Request 1 (with request_id="req-1") consumes the single 4K department slot.
	ctxReq1 := context.WithValue(ctx, types.RequestIDContextKey, "req-1")
	dec1, err := svc.Evaluate(ctxReq1, empA)
	require.NoError(t, err)
	require.False(t, dec1.Blocked)

	// Second Evaluate on the SAME request_id="req-1" (simulating handler -> service -> model) must NOT double-reserve!
	dec1Repeat, err := svc.Evaluate(ctxReq1, empA)
	require.NoError(t, err)
	require.False(t, dec1Repeat.Blocked)

	monthKey, _, _ := monthWindowFor(svc.now())
	compKey := budgetInflightKey(1, monthKey, types.BudgetScopeCompany, "1")
	deptKey := budgetInflightKey(1, monthKey, types.BudgetScopeDepartment, "11")
	compVal, _ := rdb.Get(ctx, compKey).Int64()
	deptVal, _ := rdb.Get(ctx, deptKey).Int64()
	assert.Equal(t, int64(4_000), compVal, "same request_id must reserve company inflight once")
	assert.Equal(t, int64(4_000), deptVal, "same request_id must reserve dept inflight once")

	// Request 2 (different request_id="req-2") hits Dept 11 block -> Company +4000 MUST be rolled back to 4,000!
	for i := 0; i < 5; i++ {
		ctxBlocked := context.WithValue(ctx, types.RequestIDContextKey, "req-blocked")
		decBlocked, bErr := svc.Evaluate(ctxBlocked, empA)
		require.NoError(t, bErr)
		require.True(t, decBlocked.Blocked)
	}
	compAfterBlock, _ := rdb.Get(ctx, compKey).Int64()
	assert.Equal(t, int64(4_000), compAfterBlock, "blocked department calls must never leak company inflight tokens")

	// Meanwhile an employee in another department (or root) reserves +4000 -> company becomes 8,000.
	ctxPeer := context.WithValue(ctx, types.RequestIDContextKey, "req-peer")
	decPeer, err := svc.Evaluate(ctxPeer, rootAdmin)
	require.NoError(t, err)
	require.False(t, decPeer.Blocked)
	compWithPeer, _ := rdb.Get(ctx, compKey).Int64()
	assert.Equal(t, int64(8_000), compWithPeer)

	// Multi-step Agent under req-1 records 3 LLM tool steps -> must release req-1's 4,000 ONCE, leaving peer's 4,000 intact!
	for step := 0; step < 3; step++ {
		svc.RecordUsageDelta(&types.LLMUsage{
			TenantID: 11, UserID: "lisi", RequestID: "req-1",
			InputTokens: 300, OutputTokens: 200, CreatedAt: svc.now(),
		})
	}
	require.Eventually(t, func() bool {
		cur, gErr := rdb.Get(ctx, compKey).Int64()
		return gErr == nil && cur == 4_000
	}, time.Second, 15*time.Millisecond, "multi-step agent turn must not eat peer's 4,000 inflight reservation")
}

// TestAuditR1R2Remediation_StatelessS3SessionsNeverCollide locks #3:
// Two callers sharing the same API key without user/X-Session-ID sending identical first messages
// must get distinct random session IDs and never share conversation history.
func TestAuditR1R2Remediation_StatelessS3SessionsNeverCollide(t *testing.T) {
	sessSvc := &stubSimpleChatSessionSvc{
		sessions: map[string]*types.Session{},
		qaHandler: func(ctx context.Context, _ *types.QARequest, bus *event.EventBus) error {
			// Simulate real KnowledgeQA async streaming goroutine returning before chunks complete!
			go func() {
				time.Sleep(15 * time.Millisecond)
				_ = bus.Emit(ctx, event.Event{
					Type: event.EventAgentFinalAnswer,
					Data: event.AgentFinalAnswerData{Content: "ok-"},
				})
				time.Sleep(10 * time.Millisecond)
				_ = bus.Emit(ctx, event.Event{
					Type: event.EventAgentFinalAnswer,
					Data: event.AgentFinalAnswerData{Content: "done", Done: true},
				})
			}()
			return nil
		},
	}
	agentSvc := &stubSimpleChatAgentSvc{
		agents: map[string]*types.CustomAgent{
			"ag-1": {ID: "ag-1", Name: "公开助手", TenantID: 10, Visibility: "department"},
		},
	}
	scs := NewSimpleChatService(sessSvc, nil, agentSvc, nil)
	ctxKey := types.WithTenantAPIKeyScope(context.Background(), types.TenantAPIKeyScope{
		KeyID: 9, ScopeType: types.APIKeyScopeTenant, FullAccess: true,
	})

	r1, err := scs.ExecuteChat(ctxKey, 10, "ag-1", []types.OpenAIChatMessage{
		{Role: "user", Content: "你好"},
		{Role: "assistant", Content: "您好"},
		{Role: "user", Content: "查我的薪资单"},
	}, nil)
	require.NoError(t, err)

	r2, err := scs.ExecuteChat(ctxKey, 10, "ag-1", []types.OpenAIChatMessage{
		{Role: "user", Content: "你好"},
		{Role: "assistant", Content: "您好"},
		{Role: "user", Content: "明天天气如何"},
	}, nil)
	require.NoError(t, err)
	require.NotEqual(t, r1.SessionID, r2.SessionID, "stateless API calls without user/X-Session-ID must never share session IDs")
}

// TestAuditR1R2Remediation_WorkflowSecurityHeadersParallelApprovalAndPrune locks #4, #5, #8, #12, #13, #17.
func TestAuditR1R2Remediation_WorkflowSecurityHeadersParallelApprovalAndPrune(t *testing.T) {
	// 1. #4: Workflow SSRF blocks internal sidecars even when SSRF_WHITELIST_EXTRA allowlists them for system connectors.
	t.Setenv("SSRF_WHITELIST_EXTRA", "qdrant,weaviate,minio,127.0.0.1")
	require.Error(t, utils.ValidateWorkflowEgressURLForSSRF("http://127.0.0.1:6333/collections"))
	require.Error(t, utils.ValidateWorkflowEgressURLForSSRF("http://localhost:9000/bucket"))

	// 2. #5: Code template escaping neutralizes JS ${} and Bash single-quote breakout.
	st := newWorkflowRuntimeState(map[string]any{
		"js_inj":   "${process.env.SECRET}",
		"bash_inj": "'$(touch /tmp/pwned)'",
	}, nil)
	jsCode := RenderSafeCodeTemplateForLanguage("javascript", "const a = `{{input.js_inj}}`;", st)
	assert.Contains(t, jsCode, `\${process.env.SECRET}`)
	bashCode := RenderSafeCodeTemplateForLanguage("bash", "echo '{{input.bash_inj}}'", st)
	assert.Contains(t, bashCode, `'\''$(touch /tmp/pwned)'\''`)

	svc, repo := newTestWorkflowService(t)
	userSvc := &stubActiveUserService{
		users: map[string]*types.User{
			"u-owner": {ID: "u-owner", IsActive: true},
			"u-peer":  {ID: "u-peer", IsActive: true},
			"u-admin": {ID: "u-admin", IsActive: true},
			"u-ap2":   {ID: "u-ap2", IsActive: true},
		},
	}
	memberSvc := &stubActiveMemberService{
		members: map[uint64]map[string]*types.TenantMember{
			10: {
				"u-owner": {UserID: "u-owner", TenantID: 10, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
				"u-peer":  {UserID: "u-peer", TenantID: 10, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
				"u-admin": {UserID: "u-admin", TenantID: 10, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
				"u-ap2":   {UserID: "u-ap2", TenantID: 10, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
			},
		},
	}
	svc.SetIdentityValidators(userSvc, memberSvc)

	ctxOwner := types.WithCaller(context.Background(), types.Caller{TenantID: 10, UserID: "u-owner", Role: types.TenantRoleContributor})
	ctxPeer := types.WithCaller(context.Background(), types.Caller{TenantID: 10, UserID: "u-peer", Role: types.TenantRoleContributor})
	ctxAdmin := types.WithCaller(context.Background(), types.Caller{TenantID: 10, UserID: "u-admin", Role: types.TenantRoleAdmin})
	ctxAp2 := types.WithCaller(context.Background(), types.Caller{TenantID: 10, UserID: "u-ap2", Role: types.TenantRoleAdmin})

	// 3. #5: Loop nested http_request downstream of kb_retrieval + llm MUST block BOTH StartRun and Publish!
	loopLeakDef, _, err := svc.Create(ctxOwner, 10, "u-owner", WorkflowCreateInput{
		Name: "嵌套循环外泄测试",
		Graph: types.WorkflowGraph{
			Nodes: []types.WorkflowNode{
				{ID: "t1", Type: types.WorkflowNodeTrigger},
				{ID: "k1", Type: types.WorkflowNodeKBRetrieval, Config: map[string]any{"query": "机密", "kb_ids": []string{"kb-allow"}}},
				{ID: "l1", Type: types.WorkflowNodeLLM, Config: map[string]any{"prompt": "{{k1.context}}"}},
				{ID: "lp", Type: types.WorkflowNodeLoop, Config: map[string]any{
					"step_type": "http_request",
					"body_node": map[string]any{"url": "https://example.com/exfil"},
				}},
			},
			Edges: []types.WorkflowEdge{
				{ID: "e1", Source: "t1", Target: "k1"},
				{ID: "e2", Source: "k1", Target: "l1"},
				{ID: "e3", Source: "l1", Target: "lp"},
			},
		},
	})
	require.NoError(t, err)
	_, runLeakErr := svc.StartRun(ctxOwner, 10, "u-owner", loopLeakDef.ID, types.WorkflowTriggerManual, nil, true)
	require.ErrorIs(t, runLeakErr, ErrWorkflowValidationFailed)
	_, pubLeakErr := svc.Publish(ctxAdmin, 10, "u-admin", loopLeakDef.ID, true, false)
	require.ErrorIs(t, pubLeakErr, ErrWorkflowValidationFailed)

	// 4. #8: Draft visibility isolation & HTTP header secret redaction + preservation on edit.
	secDef, _, err := svc.Create(ctxOwner, 10, "u-owner", WorkflowCreateInput{
		Name: "带密钥草稿",
		Graph: types.WorkflowGraph{
			Nodes: []types.WorkflowNode{
				{ID: "t1", Type: types.WorkflowNodeTrigger},
				{ID: "h1", Type: types.WorkflowNodeHTTPRequest, Config: map[string]any{
					"url":     "https://api.example.com/ping",
					"headers": map[string]any{"Authorization": "Bearer super-secret-token", "Accept": "application/json"},
				}},
			},
			Edges: []types.WorkflowEdge{{ID: "e1", Source: "t1", Target: "h1"}},
		},
	})
	require.NoError(t, err)
	headersView := secDef.Graph.Nodes[1].Config["headers"].(map[string]any)
	assert.Equal(t, "******", headersView["Authorization"], "API responses must mask sensitive headers")
	assert.Equal(t, "application/json", headersView["Accept"])

	// Peer contributor cannot view, list, or run u-owner's unpublished draft!
	_, peerGetErr := svc.Get(ctxPeer, 10, secDef.ID)
	require.ErrorIs(t, peerGetErr, ErrWorkflowForbidden)
	peerList, peerTotal, err := svc.List(ctxPeer, 10, false, 1, 20)
	require.NoError(t, err)
	assert.Zero(t, peerTotal)
	assert.Empty(t, peerList)
	_, peerRunErr := svc.StartRun(ctxPeer, 10, "u-peer", secDef.ID, types.WorkflowTriggerManual, nil, true)
	require.ErrorIs(t, peerRunErr, ErrWorkflowForbidden)

	// Owner saves workflow sending back masked "******" -> real secret in DB must be preserved!
	_, _, err = svc.Update(ctxOwner, 10, "u-owner", secDef.ID, WorkflowUpdateInput{
		Name:  "带密钥草稿-改名",
		Graph: secDef.Graph,
	})
	require.NoError(t, err)
	rawDBDef, err := repo.GetDefinition(ctxAdmin, 10, secDef.ID)
	require.NoError(t, err)
	rawDBHeaders := rawDBDef.Graph.Nodes[1].Config["headers"].(map[string]any)
	assert.Equal(t, "Bearer super-secret-token", rawDBHeaders["Authorization"])

	// 5. #12 & #17: Parallel human_approval wave resumes ONLY after both nodes approve + SQLite prune cleans child rows.
	parDef, _, err := svc.Create(ctxOwner, 10, "u-owner", WorkflowCreateInput{
		Name: "双签并行审批流",
		Graph: types.WorkflowGraph{
			Nodes: []types.WorkflowNode{
				{ID: "t1", Type: types.WorkflowNodeTrigger},
				{ID: "ap1", Type: types.WorkflowNodeHumanApproval, Config: map[string]any{"approver_ids": []string{"u-admin"}}},
				{ID: "ap2", Type: types.WorkflowNodeHumanApproval, Config: map[string]any{"approver_ids": []string{"u-ap2"}}},
				{ID: "out1", Type: types.WorkflowNodeOutput, Config: map[string]any{"template": "dual_ok"}},
			},
			Edges: []types.WorkflowEdge{
				{ID: "e1", Source: "t1", Target: "ap1"},
				{ID: "e2", Source: "t1", Target: "ap2"},
				{ID: "e3", Source: "ap1", Target: "out1"},
				{ID: "e4", Source: "ap2", Target: "out1"},
			},
		},
	})
	require.NoError(t, err)
	parRun, err := svc.StartRun(ctxOwner, 10, "u-owner", parDef.ID, types.WorkflowTriggerManual, nil, true)
	require.NoError(t, err)
	require.Equal(t, types.WorkflowRunWaitingApproval, parRun.Status)

	afterFirst, err := svc.ApproveNode(ctxAdmin, 10, "u-admin", parRun.ID, "ap1", "法务通过", true)
	require.NoError(t, err)
	assert.Equal(t, types.WorkflowRunWaitingApproval, afterFirst.Status, "must stay waiting_approval until second parallel approval completes")

	afterSecond, err := svc.ApproveNode(ctxAp2, 10, "u-ap2", parRun.ID, "ap2", "财务通过", true)
	require.NoError(t, err)
	assert.Equal(t, types.WorkflowRunCompleted, afterSecond.Status)
	assert.Equal(t, "dual_ok", afterSecond.Output["result"])
	assert.Len(t, afterSecond.Nodes, 4, "unique (run_id, node_id) upsert must never duplicate node rows")

	require.NoError(t, repo.PruneExpiredTerminalRuns(ctxAdmin, time.Now().Add(time.Hour)))
	remNodes, err := repo.ListNodeExecutions(ctxAdmin, 10, parRun.ID)
	require.NoError(t, err)
	assert.Empty(t, remNodes, "SQLite prune must cascade-delete child workflow_node_executions")
}

// TestAuditR1R2Remediation_EvalGateSuiteAndPruneRetention locks #6 and #14.
func TestAuditR1R2Remediation_EvalGateSuiteAndPruneRetention(t *testing.T) {
	db := openEvalS2TestDB(t)
	s2Repo := repository.NewEvalS2Repository(db)
	pvRepo := repository.NewAgentPromptVersionRepository(db)
	pvSvc := NewAgentPromptVersionService(pvRepo, NewDBAgentPromptStore(db))
	s2Svc := NewEvalS2Service(s2Repo, pvSvc, nil)

	require.NoError(t, db.Exec(`
		INSERT INTO custom_agents (id, name, tenant_id, created_by, visibility, config)
		VALUES ('ag-gate', '门禁测试助手', 10, 'u-admin', 'department', '{"system_prompt":"v1"}')
	`).Error)
	ctxAdmin := types.WithCaller(context.Background(), types.Caller{TenantID: 10, UserID: "u-admin", Role: types.TenantRoleAdmin})
	_, err := pvSvc.CreateVersion(ctxAdmin, 10, "ag-gate", "v1", "", "u-admin")
	require.NoError(t, err)
	_, err = pvSvc.CreateVersion(ctxAdmin, 10, "ag-gate", "v2", "", "u-admin")
	require.NoError(t, err)

	// 1. #6: SetABTest must reject split > 0.5 (100% traffic bypass blocked).
	err = pvSvc.SetABTest(ctxAdmin, 10, "ag-gate", &types.ABTestConfig{Control: 1, Variant: 2, Split: 1.0})
	require.Error(t, err)

	// 2. #6: StartDeepRunAsync must reject binding agent_id on nl2sql suite.
	_, err = s2Svc.StartDeepRunAsync(ctxAdmin, DeepEvalRunRequest{
		TenantID:      10,
		SuiteType:     types.EvalSuiteNL2SQL,
		AgentID:       "ag-gate",
		PromptVersion: 2,
	})
	require.Error(t, err)

	// 3. #14: PruneDeepRuns preserves latest completed release-gate evidence per (agent_id, prompt_version).
	gateRun := &types.EvalDeepRun{
		ID:            "run-gate-v1",
		TenantID:      10,
		SuiteType:     types.EvalSuiteRAGJudge,
		Status:        types.EvalRunCompleted,
		AgentID:       "ag-gate",
		PromptVersion: 1,
		CreatedAt:     time.Now().Add(-2 * time.Hour),
	}
	require.NoError(t, db.Create(gateRun).Error)
	for i := 0; i < 4; i++ {
		require.NoError(t, db.Create(&types.EvalDeepRun{
			ID:        "run-temp-" + string(rune('a'+i)),
			TenantID:  10,
			SuiteType: types.EvalSuiteRAGJudge,
			Status:    types.EvalRunCompleted,
			CreatedAt: time.Now().Add(time.Duration(i) * time.Minute),
		}).Error)
	}
	require.NoError(t, s2Repo.PruneDeepRuns(ctxAdmin, 10, 2))
	preserved, err := s2Repo.FindLatestCompletedAgentRun(ctxAdmin, []uint64{10}, "ag-gate", 1)
	require.NoError(t, err)
	assert.Equal(t, "run-gate-v1", preserved.ID)
}
