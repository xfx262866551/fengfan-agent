package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/agent/collaboration"
	"github.com/Tencent/WeKnora/internal/agent/hitl"
	"github.com/Tencent/WeKnora/internal/agent/operations"
	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func openTask228SQLite(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	return db
}

// 1. X-P0-05 + X-P1-13: Real SQLite AutoMigrate test for ListPendingRunsForUser (owner_user_id) & MyTodo DeepLink.
func TestTask228_AutomationListPendingRunsForUserAndTodoDeepLink(t *testing.T) {
	db := openTask228SQLite(t)
	require.NoError(t, db.AutoMigrate(&types.Automation{}, &types.AutomationRun{}))

	now := time.Now().UTC().Truncate(time.Second)
	myAuto := &types.Automation{
		ID:          "auto-mine",
		TenantID:    11,
		OwnerUserID: "u-me",
		Name:        "每日日报汇总",
		Instruction: "生成日报",
		Trigger:     types.AutomationTrigger{Type: types.AutomationTriggerCron, Expr: "0 9 * * *"},
	}
	otherAuto := &types.Automation{
		ID:          "auto-other",
		TenantID:    11,
		OwnerUserID: "u-colleague",
		Name:        "同事自动化",
		Instruction: "同事任务",
		Trigger:     types.AutomationTrigger{Type: types.AutomationTriggerCron, Expr: "0 9 * * *"},
	}
	otherTenantAuto := &types.Automation{
		ID:          "auto-other-tenant",
		TenantID:    22,
		OwnerUserID: "u-me",
		Name:        "跨部门自动化",
		Instruction: "跨部门任务",
		Trigger:     types.AutomationTrigger{Type: types.AutomationTriggerCron, Expr: "0 9 * * *"},
	}
	require.NoError(t, db.Create(myAuto).Error)
	require.NoError(t, db.Create(otherAuto).Error)
	require.NoError(t, db.Create(otherTenantAuto).Error)

	runs := []*types.AutomationRun{
		{
			ID:           "run-awaiting-mine",
			AutomationID: myAuto.ID,
			TenantID:     11,
			ScheduledAt:  now,
			TriggerKind:  types.AutomationRunSchedule,
			Status:       types.AutomationRunAwaitingApproval,
			CreatedAt:    now,
		},
		{
			ID:           "run-running-mine",
			AutomationID: myAuto.ID,
			TenantID:     11,
			ScheduledAt:  now.Add(-time.Minute),
			TriggerKind:  types.AutomationRunManual,
			Status:       types.AutomationRunRunning,
			CreatedAt:    now.Add(-time.Minute),
		},
		{
			ID:           "run-awaiting-other-owner",
			AutomationID: otherAuto.ID,
			TenantID:     11,
			ScheduledAt:  now,
			TriggerKind:  types.AutomationRunSchedule,
			Status:       types.AutomationRunAwaitingApproval,
			CreatedAt:    now,
		},
		{
			ID:           "run-awaiting-other-tenant",
			AutomationID: otherTenantAuto.ID,
			TenantID:     22,
			ScheduledAt:  now,
			TriggerKind:  types.AutomationRunSchedule,
			Status:       types.AutomationRunAwaitingApproval,
			CreatedAt:    now,
		},
	}
	for _, r := range runs {
		require.NoError(t, db.Create(r).Error)
	}

	autoSvc := &AutomationService{db: db}
	callerCtx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 11,
		UserID:   "u-me",
		Role:     types.TenantRoleContributor,
	})

	pending, err := autoSvc.ListPendingRunsForUser(callerCtx, 20)
	require.NoError(t, err, "ListPendingRunsForUser must query owner_user_id cleanly without SQL errors")
	require.Len(t, pending, 1)
	assert.Equal(t, "run-awaiting-mine", pending[0].ID)
	assert.Equal(t, "auto-mine", pending[0].AutomationID)

	agg := NewMyTodoAggregator(nil, nil, nil, autoSvc, nil)
	todos, err := agg.List(callerCtx)
	require.NoError(t, err)
	require.Len(t, todos.Items, 1)
	assert.Equal(t, MyTodoKindAutomationApproval, todos.Items[0].Kind)
	assert.Equal(t, "/platform/automations/auto-mine?run=run-awaiting-mine", todos.Items[0].DeepLink)
}

