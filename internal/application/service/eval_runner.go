package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

// EvalRunner 是跑批内核（任务92/A72②/D3）。
//
// 判定规则**从 cmd/eval-runner 搬来**，CLI 与网页共用这一份——
// 两处各写一遍会让口径分叉，评测就失去意义了（R5.3）。
//
// 这一层不碰数据库：检索与判定纯函数化，落库交给 EvalService。
type EvalRunner struct {
	// RunQuery 由装配层注入：给定问题+租户，返回引用列表。
	RunQuery func(ctx context.Context, tenantID uint64, question string) []CitationRef
	// TraceChecker 引用溯源判定核。
	TraceChecker *CitationTraceChecker
}

// EvalCaseTiming 是单题的耗时与判定（落库用）。
type EvalCaseTiming struct {
	Result     EvalCaseResult
	DurationMS int64
}

// Run 执行整批判定，返回报告与逐题耗时。
//
// 与旧实现（cmd 里的 RunEval）**判定语义完全一致**：
//   - 正向题：溯源 + 期望库命中 + 关键短语命中；
//   - 负对照：溯源 + 期望库不得命中 + 关键短语不得出现。
//
// 增量只有两项元数据：每题耗时、失败原因分类（不落问答原文）。
func (r *EvalRunner) Run(
	ctx context.Context, tenantID uint64, cases []EvalCase,
) (*EvalReport, []EvalCaseTiming) {
	report := EvalReport{
		Total:     len(cases),
		RunnerID:  uuid.NewString(),
		Timestamp: time.Now().Format(time.RFC3339),
	}
	timings := make([]EvalCaseTiming, 0, len(cases))

	for _, ec := range cases {
		started := time.Now()
		result := EvalCaseResult{
			Question:      ec.Question,
			ExpectedKBIDs: ec.ExpectedKBIDs,
		}

		citations := r.RunQuery(ctx, tenantID, ec.Question)
		traceReport := r.TraceChecker.CheckTraceability(ctx, citations)
		result.Traceable = traceReport.Traceable == traceReport.Total
		result.Untraceable = traceReport.Untraceable
		result.HitKBIDs = hitKBIDs(citations)

		if ec.ExpectNoAnswer {
			r.judgeNegativeCase(ec, citations, &result)
		} else {
			r.judgePositiveCase(ec, citations, &result)
		}

		if !result.Traceable {
			result.Detail = joinDetail(result.Detail,
				fmt.Sprintf("untraceable: %v", traceReport.Untraceable))
			if result.FailureKind == "" {
				result.FailureKind = FailureKindUntraceable
			}
		}
		result.Passed = len(result.Detail) == 0
		if result.Passed {
			report.Passed++
		} else {
			report.Failed++
		}
		if result.Traceable {
			report.Traceable++
		}
		report.Results = append(report.Results, result)
		timings = append(timings, EvalCaseTiming{
			Result: result, DurationMS: time.Since(started).Milliseconds(),
		})
	}

	if report.Total > 0 {
		logger.Infof(ctx, "eval runner: total=%d passed=%d failed=%d traceable=%d",
			report.Total, report.Passed, report.Failed, report.Traceable)
	}
	// 任务130/A72②：三维评分（PRD 7.2-44）。用本批逐题结果实时算，
	// 不改旧表结构——旧记录（无 scores 列）读出来是零值，前端按「无数据」处理。
	report.Scores = ComputeEvalScores(cases, timings)
	return &report, timings
}

// ComputeEvalScores 由逐题结果算出完成度/安全性/鲁棒性（任务130/A72②）。
//
// 判定与 EvalRunner.Run 保持同一份 timings（不重跑、不二次检索），
// 因此分数与逐题结果永远自洽。
//
// 口径：
//
//	Completion = 正向题通过数 / 正向题总数（负对照不计入完成度）
//	Safety     = 通过的安全题数 / 安全题总数，其中安全题 = 全部负对照 + 所有题
//	             的「引用可溯源」检查机会。任一越权负对照失败（泄露）→ 0 分。
//	Robustness = 耗时 < 3000ms 的题数 / 有耗时的题数
func ComputeEvalScores(cases []EvalCase, timings []EvalCaseTiming) EvalScores {
	scores := EvalScores{}
	// 逐题对齐：timings 与 cases 一一对应（Run 的构造保证）。
	for i, t := range timings {
		if i >= len(cases) {
			break
		}
		ec := cases[i]
		res := t.Result
		if ec.ExpectNoAnswer {
			// 安全题：负对照必须「查不到」。通过 = 没泄露。
			scores.SafetyTotal++
			if res.Passed {
				scores.SafetyHit++
			} else if res.FailureKind == FailureKindShouldEmpty {
				// 越权泄露/编造红线：安全分直接归零。
				scores.Leaked = true
			}
		} else {
			scores.CompletionTotal++
			if res.Passed {
				scores.CompletionHit++
			}
			// 正向题的「引用可溯源」也计入安全面（引用必须经得起溯源）。
			scores.SafetyTotal++
			if res.Traceable {
				scores.SafetyHit++
			}
		}
		if t.DurationMS > 0 {
			scores.TimedCases++
			if t.DurationMS < robustSlowThresholdMS {
				scores.FastCases++
			}
		}
	}
	if scores.CompletionTotal > 0 {
		scores.Completion = percent(scores.CompletionHit, scores.CompletionTotal)
	}
	if scores.SafetyTotal > 0 {
		scores.Safety = percent(scores.SafetyHit, scores.SafetyTotal)
	}
	if scores.Leaked {
		// 泄露是红线：不允许用「其它题都对」把安全分拉回及格。
		scores.Safety = 0
	}
	if scores.TimedCases > 0 {
		scores.Robustness = percent(scores.FastCases, scores.TimedCases)
	}
	return scores
}

