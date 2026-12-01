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
