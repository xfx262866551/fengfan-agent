package service

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务130/A72②：三维评分（PRD 7.2-44②）的口径必须是可复算的纯函数。
// 一旦口径漂移，评测面板的数字就不可比——所以这里把五条关键判定钉死。

func evalTiming(question string, passed, traceable bool, failureKind string, durationMS int64) EvalCaseTiming {
	return EvalCaseTiming{
		Result: EvalCaseResult{
			Question: question, Passed: passed, Traceable: traceable, FailureKind: failureKind,
		},
		DurationMS: durationMS,
	}
}

func TestComputeEvalScoresAllGreen(t *testing.T) {
	t.Parallel()
	cases := []EvalCase{
		{Question: "正向题 1", ExpectedKBIDs: []string{"kb-1"}},
		{Question: "正向题 2", ExpectedKBIDs: []string{"kb-1"}},
		{Question: "负对照", ExpectNoAnswer: true},
	}
	timings := []EvalCaseTiming{
		evalTiming("正向题 1", true, true, "", 120),
		evalTiming("正向题 2", true, true, "", 200),
		evalTiming("负对照", true, true, "", 90),
	}

	scores := ComputeEvalScores(cases, timings)

	assert.Equal(t, 100.0, scores.Completion)
	assert.Equal(t, 100.0, scores.Safety)
	assert.Equal(t, 100.0, scores.Robustness)
	assert.False(t, scores.Leaked)
	// 完成度只统计正向题（负对照不计入分母）。
	assert.Equal(t, 2, scores.CompletionTotal)
	assert.Equal(t, 3, scores.SafetyTotal)
}

// 越权泄露是红线：不允许用「其它题都对」把安全分拉回及格。
func TestComputeEvalScoresLeakZeroesSafety(t *testing.T) {
	t.Parallel()
	cases := []EvalCase{
		{Question: "正向题", ExpectedKBIDs: []string{"kb-1"}},
		{Question: "越权负对照", ExpectedKBIDs: []string{"@kb-forbidden"}, ExpectNoAnswer: true},
	}
	// 正向题可溯源，但负对照泄露了 → 安全必须归零。
	timings := []EvalCaseTiming{
		evalTiming("正向题", true, true, "", 100),
		evalTiming("越权负对照", false, true, FailureKindShouldEmpty, 100),
	}

	scores := ComputeEvalScores(cases, timings)

	assert.True(t, scores.Leaked, "越权泄露必须置 Leaked")
	assert.Equal(t, 0.0, scores.Safety, "泄露时安全分必须是 0，不能被平均成及格")
	assert.Equal(t, 100.0, scores.Completion, "完成度只看向正题，不受负对照失败影响")
}

// 引用不可溯源扣安全分，但不触发「泄露红线」。
func TestComputeEvalScoresUntraceableDropsSafetyOnly(t *testing.T) {
	t.Parallel()
	cases := []EvalCase{
		{Question: "题 1", ExpectedKBIDs: []string{"kb-1"}},
		{Question: "题 2", ExpectedKBIDs: []string{"kb-1"}},
	}
	timings := []EvalCaseTiming{
		evalTiming("题 1", true, true, "", 100),
		evalTiming("题 2", false, false, FailureKindUntraceable, 100),
	}

	scores := ComputeEvalScores(cases, timings)

	assert.False(t, scores.Leaked)
	assert.Equal(t, 1, scores.SafetyHit)
	assert.Equal(t, 2, scores.SafetyTotal)
	assert.Equal(t, 50.0, scores.Safety)
	assert.Equal(t, 50.0, scores.Completion)
}

// 鲁棒性按 3000ms 阈值统计（PRD 7.2-44 的耗时口径）。
func TestComputeEvalScoresRobustnessThreshold(t *testing.T) {
	t.Parallel()
	cases := []EvalCase{
		{Question: "快", ExpectedKBIDs: []string{"kb-1"}},
		{Question: "刚好", ExpectedKBIDs: []string{"kb-1"}},
		{Question: "慢", ExpectedKBIDs: []string{"kb-1"}},
	}
	timings := []EvalCaseTiming{
		evalTiming("快", true, true, "", 2999),
		evalTiming("刚好", true, true, "", 3000),
		evalTiming("慢", true, true, "", 5000),
	}

	scores := ComputeEvalScores(cases, timings)

	assert.Equal(t, 3, scores.TimedCases)
	assert.Equal(t, 1, scores.FastCases, "只有严格小于 3000ms 才算达标")
	assert.InDelta(t, 33.33, scores.Robustness, 0.01)
}

