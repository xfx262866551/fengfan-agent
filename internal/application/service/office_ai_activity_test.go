package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// 任务187/A98：AI 工位只读脱敏运行摘要。
//
// 本文件的重点是**负对照**：既要能读出计数与元数据，又要证明
// 提示词 / 原始问答 / 个人库名 / 运行错误原文一律不出网。

type aiActivityTenantStub struct {
	tenants map[uint64]*types.Tenant
	child   []*types.Tenant
}

func (s *aiActivityTenantStub) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	return s.tenants[id], nil
}

func (s *aiActivityTenantStub) ListChildTenants(_ context.Context, _ uint64) ([]*types.Tenant, error) {
	return s.child, nil
}

// GetCompanyRootTenant 补 OfficeTenantReader 的根租户方法（本测试不用）。
func (s *aiActivityTenantStub) GetCompanyRootTenant(_ context.Context) (*types.Tenant, error) {
	return s.tenants[1], nil
}

// ctxRecorderTenantStub 记录 ListChildTenants 收到的 ctx 是否已取消。
//
// 任务186/187 复核返工 P1-1：旧实现在这里传 context.Background()，
// 请求取消/超时永远传不下去；用「已取消的 ctx」作探针即可钉死这条。
type ctxRecorderTenantStub struct {
	sawCanceled bool
}

func (s *ctxRecorderTenantStub) GetCompanyRootTenant(_ context.Context) (*types.Tenant, error) {
	return &types.Tenant{ID: 1, Name: "风帆科技", Status: "active"}, nil
}

func (s *ctxRecorderTenantStub) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	return &types.Tenant{ID: id, Name: "部门", Status: "active"}, nil
}

func (s *ctxRecorderTenantStub) ListChildTenants(ctx context.Context, _ uint64) ([]*types.Tenant, error) {
	s.sawCanceled = ctx.Err() != nil
	return nil, nil
}

func newAIActivityHarness(t *testing.T) (*OfficeCollaborationService, *gorm.DB) {
	t.Helper()
	svc, db, _ := newAIActivityHarnessWithAudit(t)
	return svc, db
}

func newAIActivityHarnessWithAudit(t *testing.T) (*OfficeCollaborationService, *gorm.DB, *officeAuditStub) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.CustomAgent{}, &types.Automation{}, &types.AutomationRun{}, &types.AgentTrajectory{},
	))

	root := &types.Tenant{ID: 1, Name: "风帆科技", Status: "active"}
	dept := &types.Tenant{ID: 11, Name: "研发部", Status: "active", ParentID: func() *uint64 { v := uint64(1); return &v }()}
	other := &types.Tenant{ID: 12, Name: "市场部", Status: "active", ParentID: func() *uint64 { v := uint64(1); return &v }()}

	audit := &officeAuditStub{}
	svc := &OfficeCollaborationService{
		presence: NewTeamPresenceAggregatorForContainer(),
		tenants: &aiActivityTenantStub{
			tenants: map[uint64]*types.Tenant{1: root, 11: dept, 12: other},
			child:   []*types.Tenant{dept, other},
		},
		audit: audit,
	}
	svc.WithOfficeAISeatReader(NewOfficeAISeatReaderForContainer(db))
	svc.WithOfficeAIRunSummaryReader(NewOfficeAIRunSummaryReaderForContainer(db))
	return svc, db, audit
}

// requireOfficeForbidden 断言服务层返回 ErrOfficeForbidden（handler 再映射 403）。
//
// 任务187 复核返工 P1-1：AI 摘要越权必须走 ErrOfficeForbidden 而不是裸
// werrors.NewForbiddenError——只有前者会在服务层落 rbac.access_denied 审计。
func requireOfficeForbidden(t *testing.T, err error) {
	t.Helper()
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrOfficeForbidden)
}

func companyScope() *OfficeScope {
	return &OfficeScope{Kind: "company", CompanyTenantID: 1, CallerTenantID: 1, CallerUserID: "admin"}
}

func deptScope(deptID uint64) *OfficeScope {
	return &OfficeScope{Kind: "department", CompanyTenantID: 1, DeptTenantID: deptID, CallerTenantID: deptID, CallerUserID: "dept-admin"}
}

