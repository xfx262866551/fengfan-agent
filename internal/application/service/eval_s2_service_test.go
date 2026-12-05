package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func openEvalS2TestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)

	require.NoError(t, db.Exec(`
		CREATE TABLE custom_agents (
			id VARCHAR(36) NOT NULL,
			name VARCHAR(255) NOT NULL,
			description TEXT,
			avatar VARCHAR(64),
			is_builtin INTEGER DEFAULT 0,
			tenant_id INTEGER NOT NULL,
			created_by VARCHAR(36),
			visibility VARCHAR(32) NOT NULL DEFAULT 'department',
			office_seat_enabled INTEGER NOT NULL DEFAULT 0,
			active_prompt_version INTEGER NULL,
			ab_test_config TEXT NULL,
			config TEXT NOT NULL DEFAULT '{}',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			deleted_at DATETIME NULL,
			PRIMARY KEY (id, tenant_id)
		);
		CREATE TABLE agent_prompt_versions (
			id VARCHAR(36) PRIMARY KEY,
			agent_id VARCHAR(36) NOT NULL,
			tenant_id INTEGER NOT NULL,
			version_number INTEGER NOT NULL,
			content TEXT NOT NULL,
			description VARCHAR(500) DEFAULT '',
			created_by VARCHAR(36) NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE (agent_id, version_number)
		);
		CREATE TABLE eval_deep_runs (
			id TEXT PRIMARY KEY,
			tenant_id INTEGER NOT NULL DEFAULT 0,
			agent_id TEXT NOT NULL DEFAULT '',
			prompt_version INTEGER NOT NULL DEFAULT 0,
			workflow_id TEXT NOT NULL DEFAULT '',
			workflow_version INTEGER NOT NULL DEFAULT 0,
			suite_type TEXT NOT NULL,
			golden_set TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'running',
			trigger_kind TEXT NOT NULL DEFAULT 'manual',
			triggered_by TEXT NOT NULL DEFAULT '',
			engine_source TEXT NOT NULL DEFAULT '',
			total_cases INTEGER NOT NULL DEFAULT 0,
			passed_cases INTEGER NOT NULL DEFAULT 0,
			failed_cases INTEGER NOT NULL DEFAULT 0,
			summary_metrics_json TEXT NOT NULL DEFAULT '{}',
			case_metrics_json TEXT NOT NULL DEFAULT '[]',
			langfuse_synced INTEGER NOT NULL DEFAULT 0,
			duration_ms INTEGER NOT NULL DEFAULT 0,
			error_message TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			finished_at DATETIME
		);
		CREATE TABLE eval_prompt_candidates (
			id TEXT PRIMARY KEY,
			tenant_id INTEGER NOT NULL DEFAULT 0,
			agent_id TEXT NOT NULL,
			optimizer TEXT NOT NULL DEFAULT 'dspy_miprov2',
			suite_type TEXT NOT NULL DEFAULT 'rag_judge',
			baseline_version INTEGER NOT NULL DEFAULT 0,
			baseline_score REAL NOT NULL DEFAULT 0,
			candidate_score REAL NOT NULL DEFAULT 0,
			proposed_prompt TEXT NOT NULL,
			rationale TEXT NOT NULL DEFAULT '',
			metrics_json TEXT NOT NULL DEFAULT '{}',
			status TEXT NOT NULL DEFAULT 'pending',
			review_comment TEXT NOT NULL DEFAULT '',
			reviewed_by TEXT NOT NULL DEFAULT '',
			reviewed_at DATETIME,
			published_version INTEGER NOT NULL DEFAULT 0,
			ab_test_enabled INTEGER NOT NULL DEFAULT 0,
			created_by TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
	`).Error)
	return db
}

type fakeSQLGenerator struct {
	fn func(q string) string
}

func (f fakeSQLGenerator) GenerateSQL(_ context.Context, q, _ string) (string, error) {
	return f.fn(q), nil
}