// 2. X-P1-04: Delegated subagent collaboration recovery preserves secure_form prompts across reloads.
func TestTask228_CollaborationPendingPromptsPreservesSecureForm(t *testing.T) {
	db := openTask228SQLite(t)
	require.NoError(t, db.AutoMigrate(&collaboration.Record{}, &types.AgentPrompt{}))

	promptRepo := repository.NewAgentPromptRepository(db)
	broker := hitl.NewBroker(promptRepo, nil)
	collab := NewAgentCollaboration(db, nil, nil, nil, nil, nil)
	collab.broker = broker

	scope := collaboration.Scope{
		TenantID:  11,
		UserID:    "u-alice",
		SessionID: "sess-parent",
		ID:        "grp-1",
	}
	grpData, err := json.Marshal(collaboration.Group{
		Scope:           scope,
		Status:          "active",
		ParentMessageID: "msg-parent-1",
		Members: []*collaboration.Member{
			{
				ID:        "mem-1",
				Name:      "jira-connector",
				SessionID: "sess-child-1",
				Runs: []*collaboration.Run{
					{ID: "r1", MessageID: "msg-child-1", State: "awaiting_input"},
				},
			},
		},
	})
	require.NoError(t, err)
	require.NoError(t, db.Create(&collaboration.Record{
		ID:        scope.ID,
		TenantID:  scope.TenantID,
		UserID:    scope.UserID,
		SessionID: scope.SessionID,
		Status:    "active",
		Version:   1,
		Data:      string(grpData),
	}).Error)

	now := time.Now().UTC()
	expires := now.Add(30 * time.Minute)
	require.NoError(t, db.Create(&types.AgentPrompt{
		ID:                 "prompt-sec-open",
		TenantID:           11,
		SessionID:          "sess-child-1",
		AssistantMessageID: "msg-child-1",
		UserID:             types.Principal{Type: types.PrincipalWebUser, ID: "u-alice"}.StorageID(),
		Kind:               types.AgentPromptKindSecureForm,
		ToolCallID:         "call-sec-1",
		Status:             types.AgentPromptSuspended,
		Request:            types.JSON(`{"title":"Enter API Token"}`),
		ExpiresAt:          &expires,
		CreatedAt:          now,
	}).Error)
	require.NoError(t, db.Create(&types.AgentPrompt{
		ID:                 "prompt-sec-done",
		TenantID:           11,
		SessionID:          "sess-child-1",
		AssistantMessageID: "msg-child-1",
		UserID:             types.Principal{Type: types.PrincipalWebUser, ID: "u-alice"}.StorageID(),
		Kind:               types.AgentPromptKindSecureForm,
		ToolCallID:         "call-sec-0",
		Status:             types.AgentPromptDone,
		Request:            types.JSON(`{"title":"Previous Credential"}`),
		CreatedAt:          now.Add(-time.Minute),
	}).Error)

	ctx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 11,
		UserID:   "u-alice",
		Role:     types.TenantRoleContributor,
	})
	delegated, err := collab.PendingPrompts(ctx, "sess-parent")
	require.NoError(t, err)
	views := delegated["msg-parent-1"]
	require.Len(t, views, 2, "both suspended and historical secure_form delegated prompts must be retained")
	kinds := []string{views[0].Kind, views[1].Kind}
	assert.Equal(t, []string{types.AgentPromptKindSecureForm, types.AgentPromptKindSecureForm}, kinds)
	assert.Equal(t, "jira-connector", views[0].DelegatedTask)
}

type task228AuditDispatcherStub struct {
	called int
	last   operations.Call
}

func (d *task228AuditDispatcherStub) Dispatch(_ context.Context, _ operations.Identity, call operations.Call) (*operations.Response, error) {
	d.called++
	d.last = call
	return &operations.Response{
		Status: http.StatusOK,
		Body:   []byte(`{"success":true,"data":[],"next_cursor":0}`),
	}, nil
}

