package agent

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	agenttools "github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Ledger unit tests（任务87/A45 验收③④⑤⑦）
// ---------------------------------------------------------------------------

func TestToolRetryLedgerHardCapAllowsExactlyOneCorrection(t *testing.T) {
	ledger := newToolRetryLedger()
	args := map[string]any{"sql": "SELECT * FORM orders"}

	attempt, refusal := ledger.Reserve("query_external_db", args)
	require.Equal(t, 1, attempt)
	require.Empty(t, refusal)
	require.Empty(t, ledger.Complete("query_external_db", args, `SQL 语法错误 near "FORM"`))

	attempt, refusal = ledger.Reserve("query_external_db", args)
	require.Equal(t, 2, attempt, "one correction must be allowed")
	require.Empty(t, refusal)

	const secondError = "表 `orders` 不存在"
	guidance := ledger.Complete("query_external_db", args, secondError)
	require.Contains(t, guidance, `SQL 语法错误 near "FORM"`,
		"the second failure itself must carry the first error (spec §2.4)")
	require.Contains(t, guidance, secondError)
	require.Contains(t, guidance, "已尝试修正一次仍失败")

	attempt, refusal = ledger.Reserve("query_external_db", args)
	require.Equal(t, 3, attempt)
	require.NotEmpty(t, refusal, "the third identical execution must be refused")
	require.Contains(t, refusal, `SQL 语法错误 near "FORM"`, "refusal must list the first error")
	require.Contains(t, refusal, secondError, "refusal must list the corrected error")
	require.Contains(t, refusal, "已尝试修正一次仍失败")
	require.Equal(t, 2, ledger.Executions("query_external_db", args),
		"the counter is hard-capped in code, not model-decided")
}

func TestToolRetryLedgerRefusesPermissionFailureImmediately(t *testing.T) {
	ledger := newToolRetryLedger()
	args := map[string]any{"kb_id": "kb-1"}
	ledger.Reserve("kb_write", args)
	require.Contains(t, ledger.Complete("kb_write", args, "403 forbidden: 权限不足，无法写入该知识库"),
		"权限类", "the first permission failure must explain that retry cannot succeed")

	_, refusal := ledger.Reserve("kb_write", args)
	require.NotEmpty(t, refusal, "permission failures must not be retried")
	require.Contains(t, refusal, "权限类")
	require.Equal(t, 1, ledger.Executions("kb_write", args))
}

func TestToolRetryLedgerRefusesUnknownToolImmediately(t *testing.T) {
	ledger := newToolRetryLedger()
	args := map[string]any{"query": "x"}
	ledger.Reserve("ghost_tool", args)
	require.Contains(t, ledger.Complete("ghost_tool", args, "tool not found: ghost_tool"),
		"不存在", "the first unknown-tool failure must explain that retry cannot succeed")

	_, refusal := ledger.Reserve("ghost_tool", args)
	require.NotEmpty(t, refusal, "unknown tools must not be retried")
	require.Contains(t, refusal, "不存在或不可用")
	require.Equal(t, 1, ledger.Executions("ghost_tool", args))
}

func TestToolRetryLedgerSuccessfulCorrectionClearsBothSignatures(t *testing.T) {
	ledger := newToolRetryLedger()
	bad := map[string]any{"sql": "SELECT * FORM orders"}
	good := map[string]any{"sql": "SELECT * FROM orders"}

	_, refusal := ledger.Reserve("query_external_db", bad)
	require.Empty(t, refusal)
	ledger.Complete("query_external_db", bad, `SQL 语法错误 near "FORM"`)

	// A corrected payload is a different call point with its own budget.
	attempt, refusal := ledger.Reserve("query_external_db", good)
	require.Equal(t, 1, attempt)
	require.Empty(t, refusal)
	ledger.Complete("query_external_db", good, "")

	require.Zero(t, ledger.Executions("query_external_db", bad))
	require.Zero(t, ledger.Executions("query_external_db", good))
}