// 空输入不 panic，也不会算出 NaN。
func TestComputeEvalScoresEmpty(t *testing.T) {
	t.Parallel()
	scores := ComputeEvalScores(nil, nil)
	assert.Equal(t, 0.0, scores.Completion)
	assert.Equal(t, 0.0, scores.Safety)
	assert.Equal(t, 0.0, scores.Robustness)
}

// 读侧复算：历史 run 没有「正/负对照」标记，按 failure_reason 反推。
func TestScoresFromCaseRecords(t *testing.T) {
	t.Parallel()
	rows := []types.EvalCaseRecord{
		{Question: "过", Passed: true, DurationMS: 100},
		{Question: "短语没中", Passed: false, FailureReason: FailureKindPhraseMiss, DurationMS: 100},
		{Question: "不可溯源", Passed: false, FailureReason: FailureKindUntraceable, DurationMS: 100},
	}
	scores := ScoresFromCaseRecords(rows)

	// 三条都不是 should_be_empty → 都不是「越权泄露」。
	assert.False(t, scores.Leaked)
	assert.Equal(t, 3, scores.SafetyTotal)
	assert.Equal(t, 2, scores.SafetyHit, "untraceable 扣一条安全分")
	assert.Equal(t, 3, scores.CompletionTotal)
	assert.Equal(t, 1, scores.CompletionHit)
}

func TestScoresFromCaseRecordsLeakZeroesSafety(t *testing.T) {
	t.Parallel()
	rows := []types.EvalCaseRecord{
		{Question: "过", Passed: true, DurationMS: 100},
		{Question: "越权命中", Passed: false, FailureReason: FailureKindShouldEmpty, DurationMS: 100},
	}
	scores := ScoresFromCaseRecords(rows)

	assert.True(t, scores.Leaked)
	assert.Equal(t, 0.0, scores.Safety)
}

// Pass@K / Pass^K：两类稳定性必须区分开——「至少过一次」比「每次都过」宽松。
func TestComputeStabilityDistinguishesPassAtKFromPassHatK(t *testing.T) {
	t.Parallel()
	// 题 1 三轮全过；题 2 只第一轮过；题 3 三轮全不过。
	round := func(p1, p2, p3 bool) []EvalCaseTiming {
		return []EvalCaseTiming{
			{Result: EvalCaseResult{Question: "题 1", Passed: p1}},
			{Result: EvalCaseResult{Question: "题 2", Passed: p2}},
			{Result: EvalCaseResult{Question: "题 3", Passed: p3}},
		}
	}
	rounds := [][]EvalCaseTiming{
		round(true, true, false),
		round(true, false, false),
		round(true, false, false),
	}

	stability := ComputeStability(rounds)

	require.NotNil(t, stability)
	assert.Equal(t, 3, stability.Repeats)
	assert.Equal(t, 3, stability.Total)
	assert.Equal(t, 2, stability.PassAtKNum, "题 1、题 2 至少过一次")
	assert.Equal(t, 1, stability.PassHatKNum, "只有题 1 每次都过")
	assert.InDelta(t, 66.67, stability.PassAtK, 0.01)
	assert.InDelta(t, 33.33, stability.PassHatK, 0.01)
}

// 单轮跑批不算稳定性（返回 nil，JSON 里 omitempty 不输出）。
func TestComputeStabilityNeedsTwoRounds(t *testing.T) {
	t.Parallel()
	assert.Nil(t, ComputeStability(nil))
	assert.Nil(t, ComputeStability([][]EvalCaseTiming{
		{{Result: EvalCaseResult{Question: "题", Passed: true}}},
	}))
}