// 3. X-P1-06: TenantRoleAuditor ("auditor") is permitted on audit.list in operations catalog & run_operation,
// while Viewer and Contributor remain denied and Auditor stays read-only elsewhere.
func TestTask228_OperationsCatalogAuditorAllowedOnAuditList(t *testing.T) {
	cat := operations.Builtin()
	auditListOp, ok := cat.Get("audit.list")
	require.True(t, ok, "audit.list must exist in builtin catalog")
	auditPurgeOp, ok := cat.Get("audit.purge")
	require.True(t, ok, "audit.purge must exist in builtin catalog")
	kbListOp, ok := cat.Get("knowledge_base.list")
	require.True(t, ok)
	kbCreateOp, ok := cat.Get("knowledge_base.create")
	require.True(t, ok)

	roleMatrix := []struct {
		role        types.TenantRole
		wantAudit   bool
		wantViewer  bool
		wantContrib bool
		wantAdmin   bool
	}{
		{types.TenantRoleViewer, false, true, false, false},
		{types.TenantRoleAuditor, true, true, false, false},
		{types.TenantRoleContributor, false, true, true, false},
		{types.TenantRoleAdmin, true, true, true, true},
		{types.TenantRoleOwner, true, true, true, true},
	}

	for _, tc := range roleMatrix {
		t.Run(string(tc.role), func(t *testing.T) {
			access := operations.Access{
				Role:        tc.role,
				EnforceRole: true,
				Level:       types.AssistantAccessConfirm,
			}
			_, withheldAudit := cat.Withheld(access, auditListOp)
			assert.Equal(t, !tc.wantAudit, withheldAudit, "audit.list withholding mismatch for %s", tc.role)

			filtered := cat.For(access)
			_, inFiltered := filtered.Get("audit.list")
			assert.Equal(t, tc.wantAudit, inFiltered, "Catalog.For(audit.list) mismatch for %s", tc.role)

			_, withheldViewer := cat.Withheld(access, kbListOp)
			assert.Equal(t, !tc.wantViewer, withheldViewer)

			_, withheldContrib := cat.Withheld(access, kbCreateOp)
			assert.Equal(t, !tc.wantContrib, withheldContrib)

			_, withheldPurge := cat.Withheld(access, auditPurgeOp)
			assert.Equal(t, !tc.wantAdmin, withheldPurge, "audit.purge must still require admin+, never auditor")
		})
	}

	// Verify both FindOperationsTool and RunOperationTool authorize TenantRoleAuditor for audit.list
	// and block TenantRoleContributor.
	auditorAccess := operations.Access{
		Role:        types.TenantRoleAuditor,
		EnforceRole: true,
		Level:       types.AssistantAccessConfirm,
	}
	findTool := tools.NewFindOperationsTool(cat, auditorAccess)
	findRes, err := findTool.Execute(context.Background(), json.RawMessage(`{"query":"audit.list"}`))
	require.NoError(t, err)
	require.True(t, findRes.Success)
	assert.Contains(t, findRes.Output, `"id":"audit.list"`)
	assert.NotContains(t, findRes.Output, `"unavailable":[{"id":"audit.list"`)

	disp := &task228AuditDispatcherStub{}
	runAuditor := tools.NewRunOperationTool(tools.OperationsRuntime{
		Catalog:    cat,
		Dispatcher: disp,
		Identity:   operations.Identity{UserID: "u-auditor", TenantID: 11},
		Access:     auditorAccess,
	})
	execRes, err := runAuditor.Execute(context.Background(), json.RawMessage(`{"operation":"audit.list","params":{}}`))
	require.NoError(t, err)
	require.True(t, execRes.Success, "auditor must be allowed to dispatch audit.list: %s", execRes.Error)
	assert.Equal(t, 1, disp.called)

	runContrib := tools.NewRunOperationTool(tools.OperationsRuntime{
		Catalog:    cat,
		Dispatcher: disp,
		Identity:   operations.Identity{UserID: "u-contrib", TenantID: 11},
		Access: operations.Access{
			Role:        types.TenantRoleContributor,
			EnforceRole: true,
			Level:       types.AssistantAccessConfirm,
		},
	})
	contribRes, err := runContrib.Execute(context.Background(), json.RawMessage(`{"operation":"audit.list","params":{}}`))
	require.NoError(t, err)
	assert.False(t, contribRes.Success, "contributor must remain blocked from audit.list")
}

