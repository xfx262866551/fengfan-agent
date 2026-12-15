package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type stubWorkflowChat struct {
	reply string
}

func (c *stubWorkflowChat) Chat(
	_ context.Context, messages []chat.Message, _ *chat.ChatOptions,
) (*types.ChatResponse, error) {
	last := ""
	if len(messages) > 0 {
		last = messages[len(messages)-1].Content
	}
	reply := c.reply
	if reply == "" {
		reply = "ECHO:" + last
	}
	return &types.ChatResponse{
		Content: reply,
		Usage:   types.TokenUsage{PromptTokens: 12, CompletionTokens: 8, TotalTokens: 20},
	}, nil
}

func (c *stubWorkflowChat) ChatStream(context.Context, []chat.Message, *chat.ChatOptions) (<-chan types.StreamResponse, error) {
	return nil, errors.New("not implemented")
}
func (c *stubWorkflowChat) GetModelName() string { return "stub-chat" }
func (c *stubWorkflowChat) GetModelID() string   { return "model-default" }

type stubWorkflowModelService struct {
	interfaces.ModelService
	chat chat.Chat
}

func (m *stubWorkflowModelService) ListModels(context.Context) ([]*types.Model, error) {
	return []*types.Model{
		{ID: "model-default", Type: types.ModelTypeKnowledgeQA, IsDefault: true},
	}, nil
}

func (m *stubWorkflowModelService) GetChatModel(_ context.Context, _ string) (chat.Chat, error) {
	return m.chat, nil
}

type stubWorkflowKBService struct {
	interfaces.KnowledgeBaseService
	allowed map[string]*types.KnowledgeBase
}

func (k *stubWorkflowKBService) GetKnowledgeBaseByIDForCaller(_ context.Context, id string) (*types.KnowledgeBase, error) {
	kb, ok := k.allowed[id]
	if !ok {
		return nil, errors.New("forbidden kb")
	}
	return kb, nil
}

func (k *stubWorkflowKBService) ListKnowledgeBases(context.Context) ([]*types.KnowledgeBase, error) {
	out := make([]*types.KnowledgeBase, 0, len(k.allowed))
	for _, kb := range k.allowed {
		out = append(out, kb)
	}
	return out, nil
}

func (k *stubWorkflowKBService) HybridSearch(
	_ context.Context, kbID string, params types.SearchParams,
) ([]*types.SearchResult, error) {
	return []*types.SearchResult{
		{
			KnowledgeID:    "doc-1",
			KnowledgeTitle: "员工手册",
			Content:        "检索命中：" + params.QueryText + " (kb=" + kbID + ")",
			Score:          0.92,
		},
	}, nil
}

type stubWorkflowCustomAgentService struct {
	interfaces.CustomAgentService
	agents map[uint64]map[string]*types.CustomAgent
}

func (a *stubWorkflowCustomAgentService) GetAgentByID(ctx context.Context, id string) (*types.CustomAgent, error) {
	tid, _ := types.TenantIDFromContext(ctx)
	if byTenant, ok := a.agents[tid]; ok {
		if ag, found := byTenant[id]; found {
			return ag, nil
		}
	}
	return nil, errors.New("agent not found in tenant")
}

type stubWorkflowExternalDB struct{}

func (d *stubWorkflowExternalDB) RunQuery(
	_ context.Context, _ uint64, _, dsID, question string,
) (*tools.ExternalDBRunResult, error) {
	return &tools.ExternalDBRunResult{
		DataSourceName: "OA测试库",
		SQLDigest:      "SELECT id, title FROM tickets LIMIT 5",
		Data:           "id\ttitle\n1\t" + question,
		Columns:        []string{"id", "title"},
		Rows:           [][]string{{"1", question}, {"2", "工单B"}},
		RowCount:       2,
		Tables:         []string{"tickets"},
	}, nil
}

type stubWorkflowCodeRunner struct{}

func (c *stubWorkflowCodeRunner) ExecuteWorkflowCode(
	_ context.Context, _ uint64, lang, code string, _ map[string]any,
) (map[string]any, error) {
	return map[string]any{"language": lang, "stdout": "sandbox_ok:" + code}, nil
}

func openWorkflowTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)

	migPath := filepath.Join("..", "..", "..", "migrations", "sqlite", "000087_agent_workflows.up.sql")
	ddl, err := os.ReadFile(migPath)
	require.NoError(t, err)
	require.NoError(t, db.Exec(string(ddl)).Error)
	if !db.Migrator().HasColumn("workflow_definitions", "published_by") {
		require.NoError(t, db.Exec("ALTER TABLE workflow_definitions ADD COLUMN published_by VARCHAR(36) NOT NULL DEFAULT ''").Error)
	}
	if !db.Migrator().HasColumn("workflow_runs", "graph_snapshot") {
		require.NoError(t, db.Exec("ALTER TABLE workflow_runs ADD COLUMN graph_snapshot TEXT NOT NULL DEFAULT '{\"nodes\":[],\"edges\":[]}'").Error)
	}
	if !db.Migrator().HasColumn("workflow_runs", "session_id") {
		require.NoError(t, db.Exec("ALTER TABLE workflow_runs ADD COLUMN session_id VARCHAR(64) NOT NULL DEFAULT ''").Error)
	}
	if !db.Migrator().HasColumn("workflow_runs", "request_id") {
		require.NoError(t, db.Exec("ALTER TABLE workflow_runs ADD COLUMN request_id VARCHAR(64) NOT NULL DEFAULT ''").Error)
	}
	require.NoError(t, db.Exec("CREATE UNIQUE INDEX IF NOT EXISTS uq_workflow_node_exec_run_node ON workflow_node_executions (run_id, node_id)").Error)
	return db
}

func newTestWorkflowService(t *testing.T) (*AgentWorkflowService, *repository.AgentWorkflowRepository) {
	t.Helper()
	db := openWorkflowTestDB(t)
	repo := repository.NewAgentWorkflowRepository(db)
	svc := NewAgentWorkflowService(
		repo,
		&stubWorkflowModelService{chat: &stubWorkflowChat{}},
		&stubWorkflowKBService{allowed: map[string]*types.KnowledgeBase{
			"kb-allow": {ID: "kb-allow", Name: "公司制度库"},
		}},
		&stubWorkflowCustomAgentService{agents: map[uint64]map[string]*types.CustomAgent{
			10: {
				"ag-expert": {
					ID: "ag-expert", Name: "法务专家", TenantID: 10,
					Config: types.CustomAgentConfig{SystemPrompt: "你是法务专家"},
				},
			},
		}},
		&stubWorkflowExternalDB{},
		nil,
		nil,
	)
	return svc, repo
}

func TestAgentWorkflow_TenantIsolationAndCRUD(t *testing.T) {
	svc, _ := newTestWorkflowService(t)
	ctx := context.Background()

	graph := BuiltinWorkflowTemplates()[0].Graph
	def, val, err := svc.Create(ctx, 10, "user-a", WorkflowCreateInput{
		Name:        "租户10审批流",
		Description: "测试描述",
		Graph:       graph,
	})
	require.NoError(t, err)
	require.True(t, val.Valid)
	require.Equal(t, 1, def.Version)

	// Tenant 20 must NOT access Tenant 10's workflow.
	_, err = svc.Get(ctx, 20, def.ID)
	require.ErrorIs(t, err, repository.ErrWorkflowNotFound)
	_, _, err = svc.Update(ctx, 20, "user-b", def.ID, WorkflowUpdateInput{Name: "hack", Graph: graph})
	require.ErrorIs(t, err, repository.ErrWorkflowNotFound)
	require.ErrorIs(t, svc.Delete(ctx, 20, "user-b", def.ID), repository.ErrWorkflowNotFound)

	// Tenant 10 updates cleanly -> version becomes 2.
	updated, _, err := svc.Update(ctx, 10, "user-a", def.ID, WorkflowUpdateInput{
		Name:  "租户10审批流-v2",
		Graph: graph,
	})
	require.NoError(t, err)
	require.Equal(t, 2, updated.Version)
}