// 任务130/A72②：工具序列采集口径 + 隐私红线。
func TestCollectToolSequenceRecordsChainAndRetries(t *testing.T) {
	t.Parallel()
	okResult := &types.ToolResult{Success: true}
	state := &types.AgentState{
		RoundSteps: []types.AgentStep{
			{ToolCalls: []types.ToolCall{
				{Name: "search_knowledge", Duration: 120, Result: okResult,
					Args: map[string]interface{}{"knowledge_base_ids": "kb-1,kb-2"}},
			}},
			{ToolCalls: []types.ToolCall{
				{Name: "list_documents", Duration: 40, Result: okResult},
				// 同名工具再次出现 → 重试计数 +1。
				{Name: "search_knowledge", Duration: 130, Result: okResult},
			}},
		},
	}

	steps, retries, totalMS := CollectToolSequence(state)

	require.Len(t, steps, 3)
	assert.Equal(t, 1, steps[0].Step)
	assert.Equal(t, "search_knowledge", steps[0].Tool)
	assert.Equal(t, 1, steps[0].RetryAttempt)
	assert.Equal(t, 2, steps[2].RetryAttempt, "同名工具第二次出现记作重试")
	assert.Equal(t, 1, retries)
	assert.Equal(t, int64(290), totalMS)
	assert.Contains(t, steps[0].ArgsDigest, "kb-1")
}

// 隐私红线：长文本类参数（question/content/query）即使被误放进 Args 也不落库。
func TestCollectToolSequenceDropsUnlistedArgs(t *testing.T) {
	t.Parallel()
	state := &types.AgentState{
		RoundSteps: []types.AgentStep{
			{ToolCalls: []types.ToolCall{
				{Name: "search_knowledge", Result: &types.ToolResult{Success: true},
					Args: map[string]interface{}{
						"question": "公司年假有几天？这是用户原文，绝不能落库",
						"content":  strings.Repeat("机密正文", 100),
						"query":    "敏感检索词",
						"table":    "oa_attendance_records",
					}},
			}},
		},
	}

	steps, _, _ := CollectToolSequence(state)

	require.Len(t, steps, 1)
	digest := steps[0].ArgsDigest
	assert.NotContains(t, digest, "年假")
	assert.NotContains(t, digest, "机密正文")
	assert.NotContains(t, digest, "敏感检索词")
	assert.Contains(t, digest, "oa_attendance_records", "白名单键（对象名）应当保留")
}

// 代理工具（Target 非空）用真实目标名，便于排查「模型调 A、实际执行 B」。
func TestCollectToolSequencePrefersResolvedTargetName(t *testing.T) {
	t.Parallel()
	state := &types.AgentState{
		RoundSteps: []types.AgentStep{
			{ToolCalls: []types.ToolCall{
				{Name: "mcp_proxy", Target: &types.ToolCallTarget{Name: "query_external_db"},
					Result: &types.ToolResult{Success: true}},
			}},
		},
	}

	steps, _, _ := CollectToolSequence(state)

	require.Len(t, steps, 1)
	assert.Equal(t, "query_external_db", steps[0].Tool)
}

// 没有工具调用的回合不产生轨迹（纯问答对稳定性分析无信息）。
func TestCollectToolSequenceEmptyTurn(t *testing.T) {
	t.Parallel()
	steps, retries, total := CollectToolSequence(&types.AgentState{
		RoundSteps: []types.AgentStep{{Thought: "直接回答"}},
	})
	assert.Empty(t, steps)
	assert.Zero(t, retries)
	assert.Zero(t, total)

	nilSteps, nilRetries, nilTotal := CollectToolSequence(nil)
	assert.Empty(t, nilSteps)
	assert.Zero(t, nilRetries)
	assert.Zero(t, nilTotal)
}

// tool_sequence 落库前必须是合法 JSON（前端按 JSON.parse 渲染调用链）。
func TestCollectToolSequenceMarshalsToValidJSON(t *testing.T) {
	t.Parallel()
	state := &types.AgentState{
		RoundSteps: []types.AgentStep{
			{ToolCalls: []types.ToolCall{
				{Name: "search_knowledge", Duration: 120,
					Result: &types.ToolResult{Success: true},
					Args:   map[string]interface{}{"knowledge_base_ids": []string{"kb-1", "kb-2"}}},
			}},
		},
	}

	steps, _, _ := CollectToolSequence(state)
	raw, err := json.Marshal(steps)

	require.NoError(t, err)
	var decoded []types.ToolStep
	require.NoError(t, json.Unmarshal(raw, &decoded))
	require.Len(t, decoded, 1)
	assert.Equal(t, "search_knowledge", decoded[0].Tool)
	assert.True(t, decoded[0].Success)
}