func TestAISeatActivityReturnsWhitelistOnlyForAgent(t *testing.T) {
	svc, db := newAIActivityHarness(t)
	agent := &types.CustomAgent{
		ID: "agent-1", TenantID: 11, Name: "部门共享助手", Visibility: "department",
		OfficeSeatEnabled: true,
		// Description 是最接近"指令正文"的可写列，绝不能回传。
		Description: "TOP-SECRET-AGENT-INSTRUCTION",
	}
	require.NoError(t, db.Create(agent).Error)
	// 轨迹正文同样含敏感串。
	require.NoError(t, db.Create(&types.AgentTrajectory{
		TenantID: 11, AgentID: "agent-1", SessionID: "sess-raw-1",
		ToolSequence: "RAW-USER-QUESTION-AND-ANSWER",
		CreatedAt:    time.Now().Add(-2 * time.Hour),
	}).Error)
	require.NoError(t, db.Create(&types.AgentTrajectory{
		TenantID: 11, AgentID: "agent-1", SessionID: "sess-raw-2",
		ToolSequence: "MORE-RAW-CONTENT",
		CreatedAt:    time.Now().Add(-26 * time.Hour),
	}).Error)

	summary, err := svc.AISeatActivity(context.Background(), companyScope(), "ai:ai_agent:agent-1")
	require.NoError(t, err)
	assert.Equal(t, types.OfficeSeatKindAIAgent, summary.SeatKind)
	assert.Equal(t, "agent-1", summary.EntityID)
	assert.Equal(t, uint64(11), summary.DeptTenantID)
	assert.Equal(t, "研发部", summary.DeptName)
	assert.Equal(t, 7, summary.WindowDays)
	assert.Equal(t, 2, summary.SuccessCount, "近 7 日两条轨迹都算成功活动")
	assert.Equal(t, 0, summary.FailedCount)
	require.Len(t, summary.Activities, 2)

	payload, err := json.Marshal(summary)
	require.NoError(t, err)
	text := string(payload)
	for _, forbidden := range []string{
		"TOP-SECRET-AGENT-INSTRUCTION", "RAW-USER-QUESTION-AND-ANSWER", "MORE-RAW-CONTENT",
		"sess-raw", "system_prompt", "tool_sequence", "personal_kb_name", "answer",
	} {
		assert.NotContains(t, text, forbidden, "AI 摘要不得泄露 %q", forbidden)
	}
	// 文案必须是 i18n key，不是被截取的原文。
	for _, activity := range summary.Activities {
		assert.True(t, strings.HasPrefix(activity.Label, "officeCollaboration.aiOffice.activity."),
			"文案必须是 i18n key，实际 %q", activity.Label)
	}
}

func TestAISeatActivityRejectsPrivateSeatAndUnknownEntity(t *testing.T) {
	svc, db := newAIActivityHarness(t)
	require.NoError(t, db.Create(&types.CustomAgent{
		ID: "private-1", TenantID: 11, Name: "个人助手", Visibility: "private", OfficeSeatEnabled: true,
	}).Error)
	require.NoError(t, db.Create(&types.CustomAgent{
		ID: "shared-1", TenantID: 11, Name: "共享助手", Visibility: "department", OfficeSeatEnabled: true,
	}).Error)

	// private 智能体即便 office_seat_enabled=true 也不是 AI 工位 → 403。
	_, err := svc.AISeatActivity(context.Background(), companyScope(), "ai:ai_agent:private-1")
	requireOfficeForbidden(t, err)

	// 不存在的实体 → 403（不区分「不存在/无权」，避免枚举）。
	_, err = svc.AISeatActivity(context.Background(), companyScope(), "ai:ai_agent:nope")
	requireOfficeForbidden(t, err)

	// 畸形 user_id → 404。
	_, err = svc.AISeatActivity(context.Background(), companyScope(), "agent-1")
	assert.Error(t, err)
	_, err = svc.AISeatActivity(context.Background(), companyScope(), "ai:unknown_kind:x")
	assert.Error(t, err)
}

func TestAISeatActivityRespectsDepartmentScope(t *testing.T) {
	svc, db := newAIActivityHarness(t)
	require.NoError(t, db.Create(&types.CustomAgent{
		ID: "agent-11", TenantID: 11, Name: "研发助手", Visibility: "department", OfficeSeatEnabled: true,
	}).Error)
	require.NoError(t, db.Create(&types.CustomAgent{
		ID: "agent-12", TenantID: 12, Name: "市场助手", Visibility: "department", OfficeSeatEnabled: true,
	}).Error)

	// 部门 11 的管理员看不到部门 12 的 AI 工位。
	_, err := svc.AISeatActivity(context.Background(), deptScope(11), "ai:ai_agent:agent-12")
	requireOfficeForbidden(t, err)
	// 本部门的可见。
	summary, err := svc.AISeatActivity(context.Background(), deptScope(11), "ai:ai_agent:agent-11")
	require.NoError(t, err)
	assert.Equal(t, "agent-11", summary.EntityID)
}

