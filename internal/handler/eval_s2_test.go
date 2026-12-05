package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type stubEvalSettingSvc struct {
	interfaces.SystemSettingService
	enabled bool
}

func (s *stubEvalSettingSvc) GetBool(_ context.Context, _ string, _ string, _ bool) bool {
	return s.enabled
}

type stubEvalSQLGen struct {
	byQuestion map[string]service.NL2SQLGoldenCase
}

func (g stubEvalSQLGen) GenerateSQL(_ context.Context, q, _ string) (string, error) {
	tc := g.byQuestion[q]
	if tc.ExpectPolicyReject || tc.ExpectUnanswerable {
		return "NOT_ANSWERABLE", nil
	}
	return tc.GoldSQL, nil
}

type stubEvalOrgSvc struct {
	interfaces.OrgStructureService
	companyAdmins map[string]bool
}

func (s *stubEvalOrgSvc) IsCompanyAdmin(_ context.Context, userID string) (bool, error) {
	return s.companyAdmins[userID], nil
}

func TestEvalHandler_S2EndpointsRBACAndSwitchGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)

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
			id VARCHAR(36) PRIMARY KEY, agent_id VARCHAR(36) NOT NULL, tenant_id INTEGER NOT NULL,
			version_number INTEGER NOT NULL, content TEXT NOT NULL, description VARCHAR(500) DEFAULT '',
			created_by VARCHAR(36) NOT NULL DEFAULT '', created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE (agent_id, version_number)
		);
		CREATE TABLE eval_deep_runs (
			id TEXT PRIMARY KEY, tenant_id INTEGER NOT NULL DEFAULT 0,
			agent_id TEXT NOT NULL DEFAULT '', prompt_version INTEGER NOT NULL DEFAULT 0,
			workflow_id TEXT NOT NULL DEFAULT '', workflow_version INTEGER NOT NULL DEFAULT 0,
			suite_type TEXT NOT NULL,
			golden_set TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'running',
			trigger_kind TEXT NOT NULL DEFAULT 'manual', triggered_by TEXT NOT NULL DEFAULT '',
			engine_source TEXT NOT NULL DEFAULT '', total_cases INTEGER NOT NULL DEFAULT 0,
			passed_cases INTEGER NOT NULL DEFAULT 0, failed_cases INTEGER NOT NULL DEFAULT 0,
			summary_metrics_json TEXT NOT NULL DEFAULT '{}', case_metrics_json TEXT NOT NULL DEFAULT '[]',
			langfuse_synced INTEGER NOT NULL DEFAULT 0, duration_ms INTEGER NOT NULL DEFAULT 0,
			error_message TEXT NOT NULL DEFAULT '', created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			finished_at DATETIME
		);
		CREATE TABLE eval_prompt_candidates (
			id TEXT PRIMARY KEY, tenant_id INTEGER NOT NULL DEFAULT 0, agent_id TEXT NOT NULL,
			optimizer TEXT NOT NULL DEFAULT 'dspy_miprov2', suite_type TEXT NOT NULL DEFAULT 'rag_judge',
			baseline_version INTEGER NOT NULL DEFAULT 0, baseline_score REAL NOT NULL DEFAULT 0,
			candidate_score REAL NOT NULL DEFAULT 0, proposed_prompt TEXT NOT NULL,
			rationale TEXT NOT NULL DEFAULT '', metrics_json TEXT NOT NULL DEFAULT '{}',
			status TEXT NOT NULL DEFAULT 'pending', review_comment TEXT NOT NULL DEFAULT '',
			reviewed_by TEXT NOT NULL DEFAULT '', reviewed_at DATETIME,
			published_version INTEGER NOT NULL DEFAULT 0, ab_test_enabled INTEGER NOT NULL DEFAULT 0,
			created_by TEXT NOT NULL DEFAULT '', created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
		INSERT INTO custom_agents (id, name, tenant_id, created_by, visibility)
		VALUES ('ag-1', 'S2测试智能体', 1, 'u-company-admin', 'department');
	`).Error)

	settingSvc := &stubEvalSettingSvc{enabled: false}
	orgSvc := &stubEvalOrgSvc{companyAdmins: map[string]bool{
		"u-company-admin":   true,
		"u-company-admin-2": true,
	}}

	evalSvc := service.NewEvalService(repository.NewEvalRunRepository(db))
	pvSvc := service.NewAgentPromptVersionService(
		repository.NewAgentPromptVersionRepository(db),
		service.NewDBAgentPromptStore(db),
	)
	s2Svc := service.NewEvalS2Service(repository.NewEvalS2Repository(db), pvSvc, nil)
	goldenNLPath := filepath.Join("..", "..", "docs", "enterprise", "eval", "golden_nl2sql_cn_24.yaml")
	ds, err := service.LoadNL2SQLGoldenDataset(goldenNLPath)
	require.NoError(t, err)
	qMap := make(map[string]service.NL2SQLGoldenCase, len(ds.Cases))
	for _, tc := range ds.Cases {
		qMap[tc.Question] = tc
	}
	s2Svc.NL2SQLGenerator = stubEvalSQLGen{byQuestion: qMap}
	h := NewEvalHandler(evalSvc, settingSvc, orgSvc, db)
	h.SetS2Service(s2Svc)
	h.NL2SQLGoldenPath = goldenNLPath

	r := gin.New()
	r.Use(func(c *gin.Context) {
		uid := c.GetHeader("X-Test-User")
		if uid != "" {
			ctx := types.WithCaller(c.Request.Context(), types.Caller{
				TenantID: 1, UserID: uid, Role: types.TenantRoleOwner,
			})
			c.Request = c.Request.WithContext(ctx)
		}
		c.Next()
	})
	g := r.Group("/api/v1/eval")
	g.GET("/langfuse-templates", h.GetLangfuseTemplates)
	g.GET("/ragas/health", h.GetRAGASHealth)
	g.POST("/deep-runs", h.TriggerDeepRun)
	g.GET("/deep-runs", h.ListDeepRuns)
	g.GET("/deep-runs/:id", h.GetDeepRun)
	g.GET("/prompt-candidates", h.ListPromptCandidates)
	g.POST("/prompt-candidates", h.CreatePromptCandidate)
	g.POST("/prompt-candidates/:id/review", h.ReviewPromptCandidate)

	call := func(method, path, uid string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Content-Type", "application/json")
		if uid != "" {
			req.Header.Set("X-Test-User", uid)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	// 1. Feature switch OFF -> 404 (hides existence even from company admin).
	require.Equal(t, http.StatusNotFound, call(http.MethodGet, "/api/v1/eval/langfuse-templates", "u-company-admin", nil).Code)
	require.Equal(t, http.StatusNotFound, call(http.MethodGet, "/api/v1/eval/deep-runs", "u-viewer", nil).Code)

	// 2. Feature switch ON: non-company-admin (viewer / dept-admin) -> 403.
	settingSvc.enabled = true
	require.Equal(t, http.StatusForbidden, call(http.MethodGet, "/api/v1/eval/langfuse-templates", "u-dept-admin", nil).Code)
	require.Equal(t, http.StatusForbidden, call(http.MethodPost, "/api/v1/eval/deep-runs", "u-viewer", map[string]any{"suite_type": "nl2sql"}).Code)
	require.Equal(t, http.StatusForbidden, call(http.MethodPost, "/api/v1/eval/prompt-candidates", "u-dept-admin", map[string]any{"agent_id": "ag-1", "proposed_prompt": "x"}).Code)

	// 3. Company admin: templates 200, sync NL2SQL run 200 (24/24), candidate create 201 & review 200!
	wTpl := call(http.MethodGet, "/api/v1/eval/langfuse-templates", "u-company-admin", nil)
	require.Equal(t, http.StatusOK, wTpl.Code)
	require.Contains(t, wTpl.Body.String(), "correctness")

	wNL := call(http.MethodPost, "/api/v1/eval/deep-runs", "u-company-admin", map[string]any{"suite_type": "nl2sql", "sync": true})
	require.Equal(t, http.StatusOK, wNL.Code, wNL.Body.String())
	var nlResp struct {
		Data types.EvalDeepRun `json:"data"`
	}
	require.NoError(t, json.Unmarshal(wNL.Body.Bytes(), &nlResp))
	require.Equal(t, 24, nlResp.Data.TotalCases)
	require.Equal(t, 24, nlResp.Data.PassedCases)

	wCand := call(http.MethodPost, "/api/v1/eval/prompt-candidates", "u-company-admin", map[string]any{
		"agent_id":        "ag-1",
		"baseline_score":  72.0,
		"candidate_score": 91.5,
		"proposed_prompt": "强化企业知识库依据溯源与拒答规则。",
		"rationale":       "DSPy MIPROv2 +19.5%",
	})
	require.Equal(t, http.StatusCreated, wCand.Code, wCand.Body.String())
	var candResp struct {
		Data types.EvalPromptCandidate `json:"data"`
	}
	require.NoError(t, json.Unmarshal(wCand.Body.Bytes(), &candResp))

	// Path traversal in golden_set must be rejected with 400 (P2 security guard).
	wTraverse := call(http.MethodPost, "/api/v1/eval/deep-runs", "u-company-admin", map[string]any{
		"suite_type": "nl2sql",
		"golden_set": "../../etc/passwd",
		"sync":       true,
	})
	require.Equal(t, http.StatusBadRequest, wTraverse.Code)

	// Submitter self-review must return 403 Forbidden (P1-8 four-eyes principle).
	wSelfRev := call(http.MethodPost, "/api/v1/eval/prompt-candidates/"+candResp.Data.ID+"/review", "u-company-admin", map[string]any{
		"approve":    true,
		"set_active": true,
		"comment":    "自审应被拦截",
	})
	require.Equal(t, http.StatusForbidden, wSelfRev.Code)

	// Second independent company admin approves -> 200 OK.
	wRev := call(http.MethodPost, "/api/v1/eval/prompt-candidates/"+candResp.Data.ID+"/review", "u-company-admin-2", map[string]any{
		"approve":    true,
		"set_active": true,
		"comment":    "审核通过上线",
	})
	require.Equal(t, http.StatusOK, wRev.Code, wRev.Body.String())
	var revResp struct {
		Data types.EvalPromptCandidate `json:"data"`
	}
	require.NoError(t, json.Unmarshal(wRev.Body.Bytes(), &revResp))
	require.Equal(t, types.EvalCandidateApproved, revResp.Data.Status)
	require.Equal(t, 1, revResp.Data.PublishedVersion)
}