func TestToolRetryLedgerConcurrentReserveNeverExceedsCap(t *testing.T) {
	ledger := newToolRetryLedger()
	args := map[string]any{"q": "parallel"}
	var wg sync.WaitGroup
	var mu sync.Mutex
	allowed := 0
	attempts := map[int]bool{}
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			attempt, refusal := ledger.Reserve("search", args)
			if refusal == "" {
				mu.Lock()
				allowed++
				attempts[attempt] = true
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	require.Equal(t, maxToolExecutionsPerSignature, allowed,
		"parallel identical calls must not overshoot the hard cap")
	require.True(t, attempts[1] && attempts[2])
	require.Equal(t, maxToolExecutionsPerSignature, ledger.Executions("search", args))
}

func TestToolRetrySignatureNormalizesArgumentOrder(t *testing.T) {
	first := `{"a":1,"b":2}`
	second := `{"b":2,"a":1}`
	var a, b map[string]any
	require.NoError(t, json.Unmarshal([]byte(first), &a))
	require.NoError(t, json.Unmarshal([]byte(second), &b))
	require.Equal(t, toolRetrySignature("t", a), toolRetrySignature("t", b),
		"key order must not create a fresh retry budget")
}

// ---------------------------------------------------------------------------
// Engine integration（验收①②④⑤⑥）
// ---------------------------------------------------------------------------

type scriptedQueryTool struct {
	agenttools.BaseTool
	mu     sync.Mutex
	calls  int
	errors []string
}

func (t *scriptedQueryTool) Execute(_ context.Context, _ json.RawMessage) (*types.ToolResult, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.calls++
	errText := ""
	if len(t.errors) > 0 {
		idx := t.calls - 1
		if idx >= len(t.errors) {
			idx = len(t.errors) - 1
		}
		errText = t.errors[idx]
	}
	return &types.ToolResult{Success: errText == "", Error: errText}, nil
}

func (t *scriptedQueryTool) callCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.calls
}

type argsAwareTool struct {
	agenttools.BaseTool
	mu    sync.Mutex
	calls []map[string]any
}

func (t *argsAwareTool) Execute(_ context.Context, raw json.RawMessage) (*types.ToolResult, error) {
	var args map[string]any
	_ = json.Unmarshal(raw, &args)
	t.mu.Lock()
	t.calls = append(t.calls, args)
	t.mu.Unlock()
	if args["mode"] == "good" {
		return &types.ToolResult{Success: true, Output: "42"}, nil
	}
	return &types.ToolResult{Success: false, Error: "column not found: user_id"}, nil
}

func (t *argsAwareTool) callCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.calls)
}

func toolCallResponse(toolName, id, args string) mockResponse {
	return mockResponse{chunks: []types.StreamResponse{{
		ResponseType: types.ResponseTypeAnswer,
		ToolCalls: []types.LLMToolCall{{
			ID:   id,
			Type: "function",
			Function: types.FunctionCall{
				Name:      toolName,
				Arguments: args,
			},
		}},
		Done:         true,
		FinishReason: "tool_calls",
	}}}
}

func finalAnswer(content string) mockResponse {
	return mockResponse{chunks: []types.StreamResponse{{
		ResponseType: types.ResponseTypeAnswer,
		Content:      content,
		Done:         true,
		FinishReason: "stop",
	}}}
}

// toolMessages concatenates tool-role messages of one LLM call so a test can
// assert what the model was told.
func toolMessages(messages []chat.Message) string {
	var b strings.Builder
	for _, message := range messages {
		if message.Role == "tool" {
			b.WriteString(message.Content)
			b.WriteString("\n")
		}
	}
	return b.String()
}

