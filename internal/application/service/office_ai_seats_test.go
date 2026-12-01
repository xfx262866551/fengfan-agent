package service

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func newOfficeAISeatsHarness(t *testing.T) (*OfficeAISeatService, *gorm.DB, *stubAuditService) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Tenant{}, &types.TenantMember{}, &types.CustomAgent{}, &types.Automation{}))
	rootID := uint64(1)
	require.NoError(t, db.Create(&types.Tenant{ID: 1, Name: "公司"}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 2, Name: "研发部", ParentID: &rootID}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 3, Name: "市场部", ParentID: &rootID}).Error)
	for _, member := range []*types.TenantMember{
		{UserID: "root-admin", TenantID: 1, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive},
		{UserID: "dept-admin", TenantID: 2, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
		{UserID: "employee", TenantID: 2, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
	} {
		require.NoError(t, db.Create(member).Error)
	}
	for _, agent := range []*types.CustomAgent{
		{ID: "shared", TenantID: 2, Name: "共享助手", Visibility: types.AgentVisibilityDepartment},
		{ID: "private", TenantID: 2, Name: "私人助手", Visibility: types.AgentVisibilityPrivate},
		{ID: "builtin", TenantID: 2, Name: "内置助手", Visibility: types.AgentVisibilityDepartment, IsBuiltin: true},
		{ID: "other", TenantID: 3, Name: "他部门助手", Visibility: types.AgentVisibilityDepartment},
	} {
		require.NoError(t, db.Create(agent).Error)
	}
	require.NoError(t, db.Create(&types.Automation{ID: "auto-own", TenantID: 2, Name: "部门日报", Enabled: true}).Error)
	require.NoError(t, db.Create(&types.Automation{ID: "auto-disabled", TenantID: 2, Name: "停用日报", Enabled: true}).Error)
	require.NoError(t, db.Model(&types.Automation{}).Where("id = ?", "auto-disabled").Update("enabled", false).Error)
	require.NoError(t, db.Create(&types.Automation{ID: "auto-other", TenantID: 3, Name: "他部门日报", Enabled: true}).Error)

	audit := &stubAuditService{}
	members := NewTenantMemberService(repository.NewTenantMemberRepository(db), audit, nil, nil)
	scope := NewOfficeCollaborationServiceForContainer(NewTeamPresenceAggregatorForContainer(), members, nil, repository.NewTenantRepository(db), audit)
	svc := NewOfficeAISeatServiceForContainer(db, scope, audit)
	return svc, db, audit
}

func officeAISeatContext(tenantID uint64, userID string, role types.TenantRole) context.Context {
	return types.WithCaller(context.Background(), types.Caller{TenantID: tenantID, UserID: userID, Role: role})
}

func TestOfficeAISeatsGetWhitelistAndScope(t *testing.T) {
	svc, _, _ := newOfficeAISeatsHarness(t)
	rootCtx := officeAISeatContext(1, "root-admin", types.TenantRoleOwner)
	_, err := svc.GetAISeats(rootCtx, 1, 0)
	require.Error(t, err)
	var appErr *apperrors.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, 400, appErr.HTTPCode)

	options, err := svc.GetAISeats(rootCtx, 1, 2)
	require.NoError(t, err)
	require.Len(t, options.Agents, 1)
	assert.Equal(t, "shared", options.Agents[0].ID)
	require.Len(t, options.Automations, 1)
	assert.Equal(t, "auto-own", options.Automations[0].ID)
	payload, err := json.Marshal(options)
	require.NoError(t, err)
	assert.NotContains(t, string(payload), "instruction")
	assert.NotContains(t, string(payload), "prompt")
	assert.NotContains(t, string(payload), "webhook")

	_, err = svc.GetAISeats(officeAISeatContext(2, "dept-admin", types.TenantRoleAdmin), 2, 3)
	assert.ErrorIs(t, err, ErrOfficeForbidden)
	_, err = svc.GetAISeats(officeAISeatContext(2, "employee", types.TenantRoleContributor), 2, 2)
	requireForbidden(t, err)
}

