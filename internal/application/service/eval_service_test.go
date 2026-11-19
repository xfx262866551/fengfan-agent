package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务92/D4：对比按**问题文本**对齐，不按 case_index。
// 这道测试锁死语义：即使两轮里题目的顺序/索引不同，也能识别「同一题退步了」。
func TestDiffCaseResultsAlignsByQuestionText(t *testing.T) {
	prev := []types.EvalCaseRecord{
		{CaseIndex: 0, Question: "年假几天", Passed: true},
		{CaseIndex: 1, Question: "住宿标准", Passed: false, FailureReason: FailureKindPhraseMiss},
		{CaseIndex: 2, Question: "将被删掉的题", Passed: true},
	}
	cur := []types.EvalCaseRecord{
		// 顺序打乱 + 索引变化，但文本相同
		{CaseIndex: 5, Question: "住宿标准", Passed: true},
		{CaseIndex: 6, Question: "年假几天", Passed: false, FailureReason: FailureKindKBMismatch},
		{CaseIndex: 7, Question: "全新加的题", Passed: false, FailureReason: FailureKindPhraseMiss},
	}
	regressions, fixes, added, removed := diffCaseResults(prev, cur)

	require.Len(t, regressions, 1, "年假几天 由绿转红")
	assert.Equal(t, "年假几天", regressions[0].Question)
	assert.True(t, regressions[0].PreviousPassed)
	assert.False(t, regressions[0].CurrentPassed)
	assert.Equal(t, FailureKindKBMismatch, regressions[0].CurrentReason)

	require.Len(t, fixes, 1, "住宿标准 由红转绿")
	assert.Equal(t, "住宿标准", fixes[0].Question)
	assert.Equal(t, FailureKindPhraseMiss, fixes[0].PreviousReason)

	require.Len(t, added, 1)
	assert.Equal(t, "全新加的题", added[0].Question)
	assert.False(t, added[0].CurrentPassed)

	require.Len(t, removed, 1)
	assert.Equal(t, "将被删掉的题", removed[0].Question)
}

// 改写题目文本 = 旧题消失 + 新题出现，不是「这道题退步」。
// 这是 design.md D4 明确接受的边界。
func TestDiffCaseResultsTreatsRewrittenQuestionAsAddRemove(t *testing.T) {
	prev := []types.EvalCaseRecord{{Question: "年假有几天？", Passed: true}}
	cur := []types.EvalCaseRecord{{Question: "年假到底有几天？", Passed: false}}
	regressions, _, added, removed := diffCaseResults(prev, cur)
	assert.Empty(t, regressions, "文本变了不算回归")
	assert.Len(t, added, 1)
	assert.Len(t, removed, 1)
}

// 两轮完全一致时四类都为空（且不是 nil，前端好渲染）。
func TestDiffCaseResultsNoChange(t *testing.T) {
	rows := []types.EvalCaseRecord{
		{Question: "a", Passed: true},
		{Question: "b", Passed: false, FailureReason: FailureKindPhraseMiss},
	}
	regressions, fixes, added, removed := diffCaseResults(rows, rows)
	assert.Empty(t, regressions)
	assert.Empty(t, fixes)
	assert.Empty(t, added)
	assert.Empty(t, removed)
	assert.NotNil(t, regressions)
	assert.NotNil(t, fixes)
	assert.NotNil(t, added)
	assert.NotNil(t, removed)
}

// 结果要按问题文本稳定排序，避免前端每次看到不同次序。
func TestDiffCaseResultsIsSorted(t *testing.T) {
	prev := []types.EvalCaseRecord{
		{Question: "z", Passed: true},
		{Question: "a", Passed: true},
		{Question: "m", Passed: true},
	}
	cur := []types.EvalCaseRecord{
		{Question: "z", Passed: false},
		{Question: "a", Passed: false},
		{Question: "m", Passed: false},
	}
	regressions, _, _, _ := diffCaseResults(prev, cur)
	require.Len(t, regressions, 3)
	assert.Equal(t, []string{"a", "m", "z"},
		[]string{regressions[0].Question, regressions[1].Question, regressions[2].Question})
}

// R2.3：落库行只带元数据，绝不带答案/引用正文。
func TestToCaseRecordsCarriesNoAnswerText(t *testing.T) {
	timings := []EvalCaseTiming{{
		Result: EvalCaseResult{
			Question:      "年假几天",
			Passed:        true,
			Traceable:     true,
			HitKBIDs:      []string{"kb-1"},
			ExpectedKBIDs: []string{"kb-1"},
		},
		DurationMS: 12,
	}}
	rows := ToCaseRecords(7, timings)
	require.Len(t, rows, 1)
	assert.Equal(t, int64(7), rows[0].RunID)
	assert.Equal(t, "年假几天", rows[0].Question)
	assert.True(t, rows[0].Passed)
	assert.Equal(t, `["kb-1"]`, rows[0].ExpectedKBIDs)
	assert.Equal(t, `["kb-1"]`, rows[0].ActualKBIDs)
	assert.Equal(t, int64(12), rows[0].DurationMS)
	// 结构上就没有答案字段——这里断言 struct 只有约定的这些列。
	assert.Equal(t, "", rows[0].FailureReason)
}

// 负对照失败要落成 should_be_empty（前端/统计靠它区分「编造答案」与「检索缺失」）。
func TestNegativeFailureRecordsShouldBeEmpty(t *testing.T) {
	pipeline := newEvalFixture(t)
	pipeline.RunQuery = func(context.Context, uint64, string) []CitationRef {
		return []CitationRef{{
			ChunkID: "c1", KnowledgeBaseID: "kb-1", KnowledgeBaseTenantID: 100,
			Content: "公司计划火星殖民",
		}}
	}
	report := pipeline.RunEval(context.Background(), 100, []EvalCase{
		{Question: "火星政策", ExpectedKeyPhrases: []string{"火星"}, ExpectNoAnswer: true},
	})
	require.Equal(t, 1, report.Failed)
	assert.Equal(t, FailureKindShouldEmpty, report.Results[0].FailureKind)
}