func TestAgentWorkflow_ParallelWaveConditionSkipAndAllNodes(t *testing.T) {
	svc, _ := newTestWorkflowService(t)
	svc.SetCodeRunner(&stubWorkflowCodeRunner{})

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"msg":"pong"}`))
	}))
	defer ts.Close()
	svc.allowLoopbackHTTPForTest = true
	svc.httpClient = ts.Client()

	ctx := context.Background()
	graph := types.WorkflowGraph{
		Nodes: []types.WorkflowNode{
			{ID: "t1", Type: types.WorkflowNodeTrigger, Label: "Trigger"},
			{
				ID: "kb1", Type: types.WorkflowNodeKBRetrieval, Label: "KB",
				Config: map[string]any{"query": "{{input.topic}}", "kb_ids": []string{"kb-allow"}, "top_k": 3},
			},
			{
				ID: "db1", Type: types.WorkflowNodeExternalDB, Label: "DB",
				Config: map[string]any{"question": "查{{input.topic}}"},
			},
			{
				ID: "sub1", Type: types.WorkflowNodeSubAgent, Label: "SubAgent",
				Config: map[string]any{"agent_id": "ag-expert", "prompt": "审核{{input.topic}}"},
			},
			{
				ID: "code1", Type: types.WorkflowNodeCode, Label: "Code",
				Config: map[string]any{"language": "python", "code": "print('{{input.topic}}')"},
			},
			{
				ID: "http1", Type: types.WorkflowNodeHTTPRequest, Label: "HTTP",
				Config: map[string]any{"method": "GET", "url": ts.URL},
			},
			{
				ID: "llm1", Type: types.WorkflowNodeLLM, Label: "LLM",
				Config: map[string]any{"prompt": "综合：{{kb1.count}}|{{db1.row_count}}|{{sub1.agent_name}}"},
			},
			{
				ID: "cond1", Type: types.WorkflowNodeCondition, Label: "Condition",
				Config: map[string]any{
					"mode": "if_else", "left_expr": "{{db1.row_count}}", "operator": "gte", "right_expr": "2",
				},
			},
			{
				ID: "loop1", Type: types.WorkflowNodeLoop, Label: "LoopTrueBranch",
				Config: map[string]any{
					"mode":           "for_each",
					"items_expr":     "{{input.many_items}}",
					"max_iterations": 999, // Must be hard-capped to 50!
					"item_template":  "item-{{vars._loop_index}}",
				},
			},
			{
				ID: "var_skipped", Type: types.WorkflowNodeVariable, Label: "SkippedFalseBranch",
				Config: map[string]any{
					"assignments": []any{map[string]any{"key": "should_not_exist", "value_expr": "yes"}},
				},
			},
			{
				ID: "out1", Type: types.WorkflowNodeOutput, Label: "Output",
				Config: map[string]any{
					"outputs": []any{
						map[string]any{"key": "llm_text", "value_expr": "{{llm1.text}}"},
						map[string]any{"key": "loop_count", "value_expr": "{{loop1.count}}"},
						map[string]any{"key": "loop_truncated", "value_expr": "{{loop1.truncated}}"},
						map[string]any{"key": "http_status", "value_expr": "{{http1.status_code}}"},
						map[string]any{"key": "code_out", "value_expr": "{{code1.stdout}}"},
					},
				},
			},
		},
		Edges: []types.WorkflowEdge{
			// 5 parallel branches fanning out from trigger
			{ID: "e1", Source: "t1", Target: "kb1"},
			{ID: "e2", Source: "t1", Target: "db1"},
			{ID: "e3", Source: "t1", Target: "sub1"},
			{ID: "e4", Source: "t1", Target: "code1"},
			{ID: "e5", Source: "t1", Target: "http1"},
			// Fan-in to LLM
			{ID: "e6", Source: "kb1", Target: "llm1"},
			{ID: "e7", Source: "db1", Target: "llm1"},
			{ID: "e8", Source: "sub1", Target: "llm1"},
			{ID: "e9", Source: "code1", Target: "llm1"},
			{ID: "e10", Source: "http1", Target: "llm1"},
			// Branching & skip propagation
			{ID: "e11", Source: "llm1", Target: "cond1"},
			{ID: "e12", Source: "cond1", SourceHandle: "true", Target: "loop1"},
			{ID: "e13", Source: "cond1", SourceHandle: "false", Target: "var_skipped"},
			{ID: "e14", Source: "loop1", Target: "out1"},
			{ID: "e15", Source: "var_skipped", Target: "out1"},
		},
	}

	def, _, err := svc.Create(ctx, 10, "user-a", WorkflowCreateInput{Name: "全节点并发测试", Graph: graph})
	require.NoError(t, err)

	many := make([]any, 80)
	for i := range many {
		many[i] = i
	}
	run, err := svc.StartRun(ctx, 10, "user-a", def.ID, types.WorkflowTriggerManual, map[string]any{
		"topic":      "合同",
		"many_items": many,
	}, true)
	require.NoError(t, err)
	require.Equal(t, types.WorkflowRunCompleted, run.Status)
	require.EqualValues(t, 50, run.Output["loop_count"])
	require.Equal(t, true, run.Output["loop_truncated"])
	require.EqualValues(t, 200, run.Output["http_status"])
	require.Equal(t, "sandbox_ok:print('合同')", run.Output["code_out"])

	// Verify false branch node was explicitly marked skipped.
	nodeByID := map[string]types.WorkflowNodeExecution{}
	for _, n := range run.Nodes {
		nodeByID[n.NodeID] = n
	}
	require.Equal(t, types.WorkflowNodeStatusSkipped, nodeByID["var_skipped"].Status)
	require.Equal(t, types.WorkflowNodeStatusCompleted, nodeByID["loop1"].Status)
}

func TestAgentWorkflow_HumanApprovalPauseResumeAndReject(t *testing.T) {
	svc, _ := newTestWorkflowService(t)
	ctx := context.Background()

	def, _, err := svc.Create(ctx, 10, "user-a", WorkflowCreateInput{
		Name:  "审批断点测试",
		Graph: BuiltinWorkflowTemplates()[0].Graph,
	})
	require.NoError(t, err)

	// High risk score (>=60) routes to human_approval and pauses cleanly.
	run, err := svc.StartRun(ctx, 10, "user-a", def.ID, types.WorkflowTriggerManual, map[string]any{
		"title":      "大额采购协议",
		"risk_score": 85,
		"content":    "付款条款 90 天",
	}, true)
	require.NoError(t, err)
	require.Equal(t, types.WorkflowRunWaitingApproval, run.Status)
	require.Equal(t, "大额采购协议", run.Variables["review_title"])

	// Approve resumes downstream output_1 and finishes the run!
	resumed, err := svc.ApproveNode(ctx, 10, "admin-1", run.ID, "approval_1", "合规确认放行", true)
	require.NoError(t, err)
	require.Equal(t, types.WorkflowRunCompleted, resumed.Status)
	require.Equal(t, "approved", resumed.Output["approval_decision"])
	require.Equal(t, "合规确认放行", resumed.Output["approval_comment"])

	// Duplicate approval must be rejected atomically with ErrWorkflowApprovalState.
	_, err = svc.ApproveNode(ctx, 10, "admin-2", run.ID, "approval_1", "二次点击", true)
	require.ErrorIs(t, err, repository.ErrWorkflowApprovalState)

	// Reject without explicit rejected branch fails the run cleanly with comment.
	run2, err := svc.StartRun(ctx, 10, "user-a", def.ID, types.WorkflowTriggerManual, map[string]any{
		"title":      "高危协议",
		"risk_score": 95,
	}, true)
	require.NoError(t, err)
	require.Equal(t, types.WorkflowRunWaitingApproval, run2.Status)

	rejected, err := svc.RejectNode(ctx, 10, "admin-1", run2.ID, "approval_1", "风险过高不予通过", true)
	require.NoError(t, err)
	require.Equal(t, types.WorkflowRunFailed, rejected.Status)
	require.Contains(t, rejected.ErrorMessage, "风险过高不予通过")
}

func TestAgentWorkflow_CancelRunPropagatesToUnfinishedNodesAndIsIdempotent(t *testing.T) {
	svc, repo := newTestWorkflowService(t)
	ctx := context.Background()
	graph := types.WorkflowGraph{
		Nodes: []types.WorkflowNode{
			{ID: "approval", Type: types.WorkflowNodeHumanApproval, Label: "Approval"},
			{ID: "running", Type: types.WorkflowNodeLLM, Label: "Running"},
			{ID: "pending", Type: types.WorkflowNodeOutput},
			{ID: "future", Type: types.WorkflowNodeOutput},
			{ID: "done", Type: types.WorkflowNodeTrigger},
		},
	}
	run := &types.WorkflowRun{
		ID: "cancel-run-1", WorkflowID: "wf-1", WorkflowVersion: 1,
		GraphSnapshot: graph, TenantID: 10, TriggerType: types.WorkflowTriggerManual,
		Status: types.WorkflowRunWaitingApproval, CreatedBy: "owner",
	}
	require.NoError(t, repo.CreateRun(ctx, run))
	for _, exec := range []types.WorkflowNodeExecution{
		{
			NodeID: "approval", Status: types.WorkflowNodeStatusWaitingApproval,
			ApprovalStatus: types.WorkflowApprovalPending,
		},
		{NodeID: "running", Status: types.WorkflowNodeStatusRunning},
		{NodeID: "pending", Status: types.WorkflowNodeStatusPending},
		{NodeID: "done", Status: types.WorkflowNodeStatusCompleted},
	} {
		exec.RunID, exec.TenantID = run.ID, 10
		require.NoError(t, repo.UpsertNodeExecution(ctx, &exec))
	}

	events, unsubscribe := svc.SubscribeRunEvents(run.ID)
	defer unsubscribe()
	cancelCtx := types.WithCaller(ctx, types.Caller{TenantID: 10, UserID: "owner"})
	require.NoError(t, svc.CancelRun(cancelCtx, 10, run.ID))
	require.NoError(t, svc.CancelRun(cancelCtx, 10, run.ID))
	require.Len(t, events, 1)
	require.Equal(t, "run_cancelled", (<-events).Type)

	_, err := repo.ResolveApproval(ctx, 10, run.ID, "approval", "approver",
		types.WorkflowApprovalApproved, "late decision", nil)
	require.ErrorIs(t, err, repository.ErrWorkflowRunTerminal)
	require.ErrorIs(t, err, repository.ErrWorkflowApprovalState)
	require.ErrorIs(t, repo.UpdateRun(ctx, run), repository.ErrWorkflowRunTerminal)
	late := &types.WorkflowNodeExecution{
		RunID: run.ID, TenantID: 10, NodeID: "pending", Status: types.WorkflowNodeStatusCompleted,
	}
	require.ErrorIs(t, repo.UpsertNodeExecution(ctx, late), repository.ErrWorkflowRunTerminal)
	got, err := repo.GetRun(ctx, 10, run.ID)
	require.NoError(t, err)
	require.Equal(t, types.WorkflowRunCancelled, got.Status)
	require.NotNil(t, got.CompletedAt)
	require.Len(t, got.Nodes, len(graph.Nodes))
	for _, node := range got.Nodes {
		if node.NodeID == "done" {
			require.Equal(t, types.WorkflowNodeStatusCompleted, node.Status)
			continue
		}
		require.Equal(t, types.WorkflowNodeStatusCancelled, node.Status, node.NodeID)
		require.Empty(t, node.ApprovalStatus)
		require.Equal(t, got.CompletedAt, node.CompletedAt)
	}
}

func TestAgentWorkflow_CancelRunStopsLateNodeWritesAndScheduling(t *testing.T) {
	svc, repo := newTestWorkflowService(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	model := &blockingWorkflowChat{started: make(chan struct{})}
	svc.modelService = &stubWorkflowModelService{chat: model}
	graph := types.WorkflowGraph{
		Nodes: []types.WorkflowNode{
			{ID: "llm", Type: types.WorkflowNodeLLM, Config: map[string]any{"prompt": "wait"}},
			{ID: "pending", Type: types.WorkflowNodeOutput},
		},
		Edges: []types.WorkflowEdge{{ID: "edge", Source: "llm", Target: "pending"}},
	}
	run := &types.WorkflowRun{
		ID: "cancel-run-2", WorkflowID: "wf-2", WorkflowVersion: 1,
		GraphSnapshot: graph, TenantID: 10, TriggerType: types.WorkflowTriggerManual,
		Status: types.WorkflowRunPending, CreatedBy: "owner",
	}
	require.NoError(t, repo.CreateRun(ctx, run))
	events, unsubscribe := svc.SubscribeRunEvents(run.ID)
	defer unsubscribe()
	done := make(chan error, 1)
	go func() { done <- svc.executeRun(ctx, 10, "owner", run.ID) }()
	select {
	case <-model.started:
	case err := <-done:
		t.Fatalf("run exited before LLM started: %v", err)
	case <-ctx.Done():
		t.Fatal("LLM did not start")
	}
	cancelCtx := types.WithCaller(ctx, types.Caller{TenantID: 10, UserID: "owner"})
	require.NoError(t, svc.CancelRun(cancelCtx, 10, run.ID))
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-ctx.Done():
		t.Fatal("executor did not stop")
	}
	var emitted []string
	for len(events) > 0 {
		emitted = append(emitted, (<-events).Type)
	}
	require.Equal(t, []string{"run_started", "node_started", "run_cancelled"}, emitted)
	got, err := repo.GetRun(ctx, 10, run.ID)
	require.NoError(t, err)
	require.Equal(t, types.WorkflowRunCancelled, got.Status)
	require.Len(t, got.Nodes, len(graph.Nodes))
	for _, node := range got.Nodes {
		require.Equal(t, types.WorkflowNodeStatusCancelled, node.Status, node.NodeID)
	}
}

func TestAgentWorkflow_SecurityGuards_SSRF_Sandbox_KB_SubAgent_Webhook_Tool_Cron(t *testing.T) {
	svc, repo := newTestWorkflowService(t)
	ctx := context.Background()

	// 1. SSRF block on http_request to loopback/metadata IP.
	ssrfDef, _, err := svc.Create(ctx, 10, "user-a", WorkflowCreateInput{
		Name: "SSRF测试",
		Graph: types.WorkflowGraph{
			Nodes: []types.WorkflowNode{
				{ID: "t1", Type: types.WorkflowNodeTrigger},
				{ID: "h1", Type: types.WorkflowNodeHTTPRequest, Config: map[string]any{"url": "http://169.254.169.254/latest/meta-data"}},
			},
			Edges: []types.WorkflowEdge{{ID: "e1", Source: "t1", Target: "h1"}},
		},
	})
	require.NoError(t, err)
	ssrfRun, err := svc.StartRun(ctx, 10, "user-a", ssrfDef.ID, types.WorkflowTriggerManual, nil, true)
	require.NoError(t, err)
	require.Equal(t, types.WorkflowRunFailed, ssrfRun.Status)
	require.Contains(t, ssrfRun.ErrorMessage, "SSRF")

	// 2. Code node refuses host execution when sandbox runner is nil.
	codeDef, _, err := svc.Create(ctx, 10, "user-a", WorkflowCreateInput{
		Name: "沙箱缺失测试",
		Graph: types.WorkflowGraph{
			Nodes: []types.WorkflowNode{
				{ID: "t1", Type: types.WorkflowNodeTrigger},
				{ID: "c1", Type: types.WorkflowNodeCode, Config: map[string]any{"code": "import os"}},
			},
			Edges: []types.WorkflowEdge{{ID: "e1", Source: "t1", Target: "c1"}},
		},
	})
	require.NoError(t, err)
	codeRun, err := svc.StartRun(ctx, 10, "user-a", codeDef.ID, types.WorkflowTriggerManual, nil, true)
	require.NoError(t, err)
	require.Equal(t, types.WorkflowRunFailed, codeRun.Status)
	require.Contains(t, codeRun.ErrorMessage, "sandbox")

	// 3. KB unauthorized & Sub-agent cross-tenant isolation.
	kbDenyDef, _, err := svc.Create(ctx, 10, "user-a", WorkflowCreateInput{
		Name: "越权KB",
		Graph: types.WorkflowGraph{
			Nodes: []types.WorkflowNode{
				{ID: "t1", Type: types.WorkflowNodeTrigger},
				{ID: "k1", Type: types.WorkflowNodeKBRetrieval, Config: map[string]any{"query": "机密", "kb_ids": []string{"kb-secret-other"}}},
			},
			Edges: []types.WorkflowEdge{{ID: "e1", Source: "t1", Target: "k1"}},
		},
	})
	require.NoError(t, err)
	kbDenyRun, err := svc.StartRun(ctx, 10, "user-a", kbDenyDef.ID, types.WorkflowTriggerManual, nil, true)
	require.NoError(t, err)
	require.Equal(t, types.WorkflowRunFailed, kbDenyRun.Status)
	require.Contains(t, kbDenyRun.ErrorMessage, "inaccessible")

	subDenyDef, _, err := svc.Create(ctx, 20, "user-b", WorkflowCreateInput{
		Name: "跨租户SubAgent",
		Graph: types.WorkflowGraph{
			Nodes: []types.WorkflowNode{
				{ID: "t1", Type: types.WorkflowNodeTrigger},
				{ID: "s1", Type: types.WorkflowNodeSubAgent, Config: map[string]any{"agent_id": "ag-expert", "prompt": "hi"}},
			},
			Edges: []types.WorkflowEdge{{ID: "e1", Source: "t1", Target: "s1"}},
		},
	})
	require.NoError(t, err)
	subDenyRun, err := svc.StartRun(ctx, 20, "user-b", subDenyDef.ID, types.WorkflowTriggerManual, nil, true)
	require.NoError(t, err)
	require.Equal(t, types.WorkflowRunFailed, subDenyRun.Status)
	require.Contains(t, subDenyRun.ErrorMessage, "inaccessible")

	// 4. Webhook secret verification + Built-in Agent Tool run_agent_workflow.
	whDef, _, err := svc.Create(ctx, 10, "user-a", WorkflowCreateInput{
		Name: "Webhook工作流",
		Graph: types.WorkflowGraph{
			Nodes: []types.WorkflowNode{
				{ID: "t1", Type: types.WorkflowNodeTrigger, Config: map[string]any{"trigger_type": "webhook"}},
				{ID: "o1", Type: types.WorkflowNodeOutput, Config: map[string]any{"template": "hi {{input.who}}"}},
			},
			Edges: []types.WorkflowEdge{{ID: "e1", Source: "t1", Target: "o1"}},
		},
	})
	require.NoError(t, err)

	// Unpublished webhook -> not found.
	_, err = svc.TriggerWebhook(ctx, whDef.ID, "any", nil, true)
	require.ErrorIs(t, err, repository.ErrWorkflowNotFound)

	pubRes, err := svc.Publish(ctx, 10, "admin", whDef.ID, true, false)
	require.NoError(t, err)
	require.NotEmpty(t, pubRes.WebhookSecret)

	// Wrong secret -> unauthorized.
	_, err = svc.TriggerWebhook(ctx, whDef.ID, "wrong-secret", nil, true)
	require.ErrorIs(t, err, ErrWorkflowWebhookUnauthorized)

	// Valid secret -> succeeds!
	whRun, err := svc.TriggerWebhook(ctx, whDef.ID, pubRes.WebhookSecret, map[string]any{"who": "风帆"}, true)
	require.NoError(t, err)
	require.Equal(t, types.WorkflowRunCompleted, whRun.Status)
	require.Equal(t, "hi 风帆", whRun.Output["result"])

	// Built-in Agent tool test (list + run).
	tool := tools.NewAgentWorkflowTool(svc)
	toolCtx := ensureTenantUserContext(ctx, 10, "user-a")
	listRes, err := tool.Execute(toolCtx, json.RawMessage(`{"action":"list"}`))
	require.NoError(t, err)
	require.True(t, listRes.Success)
	require.Contains(t, listRes.Output, "Webhook工作流")

	runArgs, _ := json.Marshal(map[string]any{
		"action":      "run",
		"workflow_id": whDef.ID,
		"inputs":      map[string]any{"who": "AgentTool"},
	})
	toolRunRes, err := tool.Execute(toolCtx, runArgs)
	require.NoError(t, err)
	require.True(t, toolRunRes.Success)
	require.Contains(t, toolRunRes.Output, "hi AgentTool")

	// 5. Cron scheduler Tick test.
	cronDef, _, err := svc.Create(ctx, 10, "user-a", WorkflowCreateInput{
		Name: "定时巡检流",
		Graph: types.WorkflowGraph{
			Nodes: []types.WorkflowNode{
				{
					ID: "t1", Type: types.WorkflowNodeTrigger,
					Config: map[string]any{"trigger_type": "scheduled", "cron": "*/5 * * * *", "timezone": "UTC"},
				},
				{ID: "o1", Type: types.WorkflowNodeOutput, Config: map[string]any{"template": "cron_ok"}},
			},
			Edges: []types.WorkflowEdge{{ID: "e1", Source: "t1", Target: "o1"}},
		},
	})
	require.NoError(t, err)
	_, err = svc.Publish(ctx, 10, "admin", cronDef.ID, true, false)
	require.NoError(t, err)

	sched := NewAgentWorkflowScheduler(repo, svc)
	// Fast-forward 10 minutes ahead -> should trigger 1 due run.
	triggered := sched.Tick(ctx, time.Now().UTC().Add(10*time.Minute))
	require.Equal(t, 1, triggered)
	// Immediate second tick within 5 minutes -> deduplicated (0).
	require.Equal(t, 0, sched.Tick(ctx, time.Now().UTC().Add(1*time.Minute)))
}
