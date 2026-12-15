package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupWorkflowHandlerTest(t *testing.T) (*gin.Engine, *AgentWorkflowHandler) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)

	migPath := filepath.Join("..", "..", "migrations", "sqlite", "000087_agent_workflows.up.sql")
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

	repo := repository.NewAgentWorkflowRepository(db)
	svc := service.NewAgentWorkflowService(repo, nil, nil, nil, nil, nil, nil)
	h := NewAgentWorkflowHandler(svc)

	r := gin.New()
	r.POST("/api/v1/workflows/:id/webhook", h.TriggerWebhook)

	auth := r.Group("/api/v1", func(c *gin.Context) {
		ctx := context.WithValue(c.Request.Context(), types.TenantIDContextKey, uint64(42))
		if _, ok := types.UserIDFromContext(ctx); !ok {
			ctx = context.WithValue(ctx, types.UserIDContextKey, "tester-1")
		}
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	auth.GET("/workflows/templates", h.ListTemplates)
	auth.POST("/workflows/validate", h.ValidateGraph)
	auth.GET("/workflows", h.ListWorkflows)
	auth.POST("/workflows", h.CreateWorkflow)
	auth.GET("/workflows/:id", h.GetWorkflow)
	auth.PUT("/workflows/:id", h.UpdateWorkflow)
	auth.DELETE("/workflows/:id", h.DeleteWorkflow)
	auth.POST("/workflows/:id/publish", h.PublishWorkflow)
	auth.POST("/workflows/:id/run", h.RunWorkflow)
	auth.GET("/workflows/:id/runs", h.ListRuns)
	auth.GET("/workflow-runs/:run_id", h.GetRun)
	auth.GET("/workflow-runs/:run_id/stream", h.StreamRun)
	auth.POST("/workflow-runs/:run_id/cancel", h.CancelRun)
	auth.POST("/workflow-runs/:run_id/nodes/:node_id/approve", h.ApproveNode)
	auth.POST("/workflow-runs/:run_id/nodes/:node_id/reject", h.RejectNode)
	return r, h
}

type workflowStreamRecorder struct {
	*httptest.ResponseRecorder
	firstFlush chan struct{}
}

func (w *workflowStreamRecorder) Flush() {
	w.ResponseRecorder.Flush()
	select {
	case <-w.firstFlush:
	default:
		close(w.firstFlush)
	}
}

func TestAgentWorkflowHandler_CancelAndResolve(t *testing.T) {
	router, h := setupWorkflowHandlerTest(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	def, _, err := h.svc.Create(ctx, 42, "tester-1", service.WorkflowCreateInput{
		Name: "cancel", Graph: service.BuiltinWorkflowTemplates()[0].Graph,
	})
	require.NoError(t, err)
	run, err := h.svc.StartRun(ctx, 42, "tester-1", def.ID,
		types.WorkflowTriggerManual, map[string]any{"risk_score": 85}, true)
	require.NoError(t, err)
	require.Equal(t, types.WorkflowRunWaitingApproval, run.Status)

	base := "/api/v1/workflow-runs/" + run.ID
	stream := &workflowStreamRecorder{httptest.NewRecorder(), make(chan struct{})}
	done := make(chan struct{})
	go func() {
		defer close(done)
		router.ServeHTTP(stream, httptest.NewRequest(http.MethodGet, base+"/stream", nil).WithContext(ctx))
	}()
	select {
	case <-stream.firstFlush:
	case <-ctx.Done():
		t.Fatal("initial snapshot missing")
	}
	for _, suffix := range []string{"/cancel", "/cancel", "/nodes/approval_1/approve", "/nodes/approval_1/reject"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, base+suffix, strings.NewReader("{}"))
		if suffix != "/cancel" {
			req = req.WithContext(context.WithValue(ctx, types.UserIDContextKey, "approver"))
		}
		router.ServeHTTP(w, req)
		if suffix == "/cancel" {
			require.Equal(t, http.StatusOK, w.Code)
		} else {
			require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
		}
	}
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("stream did not close after cancellation")
	}
	snapshots := strings.Split(stream.Body.String(), "event: snapshot\n")
	require.GreaterOrEqual(t, len(snapshots), 3)
	last := snapshots[len(snapshots)-1]
	require.Contains(t, last, `"status":"cancelled"`)
	require.NotContains(t, last, `"status":"waiting_approval"`)
	require.Contains(t, last, "event: run_cancelled")
}