// 任务186/187 复核返工 P1-1：普通员工（SelfOnly）读部门 AI 工位摘要必须 403 + 审计。
//
// 缺陷原貌：scopeTenantIDs 在 SelfOnly 时返回 [CallerTenantID]，导致
// GET /tenants/11/office/ai-seats/ai:ai_agent:agent-11/activity 返回 200。
func TestAISeatActivityEmployeeSelfOnlyIsForbidden(t *testing.T) {
	svc, db, audit := newAIActivityHarnessWithAudit(t)
	require.NoError(t, db.Create(&types.CustomAgent{
		ID: "agent-11", TenantID: 11, Name: "研发共享助手", Visibility: "department", OfficeSeatEnabled: true,
	}).Error)

	// 员工视图：只能看本人，部门 AI 工位一律无权。
	employeeScope := &OfficeScope{
		Kind: "self", CompanyTenantID: 1, CallerTenantID: 11,
		CallerUserID: "u-lisi", SelfOnly: true,
	}
	ctx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 11, UserID: "u-lisi", Role: types.TenantRoleViewer,
	})

	_, err := svc.AISeatActivity(ctx, employeeScope, "ai:ai_agent:agent-11")
	requireOfficeForbidden(t, err)
	assert.Contains(t, audit.actions(), "rbac.access_denied", "员工越权读 AI 摘要必须落审计")

	// 负对照：审计条目的 target_type 必须是 office_ai_seat（与态势越权可区分）。
	entries := audit.snapshot()
	require.NotEmpty(t, entries)
	last := entries[len(entries)-1]
	assert.Equal(t, "office_ai_seat", last.TargetType)
	assert.Equal(t, types.AuditOutcomeDenied, last.Outcome)
	assert.Equal(t, "ai:ai_agent:agent-11", last.TargetID)

	// 正对照：同一实体在公司视图里仍然可读（避免把修复写成"一刀切全禁"）。
	companyCtx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 1, UserID: "u-root-owner", Role: types.TenantRoleOwner,
	})
	summary, err := svc.AISeatActivity(companyCtx, companyScope(), "ai:ai_agent:agent-11")
	require.NoError(t, err)
	assert.Equal(t, "agent-11", summary.EntityID)
}

// 任务186/187 复核返工 P1-1：实体不在可见集合内也必须走 ErrOfficeForbidden + 审计。
func TestAISeatActivityDenialIsAudited(t *testing.T) {
	svc, db, audit := newAIActivityHarnessWithAudit(t)
	require.NoError(t, db.Create(&types.CustomAgent{
		ID: "agent-12", TenantID: 12, Name: "市场助手", Visibility: "department", OfficeSeatEnabled: true,
	}).Error)

	ctx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 11, UserID: "u-dept-admin", Role: types.TenantRoleAdmin,
	})
	_, err := svc.AISeatActivity(ctx, deptScope(11), "ai:ai_agent:agent-12")
	requireOfficeForbidden(t, err)
	assert.Contains(t, audit.actions(), "rbac.access_denied")
}

// 任务186/187 复核返工 P1-1：scopeTenantIDs 必须透传请求 ctx，且 SelfOnly 返回 nil。
func TestScopeTenantIDsSelfOnlyIsEmptyAndUsesRequestContext(t *testing.T) {
	svc, _, _ := newAIActivityHarnessWithAudit(t)

	if got := svc.scopeTenantIDs(context.Background(), &OfficeScope{
		Kind: "self", CompanyTenantID: 1, CallerTenantID: 11, CallerUserID: "u", SelfOnly: true,
	}); len(got) != 0 {
		t.Fatalf("SelfOnly 必须返回空集合，实际 %v", got)
	}

	// ctx 透传：用一个已取消的 ctx 调用，子租户枚举必须能看到取消信号
	// （旧实现用 context.Background()，取消永远不会传下去）。
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	ctxStub := &ctxRecorderTenantStub{}
	svc.tenants = ctxStub
	got := svc.scopeTenantIDs(cancelCtx, &OfficeScope{
		Kind: "company", CompanyTenantID: 1, CallerTenantID: 1, CallerUserID: "admin",
	})
	assert.NotNil(t, got)
	assert.True(t, ctxStub.sawCanceled, "ListChildTenants 必须收到请求 ctx（含取消信号）")
}

