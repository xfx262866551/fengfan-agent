package tools

// 任务46/A42 敏感操作二次确认 + 同轮拒绝锁的单元测试。
//
// 用户确认的验收负对照：拒绝 shell_exec 后，同轮再调 shell_exec_async /
// write_sandbox_file（sandbox_write 等价物）等敏感工具都必须被拦，
// 且不再弹确认。

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/approval"
	"github.com/Tencent/WeKnora/internal/agent/operations"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// resumeGate 统计确认询问次数并返回固定 decision。
type resumeGate struct {
	decision approval.Decision
	asked    int
}

func (g *resumeGate) RequestBuiltinApproval(
	context.Context, approval.PendingRequest,
) (approval.Decision, error) {
	g.asked++
	return g.decision, nil
}

func (g *resumeGate) ResumeDecision(context.Context, *types.AgentPrompt, *event.EventBus) approval.Decision {
	g.asked++
	return g.decision
}

func (g *resumeGate) MarkExecuted(context.Context, string) {}

// riskyResumedCtx 构造「恢复运行」上下文：Answered 表明这是用户已作答的
// 调用，ConfirmedTool 会走 gate.ResumeDecision 拿结论。
func riskyResumedCtx() context.Context {
	return WithToolExecContext(context.Background(), &ToolExecContext{
		SessionID: "s1", UserID: "web_user:u1", ToolCallID: "call-1",
		EventBus:  event.NewEventBus(),
		Answered:  &types.AgentPrompt{Kind: types.AgentPromptKindToolApproval},
	})
}

func newRiskyTool(name string) *countingTool {
	return &countingTool{BaseTool: NewBaseTool(name, "d", json.RawMessage(`{}`))}
}

func wrapRisky(
	inner *countingTool, gate approval.BuiltinApproval, ledger *RiskyDenialLedger,
) *ConfirmedTool {
	return NewRiskyConfirmedTool(inner,
		operations.Access{Level: types.AssistantAccessAutoWrite}, gate,
		RiskCategoryOf(inner.Name()), ledger, nil)
}

func TestRiskyDenialLedger_DenyLocks(t *testing.T) {
	l := NewRiskyDenialLedger()
	assert.False(t, l.Denied())
	l.Deny("command_exec")
	assert.True(t, l.Denied())
	assert.Equal(t, "command_exec", l.DeniedCategory())

	// nil ledger 安全。
	var nilLedger *RiskyDenialLedger
	assert.False(t, nilLedger.Denied())
	nilLedger.Deny("x") // 不应 panic
	assert.Empty(t, nilLedger.DeniedCategory())
}

func TestRiskyConfirmation_DenyLocksEquivalentTools(t *testing.T) {
	// 拒绝 shell_exec 后：shell_exec_async 与 write_sandbox_file 都被拦，
	// 且 gate 只被问了一次（锁定后不再弹确认）。
	ledger := NewRiskyDenialLedger()
	gate := &resumeGate{decision: approval.Decision{Approved: false, Reason: "not now"}}

	shellInner := newRiskyTool(ToolShellExec)
	asyncInner := newRiskyTool(ToolShellExecAsync)
	writeInner := newRiskyTool(ToolWriteSandboxFile)

	// 第 1 步：shell_exec 用户拒绝。
	res, err := wrapRisky(shellInner, gate, ledger).Execute(riskyResumedCtx(), json.RawMessage(`{}`))
	require.NoError(t, err)
	assert.False(t, res.Success)
	assert.Empty(t, shellInner.calls, "被拒绝的 shell_exec 不应执行")
	assert.True(t, ledger.Denied())
	require.Equal(t, 1, gate.asked)

	// 第 2 步：等价工具 + 沙箱写被同轮拒绝锁拦住，不再弹确认。
	for _, tc := range []struct {
		name  string
		inner *countingTool
	}{
		{ToolShellExecAsync, asyncInner},
		{ToolWriteSandboxFile, writeInner},
	} {
		res, err := wrapRisky(tc.inner, gate, ledger).Execute(riskyResumedCtx(), json.RawMessage(`{}`))
		require.NoError(t, err)
		assert.False(t, res.Success, "%s 应被拒绝锁拦住", tc.name)
		assert.Empty(t, tc.inner.calls, "%s 不应执行", tc.name)
		assert.True(t, strings.Contains(res.Error, "locked") || strings.Contains(res.Error, "declined"),
			"%s 拒绝理由应说明锁定: %s", tc.name, res.Error)
	}
	assert.Equal(t, 1, gate.asked, "锁定后不应再弹确认")
}

func TestRiskyConfirmation_ApproveRuns(t *testing.T) {
	ledger := NewRiskyDenialLedger()
	gate := &resumeGate{decision: approval.Decision{Approved: true, PendingID: "p1"}}
	inner := newRiskyTool(ToolShellExec)

	res, err := wrapRisky(inner, gate, ledger).Execute(riskyResumedCtx(), json.RawMessage(`{}`))
	require.NoError(t, err)
	assert.True(t, res.Success)
	assert.Len(t, inner.calls, 1)
	assert.False(t, ledger.Denied(), "批准不应触发拒绝锁")
}

func TestRiskyConfirmation_OnDecisionAuditHook(t *testing.T) {
	ledger := NewRiskyDenialLedger()
	gate := &resumeGate{decision: approval.Decision{Approved: false}}
	inner := newRiskyTool(ToolShellExec)
	var approvedVals []bool
	tool := NewRiskyConfirmedTool(inner,
		operations.Access{Level: types.AssistantAccessAutoWrite}, gate,
		RiskCategoryOf(ToolShellExec), ledger,
		func(_ context.Context, approved bool, _ string) { approvedVals = append(approvedVals, approved) })

	_, err := tool.Execute(riskyResumedCtx(), json.RawMessage(`{}`))
	require.NoError(t, err)
	require.Len(t, approvedVals, 1)
	assert.False(t, approvedVals[0], "审计钩子应收到 denied")
}
