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

func newAIActivityHarness(t *testing.T) (*OfficeCollaborationService, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.CustomAgent{}, &types.Automation{}, &types.AutomationRun{}, &types.AgentTrajectory{},
	))

	root := &types.Tenant{ID: 1, Name: "风帆科技", Status: "active"}
	dept := &types.Tenant{ID: 11, Name: "研发部", Status: "active", ParentID: func() *uint64 { v := uint64(1); return &v }()}
	other := &types.Tenant{ID: 12, Name: "市场部", Status: "active", ParentID: func() *uint64 { v := uint64(1); return &v }()}

	svc := &OfficeCollaborationService{
		presence: NewTeamPresenceAggregatorForContainer(),
		tenants: &aiActivityTenantStub{
			tenants: map[uint64]*types.Tenant{1: root, 11: dept, 12: other},
			child:   []*types.Tenant{dept, other},
		},
	}
	svc.WithOfficeAISeatReader(NewOfficeAISeatReaderForContainer(db))
	svc.WithOfficeAIRunSummaryReader(NewOfficeAIRunSummaryReaderForContainer(db))
	return svc, db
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
	requireForbidden(t, err)

	// 不存在的实体 → 403（不区分「不存在/无权」，避免枚举）。
	_, err = svc.AISeatActivity(context.Background(), companyScope(), "ai:ai_agent:nope")
	requireForbidden(t, err)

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
	requireForbidden(t, err)
	// 本部门的可见。
	summary, err := svc.AISeatActivity(context.Background(), deptScope(11), "ai:ai_agent:agent-11")
	require.NoError(t, err)
	assert.Equal(t, "agent-11", summary.EntityID)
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