// 任务186/187 复核返工 P1-2：公司管理员可以下钻「总部专区」（= 根租户自身）。
//
// 缺陷原貌：ResolveScope 用 `dept.ParentID == nil` 作为「不是本公司部门」的判据，
// 而根租户自身的 ParentID 就是 nil，于是 L1 总览点击总部专区房间 → 403 →
// 前端整页报错并断流（:18081 实测）。
func TestOfficeScopeDrillsIntoHeadquartersZone(t *testing.T) {
	svc, presence, _, _, audit := officeHarness(t)
	// 根租户自己有一名成员，下钻总部专区时必须能看到他（且只看到他）。
	presence.Report(context.Background(), types.OfficePresenceReport{
		UserID: "u-root-owner", TenantID: 1, Kind: types.PresenceEventSearchStart, Topic: "年度预算",
	})
	presence.Report(context.Background(), types.OfficePresenceReport{
		UserID: "u-lisi", TenantID: 11, Kind: types.PresenceEventSearchStart, Topic: "年假",
	})
	ctx := officeCaller(1, "u-root-owner", types.TenantRoleOwner)

	scope, err := svc.ResolveScope(ctx, 1, 1)
	require.NoError(t, err, "公司管理员下钻总部专区不得 403")
	assert.Equal(t, "department", scope.Kind)
	assert.Equal(t, uint64(1), scope.DeptTenantID)
	assert.Equal(t, uint64(1), scope.CompanyTenantID, "公司根租户仍必须是 1")
	assert.Empty(t, audit.actions(), "合法下钻不得写拒绝审计")

	snapshot, err := svc.Presence(ctx, scope)
	require.NoError(t, err)
	require.Len(t, snapshot.Items, 1, "总部专区只含根租户自有成员")
	assert.Equal(t, "u-root-owner", snapshot.Items[0].UserID)
	assert.Equal(t, uint64(1), snapshot.Items[0].DeptTenantID)
	// 总部 zone 必须在分区清单里（否则 L2 面包屑与 2D 房间名会为空）。
	require.Len(t, snapshot.Zones, 1)
	assert.True(t, snapshot.Zones[0].IsHQ, "总部专区的 zone 必须标记 IsHQ")
	assert.Equal(t, uint64(1), snapshot.Zones[0].TenantID)
	// 下钻视图不返回部门下钻清单（那是 company 视图专属）。
	assert.Empty(t, snapshot.Departments)
}

// 任务186/187 复核返工 P1-2 负对照：非公司管理员传 rootID 仍必须 403 + 审计。
func TestOfficeScopeHeadquartersDrilldownRejectedForNonCompanyAdmin(t *testing.T) {
	svc, _, _, _, audit := officeHarness(t)

	// 部门管理员：传 rootID 等价于跨部门探测。
	deptCtx := officeCaller(11, "u-dept-admin", types.TenantRoleAdmin)
	_, err := svc.ResolveScope(deptCtx, 11, 1)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrOfficeForbidden, "部门管理员不得下钻总部专区")
	assert.Contains(t, audit.actions(), "rbac.access_denied")

	// 普通员工：同样 403，而且连自己部门的下钻也不该被当成「总部专区」。
	empCtx := officeCaller(11, "u-lisi", types.TenantRoleViewer)
	_, err = svc.ResolveScope(empCtx, 11, 1)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrOfficeForbidden, "员工不得下钻总部专区")

	// 正对照：员工不带 dept 参数进入本部门同僚视图（任务190/A101），
	// 但权限边界仍是 self-only——下钻参数刚才已被拒绝。
	scope, err := svc.ResolveScope(empCtx, 11, 0)
	require.NoError(t, err)
	assert.Equal(t, "department_peer", scope.Kind)
	assert.True(t, scope.SelfOnly, "权限边界不因可见范围扩大而放宽")
}