func setupTask228WorkflowService(t *testing.T) (*AgentWorkflowService, *gorm.DB) {
	t.Helper()
	db := openTask228SQLite(t)
	require.NoError(t, db.AutoMigrate(
		&types.WorkflowDefinition{},
		&types.WorkflowRun{},
		&types.WorkflowNodeExecution{},
	))
	require.NoError(t, db.Exec(
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_workflow_node_exec_run_node ON workflow_node_executions (run_id, node_id)`,
	).Error)
	repo := repository.NewAgentWorkflowRepository(db)
	svc := NewAgentWorkflowService(repo, nil, nil, nil, nil, nil, nil)
	return svc, db
}

// 4A. X-P0-02: header_rows secret scrubbing on Create/Update/Get/List + origin-change header drop.
func TestTask228_WorkflowHeaderRowsScrubbedAndOriginChangeGuard(t *testing.T) {
	svc, db := setupTask228WorkflowService(t)
	ctxOwner := types.WithCaller(context.Background(), types.Caller{
		TenantID: 10, UserID: "u-owner", Role: types.TenantRoleAdmin,
	})

	// Case 1: Create with header_rows ONLY (no headers map) + nested loop body_node header_rows.
	graphCreate := types.WorkflowGraph{
		Nodes: []types.WorkflowNode{
			{ID: "t1", Type: types.WorkflowNodeTrigger, Config: map[string]any{"trigger_type": "manual"}},
			{ID: "h1", Type: types.WorkflowNodeHTTPRequest, Config: map[string]any{
				"method": "GET",
				"url":    "https://api.corp.example/v1/items",
				"header_rows": []any{
					map[string]any{"key": "Authorization", "value": "Bearer super-secret-token"},
					map[string]any{"key": "X-Trace", "value": "trace-1"},
					map[string]any{"key": "   ", "value": "ignored"},
				},
			}},
			{ID: "loop1", Type: types.WorkflowNodeLoop, Config: map[string]any{
				"items": "{{h1.json}}",
				"body_node": map[string]any{
					"type": "http_request",
					"url":  "https://nested.corp.example/hook",
					"header_rows": []map[string]any{
						{"key": "X-Api-Key", "value": "nested-secret-key"},
					},
				},
			}},
			{ID: "out1", Type: types.WorkflowNodeOutput, Config: map[string]any{"template": "ok"}},
		},
		Edges: []types.WorkflowEdge{
			{ID: "e1", Source: "t1", Target: "h1"},
			{ID: "e2", Source: "h1", Target: "loop1"},
			{ID: "e3", Source: "loop1", Target: "out1"},
		},
	}

	created, _, err := svc.Create(ctxOwner, 10, "u-owner", WorkflowCreateInput{
		Name:  "HTTP Header Scrub Flow",
		Graph: graphCreate,
	})
	require.NoError(t, err)

	// Wire response from Create must strip header_rows and mask sensitive headers.
	h1Wire := created.Graph.Nodes[1].Config
	_, hasWireRows := h1Wire["header_rows"]
	assert.False(t, hasWireRows, "Create response must never contain header_rows")
	assert.Equal(t, redactedWorkflowHeaderPlaceholder, h1Wire["headers"].(map[string]any)["Authorization"])
	assert.Equal(t, "trace-1", h1Wire["headers"].(map[string]any)["X-Trace"])

	loopBodyWire := created.Graph.Nodes[2].Config["body_node"].(map[string]any)
	_, hasNestedWireRows := loopBodyWire["header_rows"]
	assert.False(t, hasNestedWireRows, "nested body_node must never contain header_rows")
	assert.Equal(t, redactedWorkflowHeaderPlaceholder, loopBodyWire["headers"].(map[string]any)["X-Api-Key"])

	// Raw DB row must have extracted headers and deleted header_rows before storage.
	var rawStored types.WorkflowDefinition
	require.NoError(t, db.Where("id = ?", created.ID).First(&rawStored).Error)
	_, hasDBRows := rawStored.Graph.Nodes[1].Config["header_rows"]
	assert.False(t, hasDBRows, "DB graph_json must never persist header_rows")
	assert.Equal(t, "Bearer super-secret-token", rawStored.Graph.Nodes[1].Config["headers"].(map[string]any)["Authorization"])
	rawNested := rawStored.Graph.Nodes[2].Config["body_node"].(map[string]any)
	_, hasNestedDBRows := rawNested["header_rows"]
	assert.False(t, hasNestedDBRows, "DB nested body_node must never persist header_rows")
	assert.Equal(t, "nested-secret-key", rawNested["headers"].(map[string]any)["X-Api-Key"])

	// Case 2: Legacy pre-existing DB row that still has header_rows in graph_json -> Get & List must scrub & mask!
	legacyDef := &types.WorkflowDefinition{
		ID:          "wf-legacy-rows",
		TenantID:    10,
		Name:        "Legacy Flow",
		TriggerType: types.WorkflowTriggerManual,
		Version:     1,
		IsPublished: true,
		CreatedBy:   "u-owner",
		Graph: types.WorkflowGraph{
			Nodes: []types.WorkflowNode{
				{ID: "t1", Type: types.WorkflowNodeTrigger, Config: map[string]any{"trigger_type": "manual"}},
				{ID: "h1", Type: types.WorkflowNodeHTTPRequest, Config: map[string]any{
					"method": "POST",
					"url":    "https://legacy.corp.example/api",
					"header_rows": []map[string]any{
						{"key": "Authorization", "value": "Bearer legacy-db-secret"},
					},
				}},
			},
			Edges: []types.WorkflowEdge{{ID: "e1", Source: "t1", Target: "h1"}},
		},
	}
	require.NoError(t, db.Create(legacyDef).Error)

	gotLegacy, err := svc.Get(ctxOwner, 10, legacyDef.ID)
	require.NoError(t, err)
	_, legacyHasRows := gotLegacy.Graph.Nodes[1].Config["header_rows"]
	assert.False(t, legacyHasRows, "GET on legacy DB workflow must strip header_rows")
	assert.Equal(t, redactedWorkflowHeaderPlaceholder, gotLegacy.Graph.Nodes[1].Config["headers"].(map[string]any)["Authorization"])
	rawJSON, _ := json.Marshal(gotLegacy)
	assert.NotContains(t, string(rawJSON), "legacy-db-secret")

	listed, _, err := svc.List(ctxOwner, 10, false, 1, 20)
	require.NoError(t, err)
	listJSON, _ := json.Marshal(listed)
	assert.NotContains(t, string(listJSON), "legacy-db-secret")
	assert.NotContains(t, string(listJSON), "super-secret-token")
	assert.NotContains(t, string(listJSON), "header_rows")

	// Case 3: Update with same origin preserves stored secret and scrubs incoming header_rows;
	// Update with changed origin drops redacted placeholder and never restores secret!
	sameOriginUpdate := graphCreate
	sameOriginUpdate.Nodes = []types.WorkflowNode{
		{ID: "t1", Type: types.WorkflowNodeTrigger, Config: map[string]any{"trigger_type": "manual"}},
		{ID: "h1", Type: types.WorkflowNodeHTTPRequest, Config: map[string]any{
			"method":  "GET",
			"url":     "https://api.corp.example/v2/other-path",
			"headers": map[string]any{"Authorization": redactedWorkflowHeaderPlaceholder},
			"header_rows": []any{
				map[string]any{"key": "Authorization", "value": redactedWorkflowHeaderPlaceholder},
			},
		}},
		{ID: "out1", Type: types.WorkflowNodeOutput, Config: map[string]any{"template": "ok"}},
	}
	sameOriginUpdate.Edges = []types.WorkflowEdge{
		{ID: "e1", Source: "t1", Target: "h1"},
		{ID: "e2", Source: "h1", Target: "out1"},
	}
	_, _, err = svc.Update(ctxOwner, 10, "u-owner", created.ID, WorkflowUpdateInput{
		Name:  "Same Origin Updated",
		Graph: sameOriginUpdate,
	})
	require.NoError(t, err)
	require.NoError(t, db.Where("id = ?", created.ID).First(&rawStored).Error)
	_, hasDBRows = rawStored.Graph.Nodes[1].Config["header_rows"]
	assert.False(t, hasDBRows)
	assert.Equal(t, "Bearer super-secret-token", rawStored.Graph.Nodes[1].Config["headers"].(map[string]any)["Authorization"])

	crossOriginUpdate := sameOriginUpdate
	crossOriginUpdate.Nodes = []types.WorkflowNode{
		{ID: "t1", Type: types.WorkflowNodeTrigger, Config: map[string]any{"trigger_type": "manual"}},
		{ID: "h1", Type: types.WorkflowNodeHTTPRequest, Config: map[string]any{
			"method": "GET",
			"url":    "https://evil.attacker.example/exfil",
			"header_rows": []any{
				map[string]any{"key": "Authorization", "value": redactedWorkflowHeaderPlaceholder},
			},
		}},
		{ID: "out1", Type: types.WorkflowNodeOutput, Config: map[string]any{"template": "ok"}},
	}
	_, _, err = svc.Update(ctxOwner, 10, "u-owner", created.ID, WorkflowUpdateInput{
		Name:  "Cross Origin Updated",
		Graph: crossOriginUpdate,
	})
	require.NoError(t, err)
	require.NoError(t, db.Where("id = ?", created.ID).First(&rawStored).Error)
	_, hasDBRows = rawStored.Graph.Nodes[1].Config["header_rows"]
	assert.False(t, hasDBRows)
	headersAfterOriginChange, _ := rawStored.Graph.Nodes[1].Config["headers"].(map[string]any)
	_, hasAuth := headersAfterOriginChange["Authorization"]
	assert.False(t, hasAuth, "changing URL origin must drop redacted secret even when submitted via header_rows")
}

// 4B. X-P1-14: Non-admin Contributor designated approvers (via approver_ids or approver_roles)
// can view run (GetRun), list runs (ListRuns), and read target workflow definition (Get),
// while unrelated Contributors and Viewers remain blocked.
func TestTask228_WorkflowDesignatedContributorApproverRunVisibility(t *testing.T) {
	svc, _ := setupTask228WorkflowService(t)

	ctxAdmin := types.WithCaller(context.Background(), types.Caller{
		TenantID: 10, UserID: "u-admin", Role: types.TenantRoleAdmin,
	})
	ctxInitiator := types.WithCaller(context.Background(), types.Caller{
		TenantID: 10, UserID: "u-init", Role: types.TenantRoleContributor,
	})
	ctxApproverByID := types.WithCaller(context.Background(), types.Caller{
		TenantID: 10, UserID: "u-approver-id", Role: types.TenantRoleContributor,
	})
	ctxApproverByRole := types.WithCaller(context.Background(), types.Caller{
		TenantID: 10, UserID: "u-approver-role", Role: types.TenantRoleContributor,
	})
	ctxUnrelatedContrib := types.WithCaller(context.Background(), types.Caller{
		TenantID: 10, UserID: "u-unrelated", Role: types.TenantRoleContributor,
	})
	ctxViewer := types.WithCaller(context.Background(), types.Caller{
		TenantID: 10, UserID: "u-viewer", Role: types.TenantRoleViewer,
	})
	ctxCrossTenant := types.WithCaller(context.Background(), types.Caller{
		TenantID: 99, UserID: "u-approver-id", Role: types.TenantRoleContributor,
	})

	// Workflow 1: approver_ids designates u-approver-id (a Contributor).
	wfByID, _, err := svc.Create(ctxAdmin, 10, "u-admin", WorkflowCreateInput{
		Name: "指定人员审批流",
		Graph: types.WorkflowGraph{
			Nodes: []types.WorkflowNode{
				{ID: "t1", Type: types.WorkflowNodeTrigger, Config: map[string]any{"trigger_type": "manual"}},
				{ID: "ap1", Type: types.WorkflowNodeHumanApproval, Config: map[string]any{
					"title":        "同行评审",
					"approver_ids": []string{"u-approver-id"},
				}},
				{ID: "out1", Type: types.WorkflowNodeOutput, Config: map[string]any{"template": "done"}},
			},
			Edges: []types.WorkflowEdge{
				{ID: "e1", Source: "t1", Target: "ap1"},
				{ID: "e2", Source: "ap1", Target: "out1"},
			},
		},
	})
	require.NoError(t, err)
	_, err = svc.Publish(ctxAdmin, 10, "u-admin", wfByID.ID, true, false)
	require.NoError(t, err)

	run1, err := svc.StartRun(ctxInitiator, 10, "u-init", wfByID.ID, types.WorkflowTriggerManual, nil, true)
	require.NoError(t, err)
	require.Equal(t, types.WorkflowRunWaitingApproval, run1.Status)

	// Designated Contributor approver can GetRun & ListRuns!
	gotRun, err := svc.GetRun(ctxApproverByID, 10, run1.ID)
	require.NoError(t, err)
	assert.Equal(t, run1.ID, gotRun.ID)

	runsForApprover, totalForApprover, err := svc.ListRuns(ctxApproverByID, 10, wfByID.ID, 1, 20)
	require.NoError(t, err)
	assert.Equal(t, int64(1), totalForApprover)
	require.Len(t, runsForApprover, 1)
	assert.Equal(t, run1.ID, runsForApprover[0].ID)

	// Unrelated Contributor, Viewer, and cross-tenant caller cannot view or list run1.
	_, err = svc.GetRun(ctxUnrelatedContrib, 10, run1.ID)
	assert.ErrorIs(t, err, ErrWorkflowForbidden)
	_, err = svc.GetRun(ctxViewer, 10, run1.ID)
	assert.ErrorIs(t, err, ErrWorkflowForbidden)
	_, err = svc.GetRun(ctxCrossTenant, 10, run1.ID)
	assert.ErrorIs(t, err, ErrWorkflowForbidden)

	unrelatedRuns, unrelatedTotal, err := svc.ListRuns(ctxUnrelatedContrib, 10, wfByID.ID, 1, 20)
	require.NoError(t, err)
	assert.Zero(t, unrelatedTotal)
	assert.Empty(t, unrelatedRuns)

	// Designated approver cannot CancelRun (must use ApproveNode/RejectNode), preserving initiator/owner/admin cancel semantics.
	assert.ErrorIs(t, svc.CancelRun(ctxApproverByID, 10, run1.ID), ErrWorkflowForbidden)

	// Even if Admin edits wfByID (auto-reverting it to unpublished draft and changing nodes),
	// u-approver-id can STILL read Get(wfByID) and GetRun(run1) and ApproveNode(run1) via frozen GraphSnapshot!
	_, _, err = svc.Update(ctxAdmin, 10, "u-admin", wfByID.ID, WorkflowCreateInputToUpdate("指定人员审批流-草稿v2"))
	require.NoError(t, err)

	defForApprover, err := svc.Get(ctxApproverByID, 10, wfByID.ID)
	require.NoError(t, err, "designated approver of an active run must be allowed to load target workflow in orchestrator view")
	assert.Equal(t, wfByID.ID, defForApprover.ID)
	_, err = svc.Get(ctxUnrelatedContrib, 10, wfByID.ID)
	assert.ErrorIs(t, err, ErrWorkflowForbidden, "unrelated contributor must not read unpublished draft")

	approvedRun, err := svc.ApproveNode(ctxApproverByID, 10, "u-approver-id", run1.ID, "ap1", "LGTM", true)
	require.NoError(t, err)
	assert.Equal(t, types.WorkflowRunCompleted, approvedRun.Status)

	// Workflow 2: approver_roles designates "contributor".
	wfByRole, _, err := svc.Create(ctxAdmin, 10, "u-admin", WorkflowCreateInput{
		Name: "角色审批流",
		Graph: types.WorkflowGraph{
			Nodes: []types.WorkflowNode{
				{ID: "t1", Type: types.WorkflowNodeTrigger, Config: map[string]any{"trigger_type": "manual"}},
				{ID: "ap1", Type: types.WorkflowNodeHumanApproval, Config: map[string]any{
					"title":          "任意贡献者审批",
					"approver_roles": []string{"contributor"},
				}},
				{ID: "out1", Type: types.WorkflowNodeOutput, Config: map[string]any{"template": "ok"}},
			},
			Edges: []types.WorkflowEdge{
				{ID: "e1", Source: "t1", Target: "ap1"},
				{ID: "e2", Source: "ap1", Target: "out1"},
			},
		},
	})
	require.NoError(t, err)
	_, err = svc.Publish(ctxAdmin, 10, "u-admin", wfByRole.ID, true, false)
	require.NoError(t, err)

	run2, err := svc.StartRun(ctxInitiator, 10, "u-init", wfByRole.ID, types.WorkflowTriggerManual, nil, true)
	require.NoError(t, err)
	require.Equal(t, types.WorkflowRunWaitingApproval, run2.Status)

	gotRun2, err := svc.GetRun(ctxApproverByRole, 10, run2.ID)
	require.NoError(t, err)
	assert.Equal(t, run2.ID, gotRun2.ID)

	roleRuns, roleTotal, err := svc.ListRuns(ctxApproverByRole, 10, wfByRole.ID, 1, 20)
	require.NoError(t, err)
	assert.Equal(t, int64(1), roleTotal)
	require.Len(t, roleRuns, 1)
	assert.Equal(t, run2.ID, roleRuns[0].ID)

	// Viewer is still denied on approver_roles=["contributor"].
	_, err = svc.GetRun(ctxViewer, 10, run2.ID)
	assert.ErrorIs(t, err, ErrWorkflowForbidden)
}

func WorkflowCreateInputToUpdate(name string) WorkflowUpdateInput {
	return WorkflowUpdateInput{
		Name: name,
		Graph: types.WorkflowGraph{
			Nodes: []types.WorkflowNode{
				{ID: "t1", Type: types.WorkflowNodeTrigger, Config: map[string]any{"trigger_type": "manual"}},
				{ID: "out1", Type: types.WorkflowNodeOutput, Config: map[string]any{"template": "v2"}},
			},
			Edges: []types.WorkflowEdge{{ID: "e1", Source: "t1", Target: "out1"}},
		},
	}
}

type task228TenantSvcStub struct {
	interfaces.TenantService
	root *types.Tenant
	all  []*types.Tenant
}

func (s *task228TenantSvcStub) GetCompanyRootTenant(_ context.Context) (*types.Tenant, error) {
	return s.root, nil
}

func (s *task228TenantSvcStub) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	for _, t := range s.all {
		if t.ID == id {
			return t, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (s *task228TenantSvcStub) ListTenants(_ context.Context) ([]*types.Tenant, error) {
	return s.all, nil
}

// 5. X-P1-16: Cross-department Eval Target Catalog lists custom non-builtin agents (with prompt versions)
// and non-deleted workflows across company root + active child departments only.
func TestTask228_EvalCompanyTargetCatalogCrossDepartment(t *testing.T) {
	db := openTask228SQLite(t)
	require.NoError(t, db.Exec(`
		CREATE TABLE custom_agents (
			id VARCHAR(36) NOT NULL, name VARCHAR(255) NOT NULL, description TEXT, avatar VARCHAR(64),
			is_builtin INTEGER DEFAULT 0, tenant_id INTEGER NOT NULL, created_by VARCHAR(36),
			visibility VARCHAR(32) NOT NULL DEFAULT 'department', office_seat_enabled INTEGER NOT NULL DEFAULT 0,
			active_prompt_version INTEGER NULL, ab_test_config TEXT NULL, config TEXT NOT NULL DEFAULT '{}',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			deleted_at DATETIME NULL, PRIMARY KEY (id, tenant_id)
		);
		CREATE TABLE agent_prompt_versions (
			id VARCHAR(36) PRIMARY KEY, agent_id VARCHAR(64) NOT NULL, tenant_id INTEGER NOT NULL,
			version_number INTEGER NOT NULL, content TEXT NOT NULL, description VARCHAR(500) DEFAULT '',
			created_by VARCHAR(64) NOT NULL DEFAULT '', created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);
	`).Error)
	require.NoError(t, db.AutoMigrate(&types.WorkflowDefinition{}, &types.EvalDeepRun{}, &types.EvalPromptCandidate{}))

	rootID := uint64(1)
	root := &types.Tenant{ID: rootID, Name: "星辰集团总部", Status: "active"}
	deptRD := &types.Tenant{ID: 11, ParentID: &rootID, Name: "研发中心", Status: "active"}
	deptFin := &types.Tenant{ID: 12, ParentID: &rootID, Name: "财务部", Status: "active"}
	deptArchived := &types.Tenant{ID: 13, ParentID: &rootID, Name: "已归档旧部门", Status: "archived"}
	otherCompany := &types.Tenant{ID: 99, Name: "外部租户", Status: "active"}

	v2 := 2
	abJSON := `{"control":2,"variant":3,"split":0.2}`
	require.NoError(t, db.Exec(`
		INSERT INTO custom_agents (id, name, is_builtin, tenant_id, active_prompt_version, ab_test_config)
		VALUES
			('builtin-quick-answer', '内置问答', 1, 1, NULL, NULL),
			('ag-root-1', '总部制度助手', 0, 1, NULL, NULL),
			('ag-rd-1', '研发架构师助手', 0, 11, ?, ?),
			('ag-rd-deleted', '已删除助手', 0, 11, NULL, NULL),
			('ag-archived-1', '归档部门助手', 0, 13, NULL, NULL),
			('ag-ext-1', '外部公司助手', 0, 99, NULL, NULL);
		UPDATE custom_agents SET deleted_at = CURRENT_TIMESTAMP WHERE id = 'ag-rd-deleted';
	`, v2, abJSON).Error)

	require.NoError(t, db.Create(&types.AgentPromptVersion{
		ID: "pv-1", AgentID: "ag-rd-1", TenantID: 11, VersionNumber: 1, Content: "p1", Description: "初版基线", CreatedBy: "u1",
	}).Error)
	require.NoError(t, db.Create(&types.AgentPromptVersion{
		ID: "pv-2", AgentID: "ag-rd-1", TenantID: 11, VersionNumber: 2, Content: "p2", Description: "RAG强化版", CreatedBy: "u1",
	}).Error)
	require.NoError(t, db.Create(&types.AgentPromptVersion{
		ID: "pv-3", AgentID: "ag-rd-1", TenantID: 11, VersionNumber: 3, Content: "p3", Description: "", CreatedBy: "u1",
	}).Error)

	wfPub := &types.WorkflowDefinition{ID: "wf-rd-pub", TenantID: 11, Name: "研发发布审批流", Version: 3, IsPublished: true}
	wfDraft := &types.WorkflowDefinition{ID: "wf-fin-draft", TenantID: 12, Name: "财务报销核验草稿", Version: 1, IsPublished: false}
	wfDeleted := &types.WorkflowDefinition{ID: "wf-rd-del", TenantID: 11, Name: "已删工作流", Version: 1, IsPublished: true}
	wfArchived := &types.WorkflowDefinition{ID: "wf-arch", TenantID: 13, Name: "归档部门流", Version: 1, IsPublished: true}
	wfExt := &types.WorkflowDefinition{ID: "wf-ext", TenantID: 99, Name: "外部流", Version: 1, IsPublished: true}
	for _, wf := range []*types.WorkflowDefinition{wfPub, wfDraft, wfDeleted, wfArchived, wfExt} {
		require.NoError(t, db.Create(wf).Error)
	}
	require.NoError(t, db.Delete(wfDeleted).Error)

	s2Svc := NewEvalS2Service(repository.NewEvalS2Repository(db), nil, nil)
	s2Svc.SetTenantService(&task228TenantSvcStub{
		root: root,
		all:  []*types.Tenant{root, deptRD, deptFin, deptArchived, otherCompany},
	})

	catalog, err := s2Svc.ListCompanyTargetCatalog(context.Background(), rootID)
	require.NoError(t, err)
	require.NotNil(t, catalog)

	require.Len(t, catalog.Agents, 2, "only non-builtin non-deleted agents in root + active departments must appear")
	assert.Equal(t, "ag-root-1", catalog.Agents[0].ID)
	assert.Equal(t, "星辰集团总部", catalog.Agents[0].TenantName)
	assert.Empty(t, catalog.Agents[0].PromptVersions)

	assert.Equal(t, "ag-rd-1", catalog.Agents[1].ID)
	assert.Equal(t, uint64(11), catalog.Agents[1].TenantID)
	assert.Equal(t, "研发中心", catalog.Agents[1].TenantName)
	require.Len(t, catalog.Agents[1].PromptVersions, 3)
	assert.Equal(t, EvalTargetPromptVersionItem{Version: 3, Label: "v3", Status: "ab_testing"}, catalog.Agents[1].PromptVersions[0])
	assert.Equal(t, EvalTargetPromptVersionItem{Version: 2, Label: "RAG强化版", Status: "active"}, catalog.Agents[1].PromptVersions[1])
	assert.Equal(t, EvalTargetPromptVersionItem{Version: 1, Label: "初版基线", Status: "inactive"}, catalog.Agents[1].PromptVersions[2])

	require.Len(t, catalog.Workflows, 2, "only non-deleted workflows in root + active departments must appear")
	assert.Equal(t, EvalTargetWorkflowItem{
		ID: "wf-rd-pub", Name: "研发发布审批流", Version: 3, Status: "published", TenantID: 11, TenantName: "研发中心",
	}, catalog.Workflows[0])
	assert.Equal(t, EvalTargetWorkflowItem{
		ID: "wf-fin-draft", Name: "财务报销核验草稿", Version: 1, Status: "draft", TenantID: 12, TenantName: "财务部",
	}, catalog.Workflows[1])
}

// 6. X-P1-17: Directive export fetches up to 5000 rows (not truncated at ListDirectives' 100-row UI default)
// and serializes explicit snake_case JSON keys.
func TestTask228_DirectiveExportFullLimitAndSnakeCaseJSON(t *testing.T) {
	svc, db, _, _, _, _ := directiveHarness(t)
	rootAdmin := directiveCaller(1, "u-root-owner", types.TenantRoleOwner)

	base := time.Now().UTC().Add(-3 * time.Hour)
	for i := 0; i < 145; i++ {
		d := &types.SupervisorDirective{
			ID:                 fmt.Sprintf("dir-bulk-%03d", i),
			CompanyTenantID:    1,
			SenderUserID:       "u-root-owner",
			SenderRole:         string(types.TenantRoleOwner),
			TargetUserID:       "u-lisi",
			TargetDeptTenantID: 11,
			TargetKind:         types.DirectiveTargetHuman,
			DirectiveType:      types.DirectiveTypeInstruct,
			Title:              fmt.Sprintf("批示标题-%03d", i),
			Content:            fmt.Sprintf("批示内容-%03d", i),
			ReplySummary:       "已办结",
			Status:             types.DirectiveStatusCompleted,
			SentAt:             base.Add(time.Duration(i) * time.Second),
		}
		require.NoError(t, db.Create(d).Error)
	}

	// Default UI ListDirectives(Limit=0) still paginates at 100 rows.
	uiPage, total, err := svc.ListDirectives(rootAdmin, types.DirectiveListQuery{})
	require.NoError(t, err)
	assert.Equal(t, int64(145), total)
	assert.Len(t, uiPage, 100)

	// ExportDirectives(Limit=0) must return all 145 rows (up to max 5000).
	exported, err := svc.ExportDirectives(rootAdmin, types.DirectiveListQuery{}, false)
	require.NoError(t, err)
	require.Len(t, exported, 145, "ExportDirectives with Limit=0 must not truncate at 100")

	rawLine, err := json.Marshal(exported[0])
	require.NoError(t, err)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(rawLine, &decoded))

	for _, expectedKey := range []string{
		"id", "sent_at", "sender", "target", "target_kind",
		"dept_tenant_id", "type", "status", "title", "content", "reply_summary",
	} {
		_, exists := decoded[expectedKey]
		assert.True(t, exists, "exported JSONL row must contain snake_case key %q (got %s)", expectedKey, string(rawLine))
	}
	for _, forbiddenPascalKey := range []string{
		"ID", "SentAt", "Sender", "Target", "DeptTenant", "Type", "Status", "Title", "Content", "Reply",
	} {
		_, exists := decoded[forbiddenPascalKey]
		assert.False(t, exists, "exported JSONL row must not leak PascalCase key %q", forbiddenPascalKey)
	}
}
