package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务180/181 返工：SSE 推流、待批示联动、停用过滤、事件权限。
//
// 本文件覆盖复核者 :18081 实测暴露的四类问题：
//   P1-1 SSE 节流定时器死锁（永远发不出 update 帧）—— 见 handler 侧测试
//   P1-3 PendingDirectiveCount 恒为 0 + 指令流转不触发 SSE
//   P1-4 停用部门/离职账号仍出现在态势、向停用部门群发仍 201
//   P1-5 跨部门台账静默 200 + 事件流水权限

// --- P1-4a：停用部门与离职账号过滤 ---

// 停用部门的成员不得出现在公司态势里；部门下钻清单也不含它。
func TestOfficePresenceSkipsDisabledDepartment(t *testing.T) {
	svc, presence, _, tenants, _ := officeHarness(t)
	presence.Report(context.Background(), types.OfficePresenceReport{
		UserID: "u-lisi", TenantID: 11, Kind: types.PresenceEventSearchStart,
	})
	// 停用部门 12。
	tenants.byID[12].Status = "disabled"

	ctx := officeCaller(1, "u-root-owner", types.TenantRoleOwner)
	scope, err := svc.ResolveScope(ctx, 1, 0)
	require.NoError(t, err)
	snap, err := svc.Presence(ctx, scope)
	require.NoError(t, err)

	for _, item := range snap.Items {
		assert.NotEqual(t, uint64(12), item.DeptTenantID,
			"a disabled department's members must not appear on the 3D board")
	}
	for _, dept := range snap.Departments {
		assert.NotEqual(t, uint64(12), dept.TenantID,
			"a disabled department must not be offered for drill-down")
	}
	// 部门 11 的成员仍在。
	found := false
	for _, item := range snap.Items {
		if item.UserID == "u-lisi" {
			found = true
		}
	}
	assert.True(t, found, "members of active departments must still appear")
}

// 下钻停用部门 → 403（不是返回空列表）。
func TestOfficeDrilldownDisabledDepartmentForbidden(t *testing.T) {
	svc, _, _, tenants, audit := officeHarness(t)
	tenants.byID[12].Status = "disabled"
	ctx := officeCaller(1, "u-root-owner", types.TenantRoleOwner)

	_, err := svc.ResolveScope(ctx, 1, 12)
	require.Error(t, err, "drilling into a disabled department must be rejected")
	assert.ErrorIs(t, err, ErrOfficeForbidden)
	assert.Contains(t, audit.actions(), "rbac.access_denied")
}

// 离职/冻结账号（users.is_active=false）不进入态势。
func TestOfficePresenceSkipsInactiveUsers(t *testing.T) {
	svc, presence, members, _, _ := officeHarness(t)
	// 把 lisi 的账号标为非活跃（成员行仍 active）。
	svc.users.(*officeUserStub).users["u-lisi"].IsActive = false
	presence.Report(context.Background(), types.OfficePresenceReport{
		UserID: "u-lisi", TenantID: 11, Kind: types.PresenceEventSearchStart,
	})
	_ = members

	ctx := officeCaller(1, "u-root-owner", types.TenantRoleOwner)
	scope, err := svc.ResolveScope(ctx, 1, 0)
	require.NoError(t, err)
	snap, err := svc.Presence(ctx, scope)
	require.NoError(t, err)

	for _, item := range snap.Items {
		assert.NotEqual(t, "u-lisi", item.UserID,
			"an inactive account must not appear on the 3D board")
	}
}

// --- P1-3a：待确认批示数真实回填 ---

// pendingCounterStub 是可注入的计数桩。
type pendingCounterStub struct {
	counts map[string]int
}

func (p *pendingCounterStub) CountPendingForUser(_ context.Context, userID string) (int, error) {
	return p.counts[userID], nil
}

func TestOfficePresenceReflectsPendingDirectives(t *testing.T) {
	svc, presence, _, _, _ := officeHarness(t)
	presence.Report(context.Background(), types.OfficePresenceReport{
		UserID: "u-lisi", TenantID: 11, Kind: types.PresenceEventSearchStart,
	})
	svc.WithOfficePendingDirectiveCounter(&pendingCounterStub{
		counts: map[string]int{"u-lisi": 2},
	})

	ctx := officeCaller(1, "u-root-owner", types.TenantRoleOwner)
	scope, err := svc.ResolveScope(ctx, 1, 0)
	require.NoError(t, err)
	snap, err := svc.Presence(ctx, scope)
	require.NoError(t, err)

	var lisi *types.PresenceItem
	for _, item := range snap.Items {
		if item.UserID == "u-lisi" {
			lisi = item
		}
	}
	require.NotNil(t, lisi)
	assert.Equal(t, 2, lisi.PendingDirectiveCount,
		"the board must show the real pending-directive count, not a hardcoded 0")

	// Timeline 的 Current 同样回填。
	tl, err := svc.Timeline(ctx, scope, "u-lisi")
	require.NoError(t, err)
	require.NotNil(t, tl.Current)
	assert.Equal(t, 2, tl.Current.PendingDirectiveCount)
}

