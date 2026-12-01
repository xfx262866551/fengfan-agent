package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务181/A92 返工 P1-5②：IM 回执的安全边界与投递语义。
//
// 验签与防重放由既有链路完成（VerifyAndParseApprovalCallback 四步验签 +
// im_approval_cards.action_nonce 一次性消费）。本文件验的是验签**之后**的
// 业务语义：只能收件人确认、卡片不带正文、无凭据环境静默跳过。

// 合法回执：收件人点卡片 → 推进到 read（无摘要）或 replied（有摘要）。
func TestDirectiveIMCallbackAdvancesState(t *testing.T) {
	svc, _, _, _, _, notifier := directiveHarness(t)
	admin := directiveCaller(11, "u-dept-admin", types.TenantRoleAdmin)
	rows, err := svc.CreateDirective(admin, types.DirectiveCreateInput{
		TargetUserID: "u-lisi", DirectiveType: types.DirectiveTypeInstruct,
		Title: "IM 回执测试", Content: "正文",
	})
	require.NoError(t, err)
	id := rows[0].ID
	before := len(notifier.rows)

	// 无摘要 → read。
	updated, err := svc.ApplyIMCallback(context.Background(), DirectiveIMCallbackOutcome{
		DirectiveID: id, ActorUserID: "u-lisi", Channel: types.DirectiveChannelDingTalk,
	})
	require.NoError(t, err)
	assert.Equal(t, types.DirectiveStatusRead, updated.Status)

	// 有摘要 → replied，且摘要落库。
	updated, err = svc.ApplyIMCallback(context.Background(), DirectiveIMCallbackOutcome{
		DirectiveID: id, ActorUserID: "u-lisi", Channel: types.DirectiveChannelFeishu,
		ReplySummary: "已阅，下午处理",
	})
	require.NoError(t, err)
	assert.Equal(t, types.DirectiveStatusReplied, updated.Status)
	assert.Equal(t, "已阅，下午处理", updated.ReplySummary)

	// 每次回执都触发了站内 SSE 刷新（3D 角标跟着变）。
	assert.Greater(t, len(notifier.rows), before, "IM callbacks must still wake the in-app SSE")
}

// 冒充他人：非收件人回执 → 403（不得替员工确认）。
func TestDirectiveIMCallbackRejectsImpersonation(t *testing.T) {
	svc, _, _, _, _, _ := directiveHarness(t)
	admin := directiveCaller(11, "u-dept-admin", types.TenantRoleAdmin)
	rows, err := svc.CreateDirective(admin, types.DirectiveCreateInput{
		TargetUserID: "u-lisi", DirectiveType: types.DirectiveTypeInstruct,
		Title: "冒充测试", Content: "正文",
	})
	require.NoError(t, err)

	// 发令人自己点卡片：不是收件人 → 403。
	_, err = svc.ApplyIMCallback(context.Background(), DirectiveIMCallbackOutcome{
		DirectiveID: rows[0].ID, ActorUserID: "u-dept-admin",
		Channel: types.DirectiveChannelDingTalk,
	})
	require.Error(t, err, "only the recipient may confirm an IM card")
	assert.True(t, isDirectiveForbidden(err), "got %v", err)

	// 无关同事 → 403。
	_, err = svc.ApplyIMCallback(context.Background(), DirectiveIMCallbackOutcome{
		DirectiveID: rows[0].ID, ActorUserID: "u-market",
		Channel: types.DirectiveChannelWeCom,
	})
	require.Error(t, err)
	assert.True(t, isDirectiveForbidden(err), "got %v", err)
}

// 已完结指令收到迟到回执：状态机拒绝（不会把 completed 拉回 read）。
func TestDirectiveIMCallbackAfterCompletionConflicts(t *testing.T) {
	svc, _, _, _, _, _ := directiveHarness(t)
	admin := directiveCaller(11, "u-dept-admin", types.TenantRoleAdmin)
	rows, err := svc.CreateDirective(admin, types.DirectiveCreateInput{
		TargetUserID: "u-lisi", DirectiveType: types.DirectiveTypeInstruct,
		Title: "迟到回执", Content: "正文",
	})
	require.NoError(t, err)
	id := rows[0].ID

	lisi := directiveCaller(11, "u-lisi", types.TenantRoleViewer)
	_, err = svc.MarkRead(lisi, id)
	require.NoError(t, err)
	_, err = svc.Complete(admin, id)
	require.NoError(t, err)

	_, err = svc.ApplyIMCallback(context.Background(), DirectiveIMCallbackOutcome{
		DirectiveID: id, ActorUserID: "u-lisi", Channel: types.DirectiveChannelDingTalk,
	})
	require.Error(t, err, "a late IM callback must not reopen a completed directive")
	assert.True(t, isDirectiveStateConflict(err), "got %v", err)
}

// IM 投递器：无 dispatcher 时静默跳过；站内渠道不重复投递；卡片不带正文。
func TestDirectiveIMNotifierSkipsGracefully(t *testing.T) {
	// 无 dispatcher（无凭据环境）→ 不报错、不阻断。
	n := NewDirectiveIMNotifier(nil)
	require.NoError(t, n.NotifyDirective(context.Background(),
		&types.SupervisorDirective{ID: "d-1"}, types.DirectiveChannelDingTalk))

	// 有 dispatcher 但渠道是站内 → 不投递。
	recorder := &directiveDispatchRecorder{}
	n2 := NewDirectiveIMNotifier(recorder)
	require.NoError(t, n2.NotifyDirective(context.Background(),
		&types.SupervisorDirective{ID: "d-2"}, types.DirectiveChannelWebSSE))
	assert.Equal(t, 0, recorder.calls, "the web SSE channel must not go through IM dispatch")

	// 非站内渠道 → 投递一次，且摘要不含正文。
	require.NoError(t, n2.NotifyDirective(context.Background(),
		&types.SupervisorDirective{
			ID: "d-3", Title: "季度整改", Content: "这里是很长的正文不应出现在卡片里",
			DirectiveType: types.DirectiveTypeAssign, TargetDeptTenantID: 11,
		}, types.DirectiveChannelDingTalk))
	assert.Equal(t, 1, recorder.calls)
	assert.Equal(t, types.IMApprovalTypeSupervisorDirective, recorder.lastType,
		"directive cards must use their own approval type, not the generic approval one")
	assert.NotContains(t, recorder.lastSummary, "这里是很长的正文",
		"the IM card summary must not carry the directive body")
	assert.Contains(t, recorder.lastSummary, "季度整改")
}

type directiveDispatchRecorder struct {
	calls       int
	lastSummary string
	lastType    string
}

func (r *directiveDispatchRecorder) DispatchApprovalCard(
	_ context.Context, req DispatchApprovalCardRequest,
) error {
	r.calls++
	r.lastSummary = req.Summary
	r.lastType = req.ApprovalType
	return nil
}
