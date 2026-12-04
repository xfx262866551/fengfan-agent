package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type orgOfficeNotifierStub struct {
	calls []string
}

func (s *orgOfficeNotifierStub) NotifyOrgChanged(companyTenantID uint64, reason string) {
	s.calls = append(s.calls, reason)
}

func TestUpdateDepartmentOfficeProfile(t *testing.T) {
	svc, _, db := newOrgHarness(t, true)
	notifier := &orgOfficeNotifierStub{}
	svc.(*orgStructureService).SetOrgChangeNotifier(notifier)

	name := "研发与平台部"
	floor := 3
	updated, err := svc.UpdateDepartment(context.Background(), orgAdminCaller(), 2, types.DepartmentOfficeUpdate{
		Name: &name,
		OfficeConfig: &types.TenantOfficeConfig{
			ZoneColor: "#12AbEf", FloorNo: floor, SortOrder: 7, ZoneStyle: "modern_glass",
		},
	})
	require.NoError(t, err)
	assert.Equal(t, name, updated.Name)
	require.NotNil(t, updated.OfficeConfig)
	assert.Equal(t, floor, updated.OfficeConfig.FloorNo)
	assert.Equal(t, 7, updated.OfficeConfig.SortOrder)
	assert.Equal(t, []string{"department.updated:2"}, notifier.calls)

	var persisted types.Tenant
	require.NoError(t, db.First(&persisted, 2).Error)
	assert.Equal(t, name, persisted.Name)
	require.NotNil(t, persisted.OfficeConfig)
	assert.Equal(t, "#12AbEf", persisted.OfficeConfig.ZoneColor)

	audit := svc.(*orgStructureService).audit.(*stubAuditService)
	require.NotEmpty(t, audit.entries)
	assert.Equal(t, types.AuditActionDepartmentUpdated, audit.entries[len(audit.entries)-1].Action)
}

func TestUpdateDepartmentOfficeProfileRejectsNonCompanyAdmin(t *testing.T) {
	svc, _, _ := newOrgHarness(t, true)
	name := "非法改名"
	_, err := svc.UpdateDepartment(context.Background(), orgEmployeeCaller(), 2, types.DepartmentOfficeUpdate{Name: &name})
	requireForbidden(t, err)
}

func TestUpdateDepartmentOfficeProfileValidatesSpace(t *testing.T) {
	svc, _, _ := newOrgHarness(t, true)
	badColor := &types.TenantOfficeConfig{ZoneColor: "red", FloorNo: 1}
	_, err := svc.UpdateDepartment(context.Background(), orgAdminCaller(), 2, types.DepartmentOfficeUpdate{OfficeConfig: badColor})
	require.Error(t, err)

	badFloor := &types.TenantOfficeConfig{ZoneColor: "#112233", FloorNo: 21}
	_, err = svc.UpdateDepartment(context.Background(), orgAdminCaller(), 2, types.DepartmentOfficeUpdate{OfficeConfig: badFloor})
	require.Error(t, err)
}

func TestUpdateDepartmentOfficeProfileRejectsDuplicateName(t *testing.T) {
	svc, _, db := newOrgHarness(t, true)
	require.NoError(t, db.Create(&types.Tenant{ID: 3, Name: "市场部", ParentID: func() *uint64 { v := uint64(1); return &v }()}).Error)
	name := "市场部"
	_, err := svc.UpdateDepartment(context.Background(), orgAdminCaller(), 2, types.DepartmentOfficeUpdate{Name: &name})
	require.Error(t, err)
}

func TestListDepartmentsExposesOfficeConfigAndSeventhRoomAutoOverflowsTo2F(t *testing.T) {
	svc, _, db := newOrgHarness(t, true)
	ctx := context.Background()

	// Seed an older high-ID department (simulating seed IDs 11, 12) with nil OfficeConfig.
	parentID := uint64(1)
	require.NoError(t, db.Create(&types.Tenant{
		ID: 12, Name: "市场部", Status: types.DepartmentStatusActive, ParentID: &parentID,
	}).Error)

	// Root HQ (1) + Dept 2 + Dept 12 = 3 active rooms on 1F. Create 3 more to fill 1F (total 6 on 1F),
	// then create the 7th room — it MUST land on 2F with SortOrder > 12 so existing 1F rooms never get evicted!
	for _, nm := range []string{"产品部", "设计部", "运营部", "第七事业部"} {
		created, err := svc.CreateDepartment(ctx, orgAdminCaller(), nm)
		require.NoError(t, err)
		require.NotNil(t, created.OfficeConfig)
	}

	// Update color & style on root HQ (ID=1) while preserving brand fields, and update floor/style on Dept 2.
	require.NoError(t, db.Model(&types.Tenant{}).Where("id = ?", 1).Updates(&types.Tenant{
		OfficeConfig: &types.TenantOfficeConfig{
			BrandSlogan: "风帆领航", AccentColor: "#2563EB", ThemePreset: "modern_blue",
		},
	}).Error)
	_, err := svc.UpdateDepartment(ctx, orgAdminCaller(), 1, types.DepartmentOfficeUpdate{
		OfficeConfig: &types.TenantOfficeConfig{
			ZoneColor: "#EC8282", FloorNo: 1, SortOrder: 0, ZoneStyle: "executive_oak",
		},
	})
	require.NoError(t, err)
	var rootAfter types.Tenant
	require.NoError(t, db.First(&rootAfter, 1).Error)
	require.NotNil(t, rootAfter.OfficeConfig)
	assert.Equal(t, "风帆领航", rootAfter.OfficeConfig.BrandSlogan)
	assert.Equal(t, "#EC8282", rootAfter.OfficeConfig.ZoneColor)
	assert.Equal(t, "executive_oak", rootAfter.OfficeConfig.ZoneStyle)

	_, err = svc.UpdateDepartment(ctx, orgAdminCaller(), 2, types.DepartmentOfficeUpdate{
		OfficeConfig: &types.TenantOfficeConfig{
			ZoneColor: "#5FC29B", FloorNo: 2, SortOrder: 0, ZoneStyle: "tech_lab",
		},
	})
	require.NoError(t, err)

	list, err := svc.ListDepartments(ctx)
	require.NoError(t, err)
	byName := map[string]*types.DepartmentSummary{}
	for _, d := range list {
		byName[d.Name] = d
	}

	require.NotNil(t, byName["第七事业部"])
	require.NotNil(t, byName["第七事业部"].OfficeConfig)
	assert.Equal(t, 2, byName["第七事业部"].OfficeConfig.FloorNo, "7th room must auto-assign to 2F without evicting 1F rooms")
	assert.Greater(t, byName["第七事业部"].OfficeConfig.SortOrder, 12, "newly created room must sort after existing high-ID seed rooms")

	// Dept 2 in harness is named "研发部"
	var dept2 *types.DepartmentSummary
	for _, d := range list {
		if d.ID == 2 {
			dept2 = d
		}
	}
	require.NotNil(t, dept2)
	require.NotNil(t, dept2.OfficeConfig)
	assert.Equal(t, "#5FC29B", dept2.OfficeConfig.ZoneColor)
	assert.Equal(t, 2, dept2.OfficeConfig.FloorNo)
	assert.Equal(t, 0, dept2.OfficeConfig.SortOrder)
	assert.Equal(t, "tech_lab", dept2.OfficeConfig.ZoneStyle)
}
