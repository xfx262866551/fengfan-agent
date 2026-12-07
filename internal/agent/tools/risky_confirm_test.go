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
		EventBus: event.NewEventBus(),
		Answered: &types.AgentPrompt{Kind: types.AgentPromptKindToolApproval},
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

func TestRiskyConfirmation_AutoWriteInitialCallRequiresApproval(t *testing.T) {
	// P0-07: 非 @x-agent 自定义智能体默认 CapAccessLevel("", "") == auto_write；
	// 开启敏感操作二次确认后，首轮调用（未带 Answered 恢复票据）必须挂起弹确认，不得直接放行！
	level := types.CapAccessLevel("", "")
	require.Equal(t, types.AssistantAccessAutoWrite, level)

	ledger := NewRiskyDenialLedger()
	suspendedPrompt := &types.PromptSuspension{PromptID: "pending-risky-1", Kind: types.AgentPromptKindToolApproval}
	gate := &resumeGate{decision: approval.Decision{Suspended: suspendedPrompt}}
	inner := newRiskyTool(ToolShellExec)
	tool := NewRiskyConfirmedTool(
		inner,
		operations.Access{Level: level},
		gate,
		RiskCategoryOf(ToolShellExec),
		ledger,
		nil,
	)

	// 1) Attended web chat session: must call RequestBuiltinApproval and suspend!
	attendedCtx := WithToolExecContext(context.Background(), &ToolExecContext{
		SessionID:  "s-auto-write",
		UserID:     "web_user:u1",
		ToolCallID: "call-init-1",
		EventBus:   event.NewEventBus(),
		Mode:       types.RunModeAttended,
	})
	res, err := tool.Execute(attendedCtx, json.RawMessage(`{"command":"ls"}`))
	require.NoError(t, err)
	require.NotNil(t, res)
	assert.False(t, res.Success)
	assert.Equal(t, suspendedPrompt, res.Suspend, "auto_write 下敏感写工具首轮必须挂起等待人工确认")
	assert.Equal(t, 1, gate.asked, "应调用 RequestBuiltinApproval 发起确认")
	assert.Empty(t, inner.calls, "未确认前底层敏感工具绝不可执行")

	// 2) Unattended API/IM session: cannot show prompt card, must fail closed without executing inner!
	unattendedCtx := WithToolExecContext(context.Background(), &ToolExecContext{
		SessionID:  "s-unattended",
		UserID:     "web_user:u1",
		ToolCallID: "call-init-2",
		EventBus:   event.NewEventBus(),
		Mode:       types.RunModeUnattended,
	})
	resUnattended, err := tool.Execute(unattendedCtx, json.RawMessage(`{"command":"ls"}`))
	require.NoError(t, err)
	assert.False(t, resUnattended.Success)
	assert.Empty(t, inner.calls, "unattended 通道下敏感写工具同样绝不可绕过确认执行")

	// 3) 负对照：普通非敏感 ConfirmedTool（category == ""）在 auto_write 下保持免确认直跑。
	normalInner := newRiskyTool(ToolWikiWritePage)
	normalGate := &resumeGate{}
	normalTool := NewConfirmedTool(
		normalInner,
		operations.RiskWrite,
		operations.Access{Level: types.AssistantAccessAutoWrite},
		normalGate,
	)
	normalRes, err := normalTool.Execute(attendedCtx, json.RawMessage(`{"slug":"concept/demo"}`))
	require.NoError(t, err)
	assert.True(t, normalRes.Success)
	assert.Equal(t, 0, normalGate.asked)
	assert.Len(t, normalInner.calls, 1)
}