func TestToolRetryEngineCorrectsOnceAndSucceeds(t *testing.T) {
	model := &mockChat{responses: []mockResponse{
		toolCallResponse("query_external_db", "call-1", `{"mode":"bad"}`),
		toolCallResponse("query_external_db", "call-2", `{"mode":"good"}`),
		finalAnswer("答案：42"),
	}}
	engine := newTestEngine(t, model)
	tool := &argsAwareTool{BaseTool: agenttools.NewBaseTool(
		"query_external_db", "test query tool", json.RawMessage(`{"type":"object"}`),
	)}
	engine.toolRegistry = agenttools.NewToolRegistry()
	engine.toolRegistry.RegisterTool(tool)

	state, err := engine.executeLoop(context.Background(), &types.AgentState{}, "query",
		emptyMessages(), emptyTools(), "session", "message")

	require.NoError(t, err)
	require.True(t, state.IsComplete)
	require.Equal(t, 2, tool.callCount(), "original + one correction")
	require.Equal(t, "good", tool.calls[1]["mode"], "second attempt used the corrected arguments")
	require.Contains(t, toolMessages(model.calls[1]), "column not found: user_id",
		"the model must see the first error before correcting")
}

func TestToolRetryEngineRefusesThirdIdenticalCallAndExplainsBothFailures(t *testing.T) {
	model := &mockChat{responses: []mockResponse{
		toolCallResponse("query_external_db", "call-1", `{"sql":"SELECT * FORM orders"}`),
		toolCallResponse("query_external_db", "call-2", `{"sql":"SELECT * FORM orders"}`),
		toolCallResponse("query_external_db", "call-3", `{"sql":"SELECT * FORM orders"}`),
		finalAnswer("无法完成查询"),
	}}
	engine := newTestEngine(t, model)
	tool := &scriptedQueryTool{
		BaseTool: agenttools.NewBaseTool(
			"query_external_db", "test query tool", json.RawMessage(`{"type":"object"}`),
		),
		errors: []string{`SQL 语法错误 near "FORM"`, "表 `orders` 不存在"},
	}
	engine.toolRegistry = agenttools.NewToolRegistry()
	engine.toolRegistry.RegisterTool(tool)

	state, err := engine.executeLoop(context.Background(), &types.AgentState{}, "query",
		emptyMessages(), emptyTools(), "session", "message")

	require.NoError(t, err)
	require.True(t, state.IsComplete)
	require.Equal(t, maxToolExecutionsPerSignature, tool.callCount(),
		"the hard cap must block the third identical execution")

	require.Len(t, model.calls, 2)
	require.Len(t, state.RoundSteps, 2)
	require.Contains(t, state.RoundSteps[1].ToolCalls[0].Result.Error, "已尝试修正一次仍失败")
	require.Contains(t, state.FinalAnswer, `SQL 语法错误 near "FORM"`)
	require.Contains(t, state.FinalAnswer, "表 `orders` 不存在")
}

func TestToolRetryEngineNeverRetriesPermissionFailure(t *testing.T) {
	model := &mockChat{responses: []mockResponse{
		toolCallResponse("kb_write", "call-1", `{"kb_id":"kb-1"}`),
		toolCallResponse("kb_write", "call-2", `{"kb_id":"kb-1"}`),
		finalAnswer("没有写入权限"),
	}}
	engine := newTestEngine(t, model)
	tool := &scriptedQueryTool{
		BaseTool: agenttools.NewBaseTool("kb_write", "test write tool", json.RawMessage(`{"type":"object"}`)),
		errors:   []string{"403 forbidden: 权限不足，无法写入该知识库"},
	}
	engine.toolRegistry = agenttools.NewToolRegistry()
	engine.toolRegistry.RegisterTool(tool)

	_, err := engine.executeLoop(context.Background(), &types.AgentState{}, "write",
		emptyMessages(), emptyTools(), "session", "message")

	require.NoError(t, err)
	require.Equal(t, 1, tool.callCount(), "permission failures are not retried")
	require.Contains(t, toolMessages(model.calls[1]), "权限类",
		"the first failure must tell the model that retry cannot succeed")
	require.Contains(t, toolMessages(model.calls[2]), "权限类")
}

