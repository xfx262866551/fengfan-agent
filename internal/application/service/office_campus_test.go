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
)

type officeAISeatStub struct {
	seats []*OfficeAISeatProjection
}

func (s *officeAISeatStub) ListOfficeAISeats(_ context.Context, tenantIDs []uint64) ([]*OfficeAISeatProjection, error) {
	allowed := make(map[uint64]struct{}, len(tenantIDs))
	for _, id := range tenantIDs {
		allowed[id] = struct{}{}
	}
	out := make([]*OfficeAISeatProjection, 0, len(s.seats))
	for _, seat := range s.seats {
		if _, ok := allowed[seat.TenantID]; ok {
			out = append(out, seat)
		}
	}
	return out, nil
}

func TestOfficePresenceCampusBrandZonesAndAISeats(t *testing.T) {
	svc, presence, members, tenants, _ := officeHarness(t)
	root := uint64(1)
	tenants.byID[1].OfficeConfig = &types.TenantOfficeConfig{
		BrandLogoURL:  "/api/v1/tenants/1/office/brand/logo/test",
		BrandLogoFile: types.ResourceScheme + strings.Repeat("a", types.ResourceHandleLength),
		BrandSlogan:   "让知识触手可及", AccentColor: "#123456", ThemePreset: "modern_blue",
	}
	tenants.byID[11].OfficeConfig = &types.TenantOfficeConfig{ZoneColor: "#112233", FloorNo: 2, SortOrder: 3}
	tenants.byID[13] = &types.Tenant{ID: 13, Name: "空部门", Status: "active", ParentID: &root}
	tenants.children[1] = append(tenants.children[1], tenants.byID[13])
	tenants.byID[14] = &types.Tenant{ID: 14, Name: "停用部门", Status: "disabled", ParentID: &root}
	tenants.children[1] = append(tenants.children[1], tenants.byID[14])
	members.byTenant[11][1].JobTitle = "高级后端工程师"
	members.byTenant[11][1].JobCategory = types.JobCategoryEngineering
	members.byTenant[11][1].SeatIndex = 7
	svc.WithOfficeAISeatReader(&officeAISeatStub{seats: []*OfficeAISeatProjection{
		{EntityID: "agent-1", TenantID: 11, SeatKind: types.OfficeSeatKindAIAgent, Name: "共享助手", Status: types.OfficeStatusDrafting, ScreenBadge: "AI 执行中", TopicLabel: "共享智能体正在推进任务", SeatIndex: 1001},
		{EntityID: "automation-1", TenantID: 12, SeatKind: types.OfficeSeatKindAIAutomation, Name: "日报自动化", Status: types.OfficeStatusIdle, ScreenBadge: "自动化待命", TopicLabel: "部门定时自动化", SeatIndex: 1001},
		{EntityID: "disabled-agent", TenantID: 14, SeatKind: types.OfficeSeatKindAIAgent, Name: "停用部门助手", Status: types.OfficeStatusIdle},
	}})
	presence.TouchUserActivity(11, "u-lisi")

	ctx := officeCaller(1, "u-root-owner", types.TenantRoleOwner)
	scope, err := svc.ResolveScope(ctx, 1, 0)
	require.NoError(t, err)
	snapshot, err := svc.Presence(ctx, scope)
	require.NoError(t, err)
	require.NotNil(t, snapshot.CompanyBrand)
	assert.Equal(t, "让知识触手可及", snapshot.CompanyBrand.Slogan)
	assert.Equal(t, "#123456", snapshot.CompanyBrand.AccentColor)
	assert.Equal(t, "/api/v1/tenants/1/office/brand/logo/"+strings.Repeat("a", types.ResourceHandleLength), snapshot.CompanyBrand.LogoURL)

	deptCtx := officeCaller(11, "u-dept-admin", types.TenantRoleAdmin)
	deptScope, err := svc.ResolveScope(deptCtx, 11, 0)
	require.NoError(t, err)
	deptSnapshot, err := svc.Presence(deptCtx, deptScope)
	require.NoError(t, err)
	require.NotNil(t, deptSnapshot.CompanyBrand)
	assert.Equal(t, "/api/v1/tenants/11/office/brand/logo/"+strings.Repeat("a", types.ResourceHandleLength), deptSnapshot.CompanyBrand.LogoURL)

	zoneIDs := make(map[uint64]bool)
	for _, zone := range snapshot.Zones {
		zoneIDs[zone.TenantID] = true
	}
	assert.True(t, zoneIDs[1], "HQ zone must be present")
	assert.True(t, zoneIDs[13], "zero-member active department must be present")
	assert.False(t, zoneIDs[14], "disabled department must be absent")

	var lisi *types.PresenceItem
	aiCount := 0
	for _, item := range snapshot.Items {
		if item.UserID == "u-lisi" {
			lisi = item
		}
		if item.SeatKind != types.OfficeSeatKindHuman {
			aiCount++
		}
	}
	require.NotNil(t, lisi)
	assert.Equal(t, "高级后端工程师", lisi.JobTitle)
	assert.Equal(t, types.JobCategoryEngineering, lisi.JobCategory)
	assert.Equal(t, 7, lisi.SeatIndex)
	assert.Equal(t, types.OfficeOnlineIdle, lisi.OnlineState)
	assert.Equal(t, 2, aiCount, "only active-department AI seats may appear")

	payload, err := json.Marshal(snapshot)
	require.NoError(t, err)
	for _, forbidden := range []string{"system_prompt", "personal_kb_name", "answer", "prompt"} {
		assert.NotContains(t, string(payload), forbidden)
	}
}