// --- P1-3b：指令流转触发 SSE 刷新 ---

// 站内通知器必须在每次指令变化时唤醒订阅者。
func TestSSEDirectiveNotifierWakesSubscribers(t *testing.T) {
	agg := NewTeamPresenceAggregatorForContainer()
	sub := agg.Subscribe(11, "u-lisi")
	require.NotNil(t, sub)
	// 清掉可能的初始信号。
	select {
	case <-sub.Ch:
	default:
	}

	notifier := NewSSEDirectiveNotifier(agg)
	directive := &types.SupervisorDirective{
		ID: "d-1", TargetUserID: "u-lisi", Status: types.DirectiveStatusSent,
	}
	require.NoError(t, notifier.NotifyDirective(
		context.Background(), directive, types.DirectiveChannelWebSSE))

	select {
	case <-sub.Ch:
		// 期望：收到刷新信号。
	case <-time.After(time.Second):
		t.Fatal("a directive notification must wake SSE subscribers")
	}

	// 非站内渠道不由这个实现处理（交给组合实现）。
	require.NoError(t, notifier.NotifyDirective(
		context.Background(), directive, types.DirectiveChannelDingTalk))
	select {
	case <-sub.Ch:
		t.Fatal("a non-web channel must not be pushed by the SSE notifier")
	case <-time.After(50 * time.Millisecond):
	}
}

// 组合通知器：任一实现失败不影响其他。
func TestCompositeDirectiveNotifierIsolatesFailures(t *testing.T) {
	failing := &failingNotifier{}
	recording := &recordingNotifier{}
	composite := NewCompositeDirectiveNotifier(failing, recording)

	require.NoError(t, composite.NotifyDirective(
		context.Background(), &types.SupervisorDirective{ID: "d-1"},
		types.DirectiveChannelWebSSE))
	assert.Equal(t, 1, failing.calls)
	assert.Equal(t, 1, recording.calls, "a failing notifier must not block the others")
}

type failingNotifier struct{ calls int }

func (f *failingNotifier) NotifyDirective(
	context.Context, *types.SupervisorDirective, types.DirectiveChannel,
) error {
	f.calls++
	return assert.AnError
}

type recordingNotifier struct{ calls int }

func (r *recordingNotifier) NotifyDirective(
	context.Context, *types.SupervisorDirective, types.DirectiveChannel,
) error {
	r.calls++
	return nil
}

// --- P1-5a：跨部门台账 403 + 审计 ---

// 部门管理员显式查他部门台账 → 403（不是静默改回本部门）。
func TestDirectiveLedgerCrossDepartmentForbidden(t *testing.T) {
	svc, _, _, _, audit, _ := directiveHarness(t)
	admin := directiveCaller(11, "u-dept-admin", types.TenantRoleAdmin)

	_, _, err := svc.ListDirectives(admin, types.DirectiveListQuery{TargetDeptTenantID: 12})
	require.Error(t, err, "querying another department's ledger must be rejected")
	assert.True(t, isDirectiveForbidden(err), "got %v", err)
	assert.Contains(t, audit.actions(), "rbac.access_denied")

	// 正对照：本部门正常。
	_, _, err = svc.ListDirectives(admin, types.DirectiveListQuery{TargetDeptTenantID: 11})
	assert.NoError(t, err)
}

// 普通员工显式查他人台账 → 403 + 审计。
func TestDirectiveLedgerEmployeePeekForbidden(t *testing.T) {
	svc, _, _, _, audit, _ := directiveHarness(t)
	lisi := directiveCaller(11, "u-lisi", types.TenantRoleViewer)

	_, _, err := svc.ListDirectives(lisi, types.DirectiveListQuery{TargetUserID: "u-dept-admin"})
	require.Error(t, err, "an employee must not query a colleague's ledger")
	assert.True(t, isDirectiveForbidden(err), "got %v", err)
	assert.Contains(t, audit.actions(), "rbac.access_denied")

	// 正对照：查自己正常。
	_, _, err = svc.ListDirectives(lisi, types.DirectiveListQuery{})
	assert.NoError(t, err)
}

// --- P1-3c：事件流水权限 ---