func TestAgentWorkflowHandler_LifecycleAndSSEAndWebhook(t *testing.T) {
	r, _ := setupWorkflowHandlerTest(t)

	// 1. Templates endpoint
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/workflows/templates", nil))
	require.Equal(t, http.StatusOK, w.Code)

	// 2. Create webhook + approval workflow
	createBody := map[string]any{
		"name":        "API闭环测试流",
		"description": "验证创建、发布、运行、审批、SSE与Webhook",
		"graph": map[string]any{
			"nodes": []map[string]any{
				{"id": "t1", "type": "trigger", "label": "开始", "config": map[string]any{"trigger_type": "webhook"}},
				{"id": "a1", "type": "human_approval", "label": "审批", "config": map[string]any{"title": "请审"}},
				{"id": "o1", "type": "output", "label": "输出", "config": map[string]any{"template": "done-{{input.k}}"}},
			},
			"edges": []map[string]any{
				{"id": "e1", "source": "t1", "target": "a1"},
				{"id": "e2", "source": "a1", "target": "o1"},
			},
		},
	}
	raw, _ := json.Marshal(createBody)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/workflows", bytes.NewReader(raw)))
	require.Equal(t, http.StatusCreated, w.Code)
	var createdResp struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &createdResp))
	wfID := createdResp.Data.ID
	require.NotEmpty(t, wfID)

	// 3. Publish generates webhook secret
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/workflows/"+wfID+"/publish", bytes.NewReader([]byte(`{"published":true}`))))
	require.Equal(t, http.StatusOK, w.Code)
	var pubResp struct {
		Data struct {
			WebhookSecret string `json:"webhook_secret"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &pubResp))
	require.NotEmpty(t, pubResp.Data.WebhookSecret)

	// 4. Webhook with wrong secret -> 401
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/workflows/"+wfID+"/webhook?sync=true", bytes.NewReader([]byte(`{"k":"v1"}`)))
	reqBad.Header.Set("X-Workflow-Secret", "invalid")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, reqBad)
	require.Equal(t, http.StatusUnauthorized, w.Code)

	// 5. Webhook with valid secret -> 202 and pauses at human_approval
	reqOK := httptest.NewRequest(http.MethodPost, "/api/v1/workflows/"+wfID+"/webhook?sync=true", bytes.NewReader([]byte(`{"k":"v1"}`)))
	reqOK.Header.Set("X-Workflow-Secret", pubResp.Data.WebhookSecret)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, reqOK)
	require.Equal(t, http.StatusAccepted, w.Code)
	var runResp struct {
		Data struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &runResp))
	require.Equal(t, types.WorkflowRunWaitingApproval, runResp.Data.Status)

	// 6. Approve resumes run to completed
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(
		http.MethodPost,
		"/api/v1/workflow-runs/"+runResp.Data.ID+"/nodes/a1/approve",
		bytes.NewReader([]byte(`{"comment":"批准","sync":true}`)),
	))
	require.Equal(t, http.StatusOK, w.Code)
	var approvedResp struct {
		Data struct {
			Status string         `json:"status"`
			Output map[string]any `json:"output"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &approvedResp))
	require.Equal(t, types.WorkflowRunCompleted, approvedResp.Data.Status)
	require.Equal(t, "done-v1", approvedResp.Data.Output["result"])

	// 7. SSE stream for terminal run emits snapshot and exits cleanly
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/workflow-runs/"+runResp.Data.ID+"/stream", nil))
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), "event: snapshot")
	require.Contains(t, w.Body.String(), "done-v1")
}