func TestOfficeAISeatsUpdateTransactionAuditAndNotify(t *testing.T) {
	svc, db, audit := newOfficeAISeatsHarness(t)
	notifier := &orgOfficeNotifierStub{}
	svc.SetOrgChangeNotifier(notifier)
	require.NoError(t, db.Model(&types.CustomAgent{}).Where("id = ?", "shared").Update("office_seat_enabled", false).Error)
	require.NoError(t, db.Model(&types.CustomAgent{}).Where("id = ?", "private").Update("office_seat_enabled", true).Error)

	options, err := svc.UpdateAISeats(officeAISeatContext(1, "root-admin", types.TenantRoleOwner), 1, 2,
		types.OfficeAISeatUpdate{AgentIDs: []string{"shared"}, AutomationIDs: []string{"auto-own"}})
	require.NoError(t, err)
	assert.True(t, options.Agents[0].OfficeSeatEnabled)
	assert.True(t, options.Automations[0].OfficeSeatEnabled)
	var shared, private types.CustomAgent
	require.NoError(t, db.Where("id = ?", "shared").First(&shared).Error)
	require.NoError(t, db.Where("id = ?", "private").First(&private).Error)
	assert.True(t, shared.OfficeSeatEnabled)
	assert.False(t, private.OfficeSeatEnabled, "unselected entities in the department must be cleared")
	require.NotEmpty(t, audit.entries)
	assert.Equal(t, types.AuditActionOfficeAISeatUpdated, audit.entries[len(audit.entries)-1].Action)
	assert.Equal(t, []string{"office.ai_seat_updated"}, notifier.calls)
}

func TestOfficeAISeatsRejectPrivateBuiltinCrossDepartmentAndRollback(t *testing.T) {
	for _, invalidID := range []string{"private", "builtin", "other"} {
		t.Run(invalidID, func(t *testing.T) {
			svc, db, audit := newOfficeAISeatsHarness(t)
			require.NoError(t, db.Model(&types.CustomAgent{}).Where("id = ?", "shared").Update("office_seat_enabled", true).Error)
			_, err := svc.UpdateAISeats(officeAISeatContext(1, "root-admin", types.TenantRoleOwner), 1, 2,
				types.OfficeAISeatUpdate{AgentIDs: []string{"shared", invalidID}})
			requireForbidden(t, err)
			var shared types.CustomAgent
			require.NoError(t, db.Where("id = ?", "shared").First(&shared).Error)
			assert.True(t, shared.OfficeSeatEnabled, "failed transaction must not clear prior selections")
			assert.Empty(t, audit.entries)
		})
	}
}

func TestOfficeAISeatsRejectCrossDepartmentAutomationAndMaxEight(t *testing.T) {
	svc, _, _ := newOfficeAISeatsHarness(t)
	ctx := officeAISeatContext(1, "root-admin", types.TenantRoleOwner)
	_, err := svc.UpdateAISeats(ctx, 1, 2, types.OfficeAISeatUpdate{AutomationIDs: []string{"auto-other"}})
	requireForbidden(t, err)
	_, err = svc.UpdateAISeats(ctx, 1, 2, types.OfficeAISeatUpdate{AutomationIDs: []string{"auto-disabled"}})
	requireForbidden(t, err)
	assert.Contains(t, err.Error(), "已启用", "disabled automations must not be published as AI seats")

	ids := make([]string, 0, 9)
	for i := 0; i < 9; i++ {
		ids = append(ids, fmt.Sprintf("agent-%d", i))
	}
	_, err = svc.UpdateAISeats(ctx, 1, 2, types.OfficeAISeatUpdate{AgentIDs: ids})
	require.Error(t, err)
	var appErr *apperrors.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, 400, appErr.HTTPCode)
}