func TestOfficePresenceOnlineIdleOfflineAndWorking(t *testing.T) {
	svc, presence, _, _, _ := officeHarness(t)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	presence.now = func() time.Time { return now }
	presence.TouchUserActivity(11, "u-lisi")

	ctx := officeCaller(11, "u-dept-admin", types.TenantRoleAdmin)
	scope, err := svc.ResolveScope(ctx, 11, 0)
	require.NoError(t, err)
	snapshot, err := svc.Presence(ctx, scope)
	require.NoError(t, err)
	for _, item := range snapshot.Items {
		if item.UserID == "u-lisi" {
			assert.Equal(t, types.OfficeOnlineIdle, item.OnlineState)
		}
	}

	now = now.Add(11 * time.Minute)
	snapshot, err = svc.Presence(ctx, scope)
	require.NoError(t, err)
	for _, item := range snapshot.Items {
		if item.UserID == "u-lisi" {
			assert.Equal(t, types.OfficeOnlineOffline, item.OnlineState)
		}
	}

	presence.Report(context.Background(), types.OfficePresenceReport{
		UserID: "u-lisi", TenantID: 11, Kind: types.PresenceEventDraftStart, Topic: "季度报告", At: now,
	})
	snapshot, err = svc.Presence(ctx, scope)
	require.NoError(t, err)
	for _, item := range snapshot.Items {
		if item.UserID == "u-lisi" {
			assert.Equal(t, types.OfficeOnlineWorking, item.OnlineState)
		}
	}
}

func TestOfficeOrgVersionMonotonicAndSelfScopeNoAISeats(t *testing.T) {
	svc, presence, _, _, _ := officeHarness(t)
	svc.WithOfficeAISeatReader(&officeAISeatStub{seats: []*OfficeAISeatProjection{
		{EntityID: "agent-1", TenantID: 11, SeatKind: types.OfficeSeatKindAIAgent, Name: "共享助手", Status: types.OfficeStatusIdle},
	}})
	presence.NotifyOrgChanged(1, "test")
	presence.NotifyOrgChanged(1, "test-2")
	assert.Equal(t, uint64(2), presence.OrgVersion())

	ctx := officeCaller(11, "u-lisi", types.TenantRoleViewer)
	scope, err := svc.ResolveScope(ctx, 11, 0)
	require.NoError(t, err)
	snapshot, err := svc.Presence(ctx, scope)
	require.NoError(t, err)
	assert.Equal(t, uint64(2), snapshot.OrgVersion)
	// 任务190/A101（决策 1 方案 A）：员工视图从「仅本人」升级为「本部门同僚 +
	// 本部门共享 AI 工位」。harness 里的 agent-1 属于租户 11，因此会出现一条
	// ai_agent 席位——这正是新增的白名单态势，不再断言"恰好 1 条真人"。
	require.NotEmpty(t, snapshot.Items, "员工必须至少看到自己的工位")
	seenSelf := false
	sawDeptAISeat := false
	for _, item := range snapshot.Items {
		if item.UserID == "u-lisi" {
			seenSelf = true
			assert.Equal(t, types.OfficeSeatKindHuman, item.SeatKind)
		}
		if item.SeatKind == types.OfficeSeatKindAIAgent {
			sawDeptAISeat = true
		}
	}
	assert.True(t, seenSelf, "本人必须出现在自己的视图里")
	assert.True(t, sawDeptAISeat, "员工应能看到本部门共享 AI 工位（决策 1）")
}

func TestOfficeActivityTouchThrottlesPerUser(t *testing.T) {
	agg := NewTeamPresenceAggregatorForContainer()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	agg.now = func() time.Time { return now }
	agg.TouchUserActivity(11, "u-1")
	first := agg.lastSeen[presenceKey(11, "u-1")]
	require.False(t, first.IsZero())

	now = now.Add(30 * time.Second)
	agg.TouchUserActivity(11, "u-1")
	assert.Equal(t, first, agg.lastSeen[presenceKey(11, "u-1")], "30s touch must be throttled")

	now = now.Add(31 * time.Second)
	agg.TouchUserActivity(11, "u-1")
	assert.True(t, agg.lastSeen[presenceKey(11, "u-1")].After(first), "61s touch must refresh")
}