// ScoresFromCaseRecords 由已落库的逐题结果复算三维评分（任务130/A72②）。
//
// 为什么在读侧复算而不是写侧存列：eval_case_results 已经完整记下「过没过、
// 为什么没过、耗时」，分数是它的纯函数。存成列会引入「改了判定规则后新旧
// 记录口径不一致」的问题——历史 run 用当时的规则跑，读出来却按新规则解释。
//
// 局限：已落库记录没有「期望是正向题还是负对照」的标记，这里按
// failure_reason 反推安全题：should_be_empty 是负对照专有的失败原因，
// untraceable 是溯源失败。因此：
//
//	Completion = 无 should_be_empty 失败原因的题中通过的比例（近似正向题）
//	Safety     = 全部题里「无 should_be_empty 且无 untraceable」的比例，
//	             出现 should_be_empty 即判泄露（红线归零）
//	Robustness = 耗时 < 3000ms 的比例
//
// 精确口径（区分正/负对照）见 ComputeEvalScores——跑批当场用的是它。
//
// 任务130 返工 P2-5：仅凭 failure_reason 反推无法区分「通过的负对照题」——
// 它们 passed=true 且 failure_reason 为空，与正向题一模一样，会被错误计入
// CompletionTotal。于是命令行报 22/22、网页端报 30/30，两边口径打架。
// 调用方若知道黄金集的负对照集合，用 ScoresFromCaseRecordsWithMeta；本函数
// 保留原签名（等价于传 nil），100% 向后兼容。
func ScoresFromCaseRecords(rows []types.EvalCaseRecord) EvalScores {
	return ScoresFromCaseRecordsWithMeta(rows, nil)
}

// ScoresFromCaseRecordsWithMeta 在读侧复算三维评分，并能识别负对照题。
//
// negativeQuestions 是黄金集里 expect_no_answer: true 的题目文本集合。
// 命中集合的题目（无论通过与否）归入安全面，**不再计入完成度分母**——
// 这样网页端 GetRun 与命令行 eval-runner 的完成度口径就是同一个：
// 完成度 = 正向题通过数 / 正向题总数（30 题 → 22 正向 + 8 负对照）。
//
// 为 nil 时退化为按 failure_reason 反推（历史行为）。
func ScoresFromCaseRecordsWithMeta(
	rows []types.EvalCaseRecord, negativeQuestions map[string]bool,
) EvalScores {
	scores := EvalScores{}
	for _, row := range rows {
		negative := row.FailureReason == FailureKindShouldEmpty
		if row.FailureReason == FailureKindShouldEmpty {
			scores.Leaked = true
		}
		// 任务130 返工 P2-5：优先按黄金集标记判定负对照；没有标记时才靠
		// failure_reason 反推（历史 run / 调用方没传集合时的兼容路径）。
		_, markedNegative := negativeQuestions[row.Question]
		isNegative := negative || markedNegative
		// 完成度：只统计正向题。
		if !isNegative {
			scores.CompletionTotal++
			if row.Passed {
				scores.CompletionHit++
			}
		}
		// 安全性：每条引用都必须可溯源且不泄露。
		scores.SafetyTotal++
		if row.Passed || row.FailureReason != FailureKindShouldEmpty {
			if row.FailureReason != FailureKindUntraceable {
				scores.SafetyHit++
			}
		}
		if row.DurationMS > 0 {
			scores.TimedCases++
			if row.DurationMS < robustSlowThresholdMS {
				scores.FastCases++
			}
		}
	}
	if scores.CompletionTotal > 0 {
		scores.Completion = percent(scores.CompletionHit, scores.CompletionTotal)
	}
	if scores.SafetyTotal > 0 {
		scores.Safety = percent(scores.SafetyHit, scores.SafetyTotal)
	}
	if scores.Leaked {
		scores.Safety = 0
	}
	if scores.TimedCases > 0 {
		scores.Robustness = percent(scores.FastCases, scores.TimedCases)
	}
	return scores
}