// 事件流水的可读方：发令人 / 收件人 / 目标部门管理员 / 公司根管理员。
func TestDirectiveEventsReadPermissions(t *testing.T) {
	svc, _, _, _, _, _ := directiveHarness(t)
	admin := directiveCaller(11, "u-dept-admin", types.TenantRoleAdmin)
	rows, err := svc.CreateDirective(admin, types.DirectiveCreateInput{
		TargetUserID: "u-lisi", DirectiveType: types.DirectiveTypeInstruct,
		Title: "事件权限测试", Content: "正文",
	})
	require.NoError(t, err)
	id := rows[0].ID

	// 发令人可读。
	evts, err := svc.ListEvents(admin, id)
	require.NoError(t, err)
	assert.NotEmpty(t, evts, "the sender must see the event trail")

	// 收件人可读。
	evts, err = svc.ListEvents(directiveCaller(11, "u-lisi", types.TenantRoleViewer), id)
	require.NoError(t, err)
	assert.NotEmpty(t, evts, "the recipient must see the event trail")

	// 公司根管理员可读。
	_, err = svc.ListEvents(directiveCaller(1, "u-root-owner", types.TenantRoleOwner), id)
	assert.NoError(t, err, "the company root admin must see the event trail")

	// 同部门无关同事 → 403。
	_, err = svc.ListEvents(directiveCaller(11, "u-suspended", types.TenantRoleViewer), id)
	require.Error(t, err, "an unrelated colleague must not read the event trail")
	assert.True(t, isDirectiveForbidden(err), "got %v", err)

	// 跨部门管理员 → 403。
	_, err = svc.ListEvents(directiveCaller(12, "u-market-admin", types.TenantRoleAdmin), id)
	require.Error(t, err, "a cross-department admin must not read the event trail")
	assert.True(t, isDirectiveForbidden(err), "got %v", err)
}

// --- P1-4b：向停用部门发令/群发 → 400 ---

func TestDirectiveBroadcastToDisabledDepartmentRejected(t *testing.T) {
	svc, _, _, _, _, _ := directiveHarness(t)
	// directiveHarness 的 tenants 桩挂在服务上；直接在桩里标停用。
	svc.tenants.(*directiveTenantStub).byID = map[uint64]*types.Tenant{
		11: {ID: 11, Name: "研发部", Status: "active"},
		12: {ID: 12, Name: "市场部", Status: "disabled"},
	}
	rootAdmin := directiveCaller(1, "u-root-owner", types.TenantRoleOwner)

	_, err := svc.CreateDirective(rootAdmin, types.DirectiveCreateInput{
		Broadcast: true, TargetDeptTenantID: 12,
		DirectiveType: types.DirectiveTypeUrge, Title: "催办", Content: "内容",
	})
	require.Error(t, err, "broadcasting to a disabled department must be rejected")
	assert.True(t, isDirectiveTargetInvalid(err), "got %v", err)
}

// 群发跳过冻结账号。
func TestDirectiveBroadcastSkipsInactiveAccounts(t *testing.T) {
	svc, _, _, _, _, _ := directiveHarness(t)
	// lisi 账号冻结（成员行仍 active）。
	svc.users.(*directiveUserStub).users["u-lisi"].IsActive = false

	admin := directiveCaller(11, "u-dept-admin", types.TenantRoleAdmin)
	_, err := svc.CreateDirective(admin, types.DirectiveCreateInput{
		Broadcast: true, TargetDeptTenantID: 11,
		DirectiveType: types.DirectiveTypeUrge, Title: "催办", Content: "内容",
	})
	// 部门 11 里活跃且账号可用的只剩发令人自己（被排除）→ 没有收件人。
	require.Error(t, err, "a broadcast with no eligible recipient must fail")
	assert.True(t, isDirectiveTargetInvalid(err), "got %v", err)
}

// --- P2：CSV 中和在服务层；JSONL 保留原文 ---

func TestDirectiveExportSanitizesInServiceLayer(t *testing.T) {
	svc, _, _, _, _, _ := directiveHarness(t)
	admin := directiveCaller(11, "u-dept-admin", types.TenantRoleAdmin)
	_, err := svc.CreateDirective(admin, types.DirectiveCreateInput{
		TargetUserID: "u-lisi", DirectiveType: types.DirectiveTypeInstruct,
		Title: "=CMD('calc')", Content: "@SUM(1+1)",
	})
	require.NoError(t, err)

	csvRows, err := svc.ExportDirectives(admin, types.DirectiveListQuery{}, true)
	require.NoError(t, err)
	require.NotEmpty(t, csvRows)
	assert.True(t, strings.HasPrefix(csvRows[0].Title, "'"),
		"CSV export must neutralise a leading = in the service layer")
	assert.True(t, strings.HasPrefix(csvRows[0].Content, "'"))

	// JSONL 保留原文（公式注入只对表格软件成立）。
	jsonlRows, err := svc.ExportDirectives(admin, types.DirectiveListQuery{}, false)
	require.NoError(t, err)
	require.NotEmpty(t, jsonlRows)
	assert.Equal(t, "=CMD('calc')", jsonlRows[0].Title,
		"JSONL export must keep the original text")
}

// 辅助断言：避免在测试里重复 errors.Is 样板。
func isDirectiveForbidden(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "access denied") ||
		err == types.ErrDirectiveForbidden)
}

func isDirectiveTargetInvalid(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "not eligible") ||
		err == types.ErrDirectiveTargetInvalid)
}

func isDirectiveStateConflict(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "state transition") ||
		err == types.ErrDirectiveStateConflict)
}