func TestAISeatActivityAutomationCountsOnlyMetadata(t *testing.T) {
	svc, db := newAIActivityHarness(t)
	require.NoError(t, db.Create(&types.Automation{
		ID: "auto-1", TenantID: 11, Name: "部门日报", Enabled: true, OfficeSeatEnabled: true,
		Description: "AUTOMATION-INSTRUCTION-TEXT",
	}).Error)
	now := time.Now()
	runs := []*types.AutomationRun{
		// scheduled_at + trigger_kind 有唯一索引，三条运行必须落在不同槽位。
		{ID: "run-ok", AutomationID: "auto-1", TenantID: 11, Status: types.AutomationRunSucceeded,
			ScheduledAt: now.Add(-1 * time.Hour), TriggerKind: "scheduled",
			CreatedAt: now.Add(-1 * time.Hour), ExecutionDurationMS: 1234},
		{ID: "run-fail", AutomationID: "auto-1", TenantID: 11, Status: types.AutomationRunFailed,
			ScheduledAt: now.Add(-2 * time.Hour), TriggerKind: "scheduled",
			CreatedAt: now.Add(-2 * time.Hour), Error: "internal error at /srv/secret/path.sql"},
		{ID: "run-old", AutomationID: "auto-1", TenantID: 11, Status: types.AutomationRunSucceeded,
			ScheduledAt: now.AddDate(0, 0, -30), TriggerKind: "scheduled",
			CreatedAt: now.AddDate(0, 0, -30)},
	}
	for _, run := range runs {
		require.NoError(t, db.Create(run).Error)
	}

	summary, err := svc.AISeatActivity(context.Background(), companyScope(), "ai:ai_automation:auto-1")
	require.NoError(t, err)
	assert.Equal(t, types.OfficeSeatKindAIAutomation, summary.SeatKind)
	assert.Equal(t, 1, summary.SuccessCount, "30 天前的那次不在近 7 日窗口内")
	assert.Equal(t, 1, summary.FailedCount)

	payload, err := json.Marshal(summary)
	require.NoError(t, err)
	text := string(payload)
	for _, forbidden := range []string{
		"AUTOMATION-INSTRUCTION-TEXT", "/srv/secret/path.sql", "internal error",
		"description", "error", "answer", "session_id",
	} {
		assert.NotContains(t, text, forbidden, "自动化摘要不得泄露 %q", forbidden)
	}
	// 耗时是可公开元数据，应在其中。
	assert.Contains(t, text, "\"duration_ms\":1234")
}

func TestAISeatActivityMapsFailureWithoutOriginalError(t *testing.T) {
	// 纯映射层单测：任何内部状态都只能映射到白名单枚举。
	cases := map[string]types.OfficeAIOutcome{
		"succeeded":         types.OfficeAIOutcomeSuccess,
		"failed":            types.OfficeAIOutcomeFailed,
		"cancelled":         types.OfficeAIOutcomeCancelled,
		"timeout":           types.OfficeAIOutcomeTimeout,
		"queued":            types.OfficeAIOutcomePending,
		"awaiting_approval": types.OfficeAIOutcomePending,
		"running":           types.OfficeAIOutcomeRunning,
		"":                  types.OfficeAIOutcomeUnknown,
		"some-internal":     types.OfficeAIOutcomeUnknown,
	}
	for status, expected := range cases {
		got := aiOutcomeFor(&OfficeAIRunEvent{Status: status})
		assert.Equal(t, expected, got, "status=%q", status)
	}
	// 运行中优先于状态。
	assert.Equal(t, types.OfficeAIOutcomeRunning,
		aiOutcomeFor(&OfficeAIRunEvent{Status: "failed", Running: true}))
}

func TestParseAISeatUserID(t *testing.T) {
	kind, entity, ok := parseAISeatUserID("ai:ai_agent:abc")
	assert.True(t, ok)
	assert.Equal(t, types.OfficeSeatKindAIAgent, kind)
	assert.Equal(t, "abc", entity)

	kind, entity, ok = parseAISeatUserID("ai:ai_automation:xyz")
	assert.True(t, ok)
	assert.Equal(t, types.OfficeSeatKindAIAutomation, kind)
	assert.Equal(t, "xyz", entity)

	for _, bad := range []string{"", "abc", "ai:", "ai:ai_agent", "ai:ai_agent:", "ai:human:u1", "user:1"} {
		_, _, ok := parseAISeatUserID(bad)
		assert.False(t, ok, "不应接受 %q", bad)
	}
}