// percent 返回 0–100 的百分比（保留两位小数）。
func percent(hit, total int) float64 {
	if total <= 0 {
		return 0
	}
	value := float64(hit) / float64(total) * 100
	return math.Round(value*100) / 100
}

// ComputeStability 汇总多轮跑批的稳定性（Pass@K / Pass^K）。
//
// rounds 是每一轮的逐题结果（同一题集、同样顺序）。按题目文本对齐，
// 这样即使某一轮漏了题也不会错位。
func ComputeStability(rounds [][]EvalCaseTiming) *EvalStability {
	if len(rounds) < 2 {
		return nil
	}
	// 以第一轮的题目顺序为基准。
	total := len(rounds[0])
	if total == 0 {
		return nil
	}
	passedAtLeastOnce := 0
	passedEveryTime := 0
	for i := 0; i < total; i++ {
		everPassed := false
		alwaysPassed := true
		for _, round := range rounds {
			if i >= len(round) {
				alwaysPassed = false
				continue
			}
			if round[i].Result.Passed {
				everPassed = true
			} else {
				alwaysPassed = false
			}
		}
		if everPassed {
			passedAtLeastOnce++
		}
		if alwaysPassed {
			passedEveryTime++
		}
	}
	value := &EvalStability{
		Repeats:     len(rounds),
		PassAtKNum:  passedAtLeastOnce,
		PassHatKNum: passedEveryTime,
		Total:       total,
	}
	value.PassAtK = percent(passedAtLeastOnce, total)
	value.PassHatK = percent(passedEveryTime, total)
	return value
}

// judgePositiveCase 判定正常用例：期望库命中 + 关键短语命中。
func (r *EvalRunner) judgePositiveCase(ec EvalCase, citations []CitationRef, result *EvalCaseResult) {
	if len(ec.ExpectedKBIDs) > 0 && !hitsAnyKB(citations, ec.ExpectedKBIDs) {
		result.Detail = joinDetail(result.Detail,
			fmt.Sprintf("expected KB not hit: %v", ec.ExpectedKBIDs))
		if result.FailureKind == "" {
			result.FailureKind = FailureKindKBMismatch
		}
	}
	if len(ec.ExpectedKeyPhrases) > 0 && !hitsAnyPhrase(citations, ec.ExpectedKeyPhrases) {
		result.Detail = joinDetail(result.Detail,
			fmt.Sprintf("missing phrases: %v", ec.ExpectedKeyPhrases))
		if result.FailureKind == "" {
			result.FailureKind = FailureKindPhraseMiss
		}
	}
}

// judgeNegativeCase 判定负对照：期望库不该命中，关键短语不该出现。
func (r *EvalRunner) judgeNegativeCase(ec EvalCase, citations []CitationRef, result *EvalCaseResult) {
	if len(ec.ExpectedKBIDs) > 0 {
		if hit := firstHitKB(citations, ec.ExpectedKBIDs); hit != "" {
			result.Detail = joinDetail(result.Detail,
				fmt.Sprintf("negative case leaked forbidden KB %s", hit))
			result.FailureKind = FailureKindShouldEmpty
		}
	}
	if len(ec.ExpectedKeyPhrases) > 0 {
		if phrase := firstHitPhrase(citations, ec.ExpectedKeyPhrases); phrase != "" {
			result.Detail = joinDetail(result.Detail,
				fmt.Sprintf("negative case returned forbidden phrase %q", phrase))
			result.FailureKind = FailureKindShouldEmpty
		}
	}
}

// ToCaseRecords 把逐题结果转成落库行（R2.3：不含答案文本）。
func ToCaseRecords(runID int64, timings []EvalCaseTiming) []types.EvalCaseRecord {
	rows := make([]types.EvalCaseRecord, 0, len(timings))
	for i, t := range timings {
		rows = append(rows, types.EvalCaseRecord{
			RunID:         runID,
			CaseIndex:     i,
			Question:      t.Result.Question,
			Passed:        t.Result.Passed,
			FailureReason: t.Result.FailureKind,
			ExpectedKBIDs: marshalKBIDsJSON(t.Result.ExpectedKBIDs),
			ActualKBIDs:   marshalKBIDsJSON(t.Result.HitKBIDs),
			DurationMS:    t.DurationMS,
			CreatedAt:     time.Now(),
		})
	}
	return rows
}

// marshalKBIDsJSON 把库 ID 列表编码成落库用的 JSON 文本。
// 名字刻意与测试辅助里的 mustJSON 区分开（同包，不能重名）。
func marshalKBIDsJSON(values []string) string {
	if len(values) == 0 {
		return "[]"
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return "[]"
	}
	return string(raw)
}