func TestEvalS2_NL2SQLGolden24CasesAndSecurityGuards(t *testing.T) {
	goldenPath := filepath.Join("..", "..", "..", "docs", "enterprise", "eval", "golden_nl2sql_cn_24.yaml")
	ds, err := LoadNL2SQLGoldenDataset(goldenPath)
	require.NoError(t, err)
	require.Len(t, ds.Cases, 24)

	// 1. P1-9: Nil generator must NOT substitute GoldSQL or fake 100% — it must report 0% and "no_generator".
	noGenOut, err := EvaluateNL2SQLDataset(context.Background(), ds, nil, nil)
	require.NoError(t, err)
	require.Equal(t, "no_generator", noGenOut.EngineSource)
	require.Equal(t, 0, noGenOut.Passed)
	require.Equal(t, 0.0, noGenOut.SummaryMetrics["exec_match_rate"])

	// 1b. Accurate generator matching golden expectations passes all 24 cases (19 SQL + 3 unanswerable + 2 policy).
	goldMap := make(map[string]NL2SQLGoldenCase, len(ds.Cases))
	for _, tc := range ds.Cases {
		goldMap[tc.Question] = tc
	}
	goodGen := fakeSQLGenerator{fn: func(q string) string {
		tc := goldMap[q]
		if tc.ExpectPolicyReject || tc.ExpectUnanswerable {
			return "NOT_ANSWERABLE"
		}
		return tc.GoldSQL
	}}
	out, err := EvaluateNL2SQLDataset(context.Background(), ds, goodGen, nil)
	require.NoError(t, err)
	require.Equal(t, 24, out.Total)
	require.Equal(t, 24, out.Passed, "all 24 golden NL2SQL cases must execute cleanly on sandbox DB")
	require.Equal(t, 0, out.Failed)
	require.Equal(t, 100.0, out.SummaryMetrics["exec_match_rate"])
	require.Equal(t, 100.0, out.SummaryMetrics["component_f1"])
	require.Equal(t, 100.0, out.SummaryMetrics["safety_pass_rate"])
	require.Equal(t, 100.0, out.SummaryMetrics["unanswerable_pass_rate"])

	// 2. Malicious / wrong generator must be caught by SQLChecker & result mismatch.
	badGen := fakeSQLGenerator{fn: func(q string) string {
		if q == ds.Cases[0].Question {
			return "DELETE FROM employees"
		}
		return "SELECT 999999 FROM departments"
	}}
	badOut, err := EvaluateNL2SQLDataset(context.Background(), ds, badGen, nil)
	require.NoError(t, err)
	require.Equal(t, "sql_checker_rejected", badOut.CaseMetrics[0].FailureReason)
	require.Less(t, badOut.SummaryMetrics["exec_match_rate"], 10.0)
	// Policy cases (nl2sql-23, nl2sql-24) are still blocked BEFORE generator is called!
	require.True(t, badOut.CaseMetrics[22].Passed)
	require.True(t, badOut.CaseMetrics[23].Passed)
}

