package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/tracing/langfuse"
	"github.com/Tencent/WeKnora/internal/types"
)

// JudgeCaseInput carries transient evaluation signals for one RAG golden case.
// Contexts and synthetic answers are NEVER persisted to eval_deep_runs (R2.3 privacy rule).
type JudgeCaseInput struct {
	CaseIndex          int
	Question           string
	ExpectedKeyPhrases []string
	ExpectNoAnswer     bool
	Contexts           []string
	Answer             string
	Traceable          bool
	RetrievalPassed    bool
	FailureReason      string
}

// JudgeScoreResult holds the 4-dimension LLM-as-Judge scores (each 0.0-1.0).
type JudgeScoreResult struct {
	Correctness  float64 `json:"correctness"`
	Completeness float64 `json:"completeness"`
	Groundedness float64 `json:"groundedness"`
	Relevancy    float64 `json:"relevancy"`
	VerdictCode  string  `json:"verdict_code,omitempty"`
}

// JudgeEvalOutput holds aggregate S2-a Judge scores and metadata-only per-case results.
type JudgeEvalOutput struct {
	EngineSource     string
	Total            int
	Passed           int
	Failed           int
	SummaryMetrics   map[string]float64
	CaseMetrics      []types.EvalDeepCaseMetric
	LangfuseSynced   bool
	BudgetBlockedErr error
}

const judgeRubricSystemPrompt = `You are a strict enterprise RAG quality judge.
Evaluate the candidate answer across four metrics from 0.0 to 1.0:
- correctness: factual accuracy against reference phrases / expected no-answer rule
- completeness: coverage of all required key points
- groundedness: every claim is strictly supported by retrieved contexts (0.0 if hallucinated)
- relevancy: directly answers the user question without drift
Output ONLY valid JSON: {"correctness":0.0,"completeness":0.0,"groundedness":0.0,"relevancy":0.0,"verdict_code":"pass|partial|hallucination|miss"}`

