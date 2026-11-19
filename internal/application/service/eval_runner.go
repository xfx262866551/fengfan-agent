package service

import (
	"context"
	"encoding/json"
	"fmt"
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
	return &report, timings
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
