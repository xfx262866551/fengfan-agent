package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/tracing/langfuse"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// DeepEvalRunRequest configures an S2 deep evaluation run (rag_judge | nl2sql | ragas).
type DeepEvalRunRequest struct {
	TenantID       uint64
	SuiteType      types.EvalSuiteType
	TriggerKind    types.EvalTriggerKind
	TriggeredBy    string
	GoldenSet      string
	RAGCases       []EvalCase
	SuperviseKBIDs []string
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
}

// ReviewPromptCandidateInput approves or rejects a candidate prompt, optionally publishing to S4.
type ReviewPromptCandidateInput struct {
	Approve      bool
	Comment      string
	SetActive    bool
	EnableABTest bool
	ABSplit      float64
}

// EvalS2Service orchestrates S2-a (LLM-as-Judge), S2-b (NL2SQL), S2-c (RAGAS), and S2-d (DSPy -> S4).
type EvalS2Service struct {
	repo            *repository.EvalS2Repository
	ragasClient     *RAGASClient
	promptSvc       *AgentPromptVersionService
	modelSvc        interfaces.ModelService
	langfuseMgr     *langfuse.Manager
	RunnerFactory   func(ctx context.Context, tenantID uint64) (*EvalRunner, error)
	NL2SQLGenerator SQLGenerator
	JudgeModel      chat.Chat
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
	run := &types.EvalDeepRun{
		TenantID:    req.TenantID,
		SuiteType:   req.SuiteType,
		GoldenSet:   req.GoldenSet,
		Status:      types.EvalRunRunning,
		TriggerKind: req.TriggerKind,
		TriggeredBy: req.TriggeredBy,
		CreatedAt:   time.Now().UTC(),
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
	run := &types.EvalDeepRun{
		TenantID:    req.TenantID,
		SuiteType:   req.SuiteType,
		GoldenSet:   req.GoldenSet,
		Status:      types.EvalRunRunning,
		TriggerKind: req.TriggerKind,
		TriggeredBy: req.TriggeredBy,
		CreatedAt:   time.Now().UTC(),
	}
	if err := s.repo.StartDeepRun(ctx, run); err != nil {
		return nil, err
	}
	s.executeDeepRun(ctx, run, req)
	return s.repo.GetDeepRun(ctx, req.TenantID, run.ID)
}

func (s *EvalS2Service) executeDeepRun(ctx context.Context, run *types.EvalDeepRun, req DeepEvalRunRequest) {
	started := time.Now()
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
	path := strings.TrimSpace(req.GoldenSet)
	if path == "" {
		path = DefaultNL2SQLGoldenPath()
	}
	ds, err := LoadNL2SQLGoldenDataset(path)
	if err != nil {
		_ = s.repo.FinishDeepRun(ctx, run.ID, types.EvalRunFailed, "error", 0, 0, 0, nil, nil, false,
			time.Since(started).Milliseconds(), err.Error())
		return
	}
	gen := s.NL2SQLGenerator
	if gen == nil {
		if m := s.resolveDefaultChatModel(ctx, req.TenantID); m != nil {
			gen = NewLLMSQLGenerator(m)
		}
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
}

func (s *EvalS2Service) execRAGJudge(ctx context.Context, run *types.EvalDeepRun, req DeepEvalRunRequest, started time.Time) {
	inputs, err := s.collectRAGCaseInputs(ctx, req)
	if err != nil {
		_ = s.repo.FinishDeepRun(ctx, run.ID, types.EvalRunFailed, "error", 0, 0, 0, nil, nil, false,
			time.Since(started).Milliseconds(), err.Error())
		return
	}
	judgeModel := s.JudgeModel
	if judgeModel == nil {
		judgeModel = s.resolveDefaultChatModel(ctx, req.TenantID)
	}
	res := EvaluateLLMJudge(ctx, inputs, judgeModel, s.activeLangfuse())
	_ = s.repo.FinishDeepRun(ctx, run.ID, types.EvalRunCompleted, res.EngineSource,
		res.Total, res.Passed, res.Failed, res.SummaryMetrics, res.CaseMetrics,
		res.LangfuseSynced, time.Since(started).Milliseconds(), "")
}

func (s *EvalS2Service) execRAGAS(ctx context.Context, run *types.EvalDeepRun, req DeepEvalRunRequest, started time.Time) {
	inputs, err := s.collectRAGCaseInputs(ctx, req)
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
			if resp.Engine != "" {
				engineSource = "python_ragas"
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
		ok := sc.Faithfulness >= 0.60 && avg >= 0.55
		if in.ExpectNoAnswer {
			ok = in.RetrievalPassed && in.Traceable
		}
		reason := ""
		if !ok {
			if sc.Faithfulness < 0.60 {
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
}

func (s *EvalS2Service) collectRAGCaseInputs(ctx context.Context, req DeepEvalRunRequest) ([]JudgeCaseInput, error) {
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
	runCtx := superviseContext(ctx, req.SuperviseKBIDs)
	out := make([]JudgeCaseInput, 0, len(req.RAGCases))
	for i, ec := range req.RAGCases {
		var citations []CitationRef
		traceable := true
		passed := false
		failureReason := ""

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
		}

		contexts := make([]string, 0, len(citations))
		for _, c := range citations {
			if txt := strings.TrimSpace(c.Content); txt != "" {
				contexts = append(contexts, txt)
			}
		}
		answer := synthesizeGroundedAnswer(ec, contexts)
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

func synthesizeGroundedAnswer(ec EvalCase, contexts []string) string {
	if len(contexts) == 0 {
		if ec.ExpectNoAnswer {
			return "知识库中未检索到相关信息，无法回答该问题。"
		}
		return ""
	}
	// Compose concise grounded summary strictly from retrieved chunks (never persisted to DB).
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

func (s *EvalS2Service) resolveDefaultChatModel(ctx context.Context, tenantID uint64) chat.Chat {
	if s.modelSvc == nil {
		return nil
	}
	// Resolve tenant default KnowledgeQA chat model if configured; nil falls back cleanly.
	ctx = context.WithValue(ctx, types.TenantIDContextKey, tenantID)
	models, err := s.modelSvc.ListModels(ctx)
	if err != nil {
		return nil
	}
	for _, m := range models {
		if m != nil && m.Type == types.ModelTypeKnowledgeQA && m.Status == types.ModelStatusActive && m.IsDefault {
			if c, cerr := s.modelSvc.GetChatModel(ctx, m.ID); cerr == nil {
				return c
			}
		}
	}
	for _, m := range models {
		if m != nil && m.Type == types.ModelTypeKnowledgeQA && m.Status == types.ModelStatusActive {
			if c, cerr := s.modelSvc.GetChatModel(ctx, m.ID); cerr == nil {
				return c
			}
		}
	}
	return nil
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

// CreatePromptCandidate registers an offline-optimized candidate prompt (e.g. from DSPy MIPROv2).
func (s *EvalS2Service) CreatePromptCandidate(
	ctx context.Context, in CreatePromptCandidateInput,
) (*types.EvalPromptCandidate, error) {
	if strings.TrimSpace(in.AgentID) == "" {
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
	cand := &types.EvalPromptCandidate{
		TenantID:        in.TenantID,
		AgentID:         strings.TrimSpace(in.AgentID),
		Optimizer:       opt,
		SuiteType:       suite,
		BaselineVersion: in.BaselineVersion,
		BaselineScore:   roundMetric(in.BaselineScore),
		CandidateScore:  roundMetric(in.CandidateScore),
		ProposedPrompt:  in.ProposedPrompt,
		Rationale:       strings.TrimSpace(in.Rationale),
		Metrics:         in.Metrics,
		Status:          types.EvalCandidatePending,
		CreatedBy:       in.CreatedBy,
	}
	if err := s.repo.CreateCandidate(ctx, cand); err != nil {
		return nil, err
	}
	return cand, nil
}

// ListPromptCandidates lists candidate prompts for a tenant.
func (s *EvalS2Service) ListPromptCandidates(
	ctx context.Context, tenantID uint64, status types.EvalPromptCandidateStatus, agentID string, limit int,
) ([]types.EvalPromptCandidate, error) {
	return s.repo.ListCandidates(ctx, tenantID, status, agentID, limit)
}

// ReviewPromptCandidate approves or rejects a candidate prompt. On approval it atomically creates
// a new S4 immutable prompt version and optionally activates it or enables an S4 A/B split.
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

	if !in.Approve {
		return s.repo.MarkCandidateReviewed(
			ctx, tenantID, candidateID, types.EvalCandidateRejected, reviewerID, in.Comment, 0, false,
		)
	}

	publishedVer := 0
	abEnabled := false
	if s.promptSvc != nil {
		desc := fmt.Sprintf("[S2 %s] %.1f -> %.1f", cand.Optimizer, cand.BaselineScore, cand.CandidateScore)
		if strings.TrimSpace(in.Comment) != "" {
			desc += " · " + strings.TrimSpace(in.Comment)
		}
		ver, cerr := s.promptSvc.CreateVersion(ctx, tenantID, cand.AgentID, cand.ProposedPrompt, desc, reviewerID)
		if cerr != nil {
			return nil, fmt.Errorf("publish to S4 prompt versions: %w", cerr)
		}
		publishedVer = ver.VersionNumber

		if in.SetActive {
			if aerr := s.promptSvc.SetActiveVersion(ctx, tenantID, cand.AgentID, publishedVer); aerr != nil {
				return nil, fmt.Errorf("activate S4 prompt version: %w", aerr)
			}
		}
		if in.EnableABTest {
			controlVer := cand.BaselineVersion
			if controlVer <= 0 {
				if active, _ := s.promptSvc.GetActiveVersion(ctx, tenantID, cand.AgentID); active != nil && *active > 0 {
					controlVer = *active
				} else if publishedVer > 1 {
					controlVer = publishedVer - 1
				} else {
					controlVer = publishedVer
				}
			}
			split := in.ABSplit
			if split <= 0 || split > 1 {
				split = 0.2
			}
			if aberr := s.promptSvc.SetABTest(ctx, tenantID, cand.AgentID, &types.ABTestConfig{
				Control: controlVer,
				Variant: publishedVer,
				Split:   split,
			}); aberr != nil {
				return nil, fmt.Errorf("enable S4 A/B test: %w", aberr)
			}
			abEnabled = true
		}
	}

	return s.repo.MarkCandidateReviewed(
		ctx, tenantID, candidateID, types.EvalCandidateApproved, reviewerID, in.Comment, publishedVer, abEnabled,
	)
}