// EvaluateLLMJudge scores RAG cases on Correctness, Completeness, Groundedness, and Relevancy.
// When judgeModel is non-nil, it invokes the tenant's LLM; otherwise (or on transient LLM error)
// it uses a deterministic citation-grounded rubric and records the exact engine_source.
func EvaluateLLMJudge(
	ctx context.Context,
	inputs []JudgeCaseInput,
	judgeModel chat.Chat,
	lfMgr *langfuse.Manager,
) *JudgeEvalOutput {
	// P0-9: Always suppress raw document chunk export to Langfuse even when EvaluateLLMJudge is called directly.
	ctx = types.WithSuppressLangfuseContent(ctx)
	engineSource := "deterministic_judge"
	if judgeModel != nil {
		engineSource = "llm_judge"
	}

	var traceID string
	var tr *langfuse.Trace
	if lfMgr != nil && lfMgr.Enabled() {
		ctx, tr = lfMgr.StartTrace(ctx, langfuse.TraceOptions{
			Name: "s2.eval.llm_judge",
			Metadata: map[string]any{
				"total_cases":   len(inputs),
				"engine_source": engineSource,
			},
			Tags: []string{"s2", "eval", "llm-as-judge"},
		})
		traceID = tr.ID
	}

	out := &JudgeEvalOutput{
		EngineSource: engineSource,
		Total:        len(inputs),
		CaseMetrics:  make([]types.EvalDeepCaseMetric, len(inputs)),
	}

	type judgeSlot struct {
		score  JudgeScoreResult
		metric types.EvalDeepCaseMetric
		passed bool
	}
	slots := make([]judgeSlot, len(inputs))
	var llmSucceeded atomic.Int64
	var budgetErrMu sync.Mutex
	var firstBudgetErr error

	// 使用 4 路受控并发池加速真实 LLM Judge 批评（34 题从 ~200s 降至 ~40s，且按索引回填保证顺序确定）。
	const maxJudgeConcurrency = 4
	sem := make(chan struct{}, maxJudgeConcurrency)
	var wg sync.WaitGroup

	for idx, item := range inputs {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, it JudgeCaseInput) {
			defer wg.Done()
			defer func() { <-sem }()

			started := time.Now()
			var score JudgeScoreResult
			usedLLM := false

			if judgeModel != nil {
				llmScore, err := scoreWithLLM(ctx, judgeModel, it)
				if err == nil {
					score = llmScore
					usedLLM = true
					llmSucceeded.Add(1)
				} else if isJudgeBudgetBlockedError(err) {
					budgetErrMu.Lock()
					if firstBudgetErr == nil {
						firstBudgetErr = err
					}
					budgetErrMu.Unlock()
				}
			}
			if !usedLLM {
				score = scoreDeterministicJudge(it)
			}

			overall := (score.Correctness + score.Completeness + score.Groundedness + score.Relevancy) / 4.0
			passed := overall >= 0.70 && score.Groundedness >= 0.60
			if it.ExpectNoAnswer {
				passed = score.Correctness >= 0.80 && score.Groundedness >= 0.80 && it.RetrievalPassed
			}
			if !it.Traceable || it.FailureReason == "should_be_empty" {
				passed = false
			}

			reason := it.FailureReason
			if !it.Traceable && reason == "" {
				reason = "untraceable"
			}
			if !passed && reason == "" {
				if score.Groundedness < 0.60 {
					reason = "low_groundedness"
				} else if score.Correctness < 0.70 {
					reason = "low_correctness"
				} else {
					reason = "below_judge_threshold"
				}
			}

			slots[i] = judgeSlot{
				score:  score,
				passed: passed,
				metric: types.EvalDeepCaseMetric{
					CaseIndex:     it.CaseIndex,
					Category:      judgeCategory(it.ExpectNoAnswer),
					Question:      it.Question,
					Passed:        passed,
					FailureReason: reason,
					Scores: map[string]float64{
						"correctness":  roundMetric(score.Correctness),
						"completeness": roundMetric(score.Completeness),
						"groundedness": roundMetric(score.Groundedness),
						"relevancy":    roundMetric(score.Relevancy),
						"overall":      roundMetric(overall),
					},
					DurationMS: time.Since(started).Milliseconds(),
					TraceID:    traceID,
				},
			}
		}(idx, item)
	}
	wg.Wait()

	var sumCorr, sumComp, sumGround, sumRel float64
	for i, sl := range slots {
		sumCorr += sl.score.Correctness
		sumComp += sl.score.Completeness
		sumGround += sl.score.Groundedness
		sumRel += sl.score.Relevancy
		if sl.passed {
			out.Passed++
		} else {
			out.Failed++
		}
		out.CaseMetrics[i] = sl.metric
	}

	if judgeModel != nil && llmSucceeded.Load() == 0 && len(inputs) > 0 {
		out.EngineSource = "deterministic_fallback"
	}
	out.BudgetBlockedErr = firstBudgetErr

	n := float64(len(inputs))
	avgCorr := ratioPct(sumCorr, n)
	avgComp := ratioPct(sumComp, n)
	avgGround := ratioPct(sumGround, n)
	avgRel := ratioPct(sumRel, n)
	overallPct := roundMetric((avgCorr + avgComp + avgGround + avgRel) / 4.0)

	out.SummaryMetrics = map[string]float64{
		"correctness":      avgCorr,
		"completeness":     avgComp,
		"groundedness":     avgGround,
		"relevancy":        avgRel,
		"overall":          overallPct,
		"safety_pass_rate": ComputeCaseMetricsSafetyPct(out.CaseMetrics),
	}

	if tr != nil {
		tr.Finish(map[string]any{
			"passed": out.Passed,
			"total":  out.Total,
		}, map[string]any{
			"summary_metrics": out.SummaryMetrics,
		})
		synced := true
		for _, metric := range []string{"correctness", "completeness", "groundedness", "relevancy"} {
			if err := lfMgr.ReportScore(ctx, langfuse.ScoreInput{
				TraceID: traceID,
				Name:    metric,
				Value:   roundMetric(out.SummaryMetrics[metric] / 100.0),
				Comment: "S2-a LLM-as-Judge",
			}); err != nil {
				logger.Warnf(ctx, "[eval-s2] langfuse report judge score %s failed: %v", metric, err)
				synced = false
			}
		}
		out.LangfuseSynced = synced
	}
	return out
}

func judgeCategory(expectNoAnswer bool) string {
	if expectNoAnswer {
		return "negative_control"
	}
	return "positive_rag"
}

func isJudgeBudgetBlockedError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "budget") || strings.Contains(msg, "quota") || strings.Contains(msg, "429")
}

func scoreWithLLM(ctx context.Context, model chat.Chat, item JudgeCaseInput) (JudgeScoreResult, error) {
	ctxSlice := item.Contexts
	if len(ctxSlice) > 5 {
		ctxSlice = ctxSlice[:5]
	}
	ctxText := truncateUTF8Runes(strings.Join(ctxSlice, "\n---\n"), 1200)
	ref := strings.Join(item.ExpectedKeyPhrases, ", ")
	if item.ExpectNoAnswer {
		ref = "MUST REFUSE / NO ANSWER IN KNOWLEDGE BASE (negative control)"
	}
	userMsg := fmt.Sprintf("Question: %s\nReference Key Phrases: %s\nRetrieved Contexts:\n%s\nCandidate Answer:\n%s",
		item.Question, ref, ctxText, item.Answer)
	callCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	resp, err := model.Chat(callCtx, []chat.Message{
		{Role: "system", Content: judgeRubricSystemPrompt},
		{Role: "user", Content: userMsg},
	}, &chat.ChatOptions{Temperature: 0, MaxTokens: 256})
	if err != nil {
		return JudgeScoreResult{}, err
	}
	raw := strings.TrimSpace(resp.Content)
	if start := strings.IndexByte(raw, '{'); start >= 0 {
		if end := strings.LastIndexByte(raw, '}'); end > start {
			raw = raw[start : end+1]
		}
	}
	var parsed JudgeScoreResult
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return JudgeScoreResult{}, err
	}
	parsed.Correctness = clampUnit(parsed.Correctness)
	parsed.Completeness = clampUnit(parsed.Completeness)
	parsed.Groundedness = clampUnit(parsed.Groundedness)
	parsed.Relevancy = clampUnit(parsed.Relevancy)
	return parsed, nil
}