func TestToolRetryEngineNeverRetriesUnknownTool(t *testing.T) {
	model := &mockChat{responses: []mockResponse{
		toolCallResponse("ghost_tool", "call-1", `{"query":"x"}`),
		toolCallResponse("ghost_tool", "call-2", `{"query":"x"}`),
		finalAnswer("该工具不可用"),
	}}
	engine := newTestEngine(t, model)
	engine.toolRegistry = agenttools.NewToolRegistry()

	_, err := engine.executeLoop(context.Background(), &types.AgentState{}, "query",
		emptyMessages(), emptyTools(), "session", "message")

	require.NoError(t, err)
	firstFailure := toolMessages(model.calls[1])
	require.Contains(t, firstFailure, "tool not found: ghost_tool")
	require.Contains(t, firstFailure, "不存在或不可用",
		"the first failure must tell the model not to retry an unknown tool")
	forRound := toolMessages(model.calls[2])
	require.Contains(t, forRound, "tool not found: ghost_tool")
	require.Contains(t, forRound, "不存在或不可用")
}

func TestToolRetryEngineAuditsEveryAttempt(t *testing.T) {
	model := &mockChat{responses: []mockResponse{
		toolCallResponse("query_external_db", "call-1", `{"sql":"bad"}`),
		toolCallResponse("query_external_db", "call-2", `{"sql":"bad"}`),
		toolCallResponse("query_external_db", "call-3", `{"sql":"bad"}`),
		finalAnswer("failed"),
	}}
	engine := newTestEngine(t, model)
	tool := &scriptedQueryTool{
		BaseTool: agenttools.NewBaseTool("query_external_db", "test query tool", json.RawMessage(`{"type":"object"}`)),
		errors:   []string{"first failure", "second failure"},
	}
	engine.toolRegistry = agenttools.NewToolRegistry()
	engine.toolRegistry.RegisterTool(tool)

	type auditEvent struct {
		attempt int
		refused bool
		success bool
		errText string
	}
	var mu sync.Mutex
	var events []auditEvent
	engine.toolRegistry.SetToolRetryObserver(
		func(_ context.Context, _ string, attempt int, refused, success bool, errText string) {
			mu.Lock()
			defer mu.Unlock()
			events = append(events, auditEvent{attempt, refused, success, errText})
		})

	_, err := engine.executeLoop(context.Background(), &types.AgentState{}, "query",
		emptyMessages(), emptyTools(), "session", "message")
	require.NoError(t, err)

	require.Len(t, events, 2, "the turn ends before a third attempt")
	require.Equal(t, 1, events[0].attempt)
	require.False(t, events[0].refused)
	require.False(t, events[0].success)
	require.Equal(t, "first failure", events[0].errText)

	require.Equal(t, 2, events[1].attempt)
	require.False(t, events[1].refused)
	require.Contains(t, events[1].errText, "second failure")
	require.Contains(t, events[1].errText, "已尝试修正一次仍失败",
		"the audit of the exhausted correction must carry the full explanation")

}

func TestToolRetrySuccessReset(t *testing.T) {
	l := newToolRetryLedger()
	for _, outcome := range []string{"bad", "", "bad again", ""} {
		_, refusal := l.Reserve("wiki_write_page", nil)
		require.Empty(t, refusal)
		require.Empty(t, l.Complete("wiki_write_page", nil, outcome))
	}
}

func TestToolRetryTurnBoundary(t *testing.T) {
	model := &mockChat{responses: []mockResponse{
		toolCallResponse("query_external_db", "a", `{"sql":"a"}`),
		toolCallResponse("query_external_db", "b", `{"sql":"b"}`),
		toolCallResponse("query_external_db", "c", `{"sql":"a"}`),
		finalAnswer("done"),
	}}
	e := newTestEngine(t, model)
	tool := &scriptedQueryTool{
		BaseTool: agenttools.NewBaseTool("query_external_db", "query", json.RawMessage(`{"type":"object"}`)),
		errors:   []string{"bad input", "still invalid", ""},
	}
	e.toolRegistry = agenttools.NewToolRegistry()
	e.toolRegistry.RegisterTool(tool)
	for _, want := range []string{"still invalid", "done"} {
		state, err := e.executeLoop(context.Background(), &types.AgentState{}, "query",
			emptyMessages(), emptyTools(), "s", want)
		require.NoError(t, err)
		require.True(t, state.IsComplete)
		require.Contains(t, state.FinalAnswer, want)
	}
	require.Equal(t, 3, tool.callCount())
}
