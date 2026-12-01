package service

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务184/185 复核返工 P1-3：跨部门兼任员工（PRD A50）在多个租户各有一行
// 成员资格。公司管理员从管理面保存时必须精确命中「列表里那一行」，
// 不能依赖未排序的查询顺序，否则刷新后字段回弹。
func TestMemberProfileUpdatesExplicitTargetDepartmentForConcurrentMember(t *testing.T) {
	svc, db, _ := newMemberProfileHarness(t)
	// 兼任：concurrent 同时在研发部(2)与市场部(3)活跃。
	for _, member := range []*types.TenantMember{
		{UserID: "concurrent", TenantID: 2, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
		{UserID: "concurrent", TenantID: 3, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
	} {
		require.NoError(t, db.Create(member).Error)
	}

	title := "市场部专属岗位"
	seat := 21
	targetTenant := uint64(3)
	updated, err := svc.UpdateProfile(
		memberProfileContext(1, "root-admin", types.TenantRoleOwner),
		"concurrent", 1,
		types.MemberProfileUpdate{JobTitle: &title, SeatIndex: &seat, TargetTenantID: &targetTenant},
	)
	require.NoError(t, err)
	assert.Equal(t, uint64(3), updated.TenantID, "must update the explicitly targeted membership")
	assert.Equal(t, title, updated.JobTitle)

	var inDept, inMarket types.TenantMember
	require.NoError(t, db.Where("user_id = ? AND tenant_id = ?", "concurrent", 2).First(&inDept).Error)
	require.NoError(t, db.Where("user_id = ? AND tenant_id = ?", "concurrent", 3).First(&inMarket).Error)
	assert.Equal(t, title, inMarket.JobTitle, "targeted department row must be updated")
	assert.Equal(t, seat, inMarket.SeatIndex)
	assert.Empty(t, inDept.JobTitle, "the other concurrent membership must stay untouched")
	assert.Zero(t, inDept.SeatIndex)
}

// 未显式指定目标空间时，回退分支必须确定性取 tenant_id 最小的活跃行。
func TestMemberProfileFallbackIsDeterministicWithoutTarget(t *testing.T) {
	svc, db, _ := newMemberProfileHarness(t)
	for _, member := range []*types.TenantMember{
		{UserID: "concurrent", TenantID: 3, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
		{UserID: "concurrent", TenantID: 2, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
	} {
		require.NoError(t, db.Create(member).Error)
	}
	title := "回退岗位"
	updated, err := svc.UpdateProfile(
		memberProfileContext(1, "root-admin", types.TenantRoleOwner),
		"concurrent", 1,
		types.MemberProfileUpdate{JobTitle: &title},
	)
	require.NoError(t, err)
	assert.Equal(t, uint64(2), updated.TenantID, "fallback must pick the lowest tenant_id deterministically")
}

// 部门管理员不能借 target_tenant_id 越权改他部门成员行。
func TestMemberProfileDepartmentAdminCannotTargetOtherDepartment(t *testing.T) {
	svc, db, _ := newMemberProfileHarness(t)
	for _, member := range []*types.TenantMember{
		{UserID: "concurrent", TenantID: 2, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
		{UserID: "concurrent", TenantID: 3, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
	} {
		require.NoError(t, db.Create(member).Error)
	}
	title := "越权岗位"
	otherDept := uint64(3)
	_, err := svc.UpdateProfile(
		memberProfileContext(2, "dept-admin", types.TenantRoleAdmin),
		"concurrent", 2,
		types.MemberProfileUpdate{JobTitle: &title, TargetTenantID: &otherDept},
	)
	requireForbidden(t, err)

	var inMarket types.TenantMember
	require.NoError(t, db.Where("user_id = ? AND tenant_id = ?", "concurrent", 3).First(&inMarket).Error)
	assert.Empty(t, inMarket.JobTitle, "cross-department target must not be written")
}

// 公司管理员指定一个不属于本公司的空间必须 403。
func TestMemberProfileRejectsForeignTargetTenant(t *testing.T) {
	svc, _, _ := newMemberProfileHarness(t)
	foreign := uint64(99)
	title := "跨公司"
	_, err := svc.UpdateProfile(
		memberProfileContext(1, "root-admin", types.TenantRoleOwner),
		"employee", 1,
		types.MemberProfileUpdate{JobTitle: &title, TargetTenantID: &foreign},
	)
	requireForbidden(t, err)
}