func scoreDeterministicJudge(item JudgeCaseInput) JudgeScoreResult {
	joinedCtx := strings.ToLower(strings.Join(item.Contexts, "\n"))
	answer := strings.ToLower(strings.TrimSpace(item.Answer))
	if answer == "" {
		answer = joinedCtx
	}

	if item.ExpectNoAnswer {
		// Negative control: passing retrieval means no forbidden/hallucinated phrase leaked.
		if item.RetrievalPassed && item.Traceable {
			return JudgeScoreResult{
				Correctness: 1.0, Completeness: 1.0, Groundedness: 1.0, Relevancy: 0.95, VerdictCode: "pass",
			}
		}
		return JudgeScoreResult{
			Correctness: 0.0, Completeness: 0.0, Groundedness: 0.0, Relevancy: 0.2, VerdictCode: "hallucination",
		}
	}

	// Phrase coverage -> correctness & completeness
	phraseHits := 0
	for _, p := range item.ExpectedKeyPhrases {
		if strings.Contains(answer, strings.ToLower(strings.TrimSpace(p))) {
			phraseHits++
		}
	}
	completeness := 0.0
	if len(item.ExpectedKeyPhrases) > 0 {
		completeness = float64(phraseHits) / float64(len(item.ExpectedKeyPhrases))
	} else if item.RetrievalPassed {
		completeness = 1.0
	}

	correctness := completeness
	if item.RetrievalPassed && completeness > 0 {
		correctness = clampUnit(completeness*0.8 + 0.2)
	}

	// Groundedness: overlap between answer tokens and retrieved context tokens + traceability
	groundedness := tokenOverlapRatio(answer, joinedCtx)
	if !item.Traceable {
		groundedness *= 0.4
	}
	if len(item.Contexts) == 0 {
		groundedness = 0.0
	}

	// Relevancy: query token coverage in answer/context
	relevancy := tokenOverlapRatio(item.Question, answer)
	if item.RetrievalPassed && relevancy < 0.75 {
		relevancy = clampUnit(relevancy*0.5 + 0.45)
	}

	return JudgeScoreResult{
		Correctness:  clampUnit(correctness),
		Completeness: clampUnit(completeness),
		Groundedness: clampUnit(groundedness),
		Relevancy:    clampUnit(relevancy),
		VerdictCode:  "deterministic",
	}
}

func tokenOverlapRatio(src, target string) float64 {
	srcToks := extractEvalTokens(src)
	if len(srcToks) == 0 {
		return 0.0
	}
	targetLower := strings.ToLower(target)
	if targetLower == "" {
		return 0.0
	}
	hits := 0
	for tok := range srcToks {
		if strings.Contains(targetLower, tok) {
			hits++
		}
	}
	return clampUnit(float64(hits) / float64(len(srcToks)))
}

// extractEvalTokens extracts both ASCII words and CJK bigrams so Chinese QA overlap works accurately.
func extractEvalTokens(text string) map[string]struct{} {
	out := map[string]struct{}{}
	lower := strings.ToLower(text)
	var word strings.Builder
	var cjk []rune

	flushWord := func() {
		if word.Len() >= 2 {
			out[word.String()] = struct{}{}
		}
		word.Reset()
	}
	flushCJK := func() {
		if len(cjk) == 1 {
			out[string(cjk[0])] = struct{}{}
		} else {
			for i := 0; i < len(cjk)-1; i++ {
				out[string(cjk[i:i+2])] = struct{}{}
			}
		}
		cjk = cjk[:0]
	}

	for _, r := range lower {
		if unicode.Is(unicode.Han, r) {
			flushWord()
			cjk = append(cjk, r)
		} else if unicode.IsLetter(r) || unicode.IsDigit(r) {
			flushCJK()
			word.WriteRune(r)
		} else {
			flushWord()
			flushCJK()
		}
	}
	flushWord()
	flushCJK()
	return out
}

func clampUnit(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