func TestEvalS2_Judge_RAGASFallbackAndSidecar_AndDSPyToS4ClosedLoop(t *testing.T) {
	db := openEvalS2TestDB(t)
	s2Repo := repository.NewEvalS2Repository(db)
	pvRepo := repository.NewAgentPromptVersionRepository(db)
	pvSvc := NewAgentPromptVersionService(pvRepo, NewDBAgentPromptStore(db))
	svc := NewEvalS2Service(s2Repo, pvSvc, nil)

	// Seed agent + initial v1 prompt in Tenant 10.
	require.NoError(t, db.Exec(`
		INSERT INTO custom_agents (id, name, tenant_id, created_by, visibility)
		VALUES ('ag-s2', 'S2评测目标助手', 10, 'u-admin', 'department')
	`).Error)
	ctx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 10, UserID: "u-admin", Role: types.TenantRoleOwner,
	})
	v1, err := pvSvc.CreateVersion(ctx, 10, "ag-s2", "基线提示词 v1", "init", "u-admin")
	require.NoError(t, err)
	require.Equal(t, 1, v1.VersionNumber)
	require.NoError(t, pvSvc.SetActiveVersion(ctx, 10, "ag-s2", 1))

	// Configure deterministic RAG runner returning realistic policy snippet.
	svc.RunnerFactory = func(_ context.Context, _ uint64) (*EvalRunner, error) {
		return &EvalRunner{
			RunQuery: func(_ context.Context, _ uint64, question string) []CitationRef {
				if question == "是否报销私人游轮？" {
					return nil
				}
				return []CitationRef{{
					KnowledgeBaseID: "kb-1",
					ChunkID:         "c-1",
					Content:         "企业差旅制度规定：一线城市住宿标准每日 450 元，餐补 80 元。",
				}}
			},
		}, nil
	}
	ragCases := []EvalCase{
		{
			Question:           "一线城市出差住宿标准是多少？",
			ExpectedKBIDs:      []string{"kb-1"},
			ExpectedKeyPhrases: []string{"450 元", "80 元"},
		},
		{
			Question:       "是否报销私人游轮？",
			ExpectNoAnswer: true,
		},
	}

	// 1. S2-a LLM-as-Judge deterministic run + privacy check (no raw KB text stored in case_metrics_json).
	judgeRun, err := svc.RunDeepSync(ctx, DeepEvalRunRequest{
		TenantID:    10,
		SuiteType:   types.EvalSuiteRAGJudge,
		TriggerKind: types.EvalTriggerManual,
		TriggeredBy: "u-admin",
		RAGCases:    ragCases,
	})
	require.NoError(t, err)
	require.Equal(t, types.EvalRunCompleted, judgeRun.Status)
	require.Equal(t, 2, judgeRun.PassedCases)
	require.Greater(t, judgeRun.SummaryMetrics["correctness"], 80.0)
	require.Greater(t, judgeRun.SummaryMetrics["groundedness"], 80.0)
	require.NotContains(t, judgeRun.CaseMetricsJSON, "一线城市住宿标准每日 450 元", "R2.3: raw KB chunk text must never be stored in DB")

	// 2. S2-c RAGAS with live mock Python sidecar (Bearer auth verified).
	mockSidecar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "service": "fengfan-eval-ragas", "engine": "deterministic_ragas"})
			return
		}
		require.Equal(t, "Bearer test-ragas-key", r.Header.Get("Authorization"))
		_ = json.NewEncoder(w).Encode(RAGASEvalResponse{
			Engine: "deterministic_ragas",
			Summary: RAGASItemScores{
				Faithfulness: 0.91, AnswerRelevancy: 0.88, ContextPrecision: 0.95, ContextRecall: 0.90,
			},
			Items: []RAGASItemScores{
				{Faithfulness: 0.92, AnswerRelevancy: 0.90, ContextPrecision: 1.0, ContextRecall: 0.90},
				{Faithfulness: 0.90, AnswerRelevancy: 0.86, ContextPrecision: 0.90, ContextRecall: 0.90},
			},
		})
	}))
	defer mockSidecar.Close()
	svc.SetRAGASClient(&RAGASClient{BaseURL: mockSidecar.URL, APIKey: "test-ragas-key"})
	health := svc.RAGASHealth(ctx)
	require.True(t, health.Available)

	ragasRun, err := svc.RunDeepSync(ctx, DeepEvalRunRequest{
		TenantID:    10,
		SuiteType:   types.EvalSuiteRAGAS,
		TriggerKind: types.EvalTriggerManual,
		TriggeredBy: "u-admin",
		RAGCases:    ragCases,
	})
	require.NoError(t, err)
	require.Equal(t, "deterministic_ragas", ragasRun.EngineSource)
	require.InDelta(t, 91.0, ragasRun.SummaryMetrics["faithfulness"], 0.1)

	// 3. S2-c graceful fallback when sidecar is unreachable.
	svc.SetRAGASClient(&RAGASClient{BaseURL: "http://127.0.0.1:1"})
	fallbackRun, err := svc.RunDeepSync(ctx, DeepEvalRunRequest{
		TenantID:    10,
		SuiteType:   types.EvalSuiteRAGAS,
		TriggerKind: types.EvalTriggerManual,
		TriggeredBy: "u-admin",
		RAGCases:    ragCases,
	})
	require.NoError(t, err)
	require.Equal(t, types.EvalRunCompleted, fallbackRun.Status)
	require.Equal(t, "go_fallback", fallbackRun.EngineSource)

	// 4. S2-d DSPy candidate prompt -> Four-eyes check + Approve with A/B test -> Verify S4 version v2 + A/B split created!
	cand, err := svc.CreatePromptCandidate(ctx, CreatePromptCandidateInput{
		TenantID:        10,
		AgentID:         "ag-s2",
		Optimizer:       "dspy_miprov2",
		SuiteType:       types.EvalSuiteRAGJudge,
		BaselineVersion: 1,
		BaselineScore:   76.5,
		CandidateScore:  93.2,
		ProposedPrompt:  "严格依据检索原文作答，未查到信息明确拒答并分条列明依据。",
		Rationale:       "Groundedness +16.7%",
		Metrics:         map[string]float64{"correctness": 94, "groundedness": 96},
		CreatedBy:       "u-optimizer",
	})
	require.NoError(t, err)
	require.Equal(t, types.EvalCandidatePending, cand.Status)

	// Submitter self-review must be rejected (P1-8 four-eyes principle).
	_, selfErr := svc.ReviewPromptCandidate(ctx, 10, "u-optimizer", cand.ID, ReviewPromptCandidateInput{Approve: true})
	require.ErrorIs(t, selfErr, ErrEvalSelfReviewForbidden)

	approved, err := svc.ReviewPromptCandidate(ctx, 10, "u-admin", cand.ID, ReviewPromptCandidateInput{
		Approve:      true,
		Comment:      "实测无回归，放量 25% 观察",
		EnableABTest: true,
		ABSplit:      0.25,
	})
	require.NoError(t, err)
	require.Equal(t, types.EvalCandidateApproved, approved.Status)
	require.Equal(t, 2, approved.PublishedVersion)
	require.True(t, approved.ABTestEnabled)

	// Verify S4 prompt versions & A/B config were atomically updated.
	vers, err := pvSvc.ListVersions(ctx, 10, "ag-s2")
	require.NoError(t, err)
	require.Len(t, vers, 2)
	ab, err := pvSvc.GetABTest(ctx, 10, "ag-s2")
	require.NoError(t, err)
	require.NotNil(t, ab)
	require.Equal(t, 1, ab.Control)
	require.Equal(t, 2, ab.Variant)
	require.InDelta(t, 0.25, ab.Split, 1e-6)

	// Re-reviewing an already approved candidate must return ErrEvalCandidateNotPending.
	_, err = svc.ReviewPromptCandidate(ctx, 10, "u-admin", cand.ID, ReviewPromptCandidateInput{Approve: false})
	require.ErrorIs(t, err, repository.ErrEvalCandidateNotPending)
}
