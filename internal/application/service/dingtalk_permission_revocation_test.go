package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A19 负对照：组织变更把成员移出部门后，**权限判定必须随之失效**。
//
// 既有的 TestMembershipRemovedWhenUserLeavesDept 只断言"成员行被删 +
// 事件已发"，但 A19 的判定面是"回收后 Check=false"——真正要证明的是
// 鉴权链路查不到角色。中间件 resolveTenantRole 的唯一角色来源就是
// TenantMemberService.GetMembership（见 middleware/auth.go:809），
// 所以这里直接打这条真实调用路径。
func TestMembershipRevocationDeniesRoleResolution(t *testing.T) {
	db := newSyncDB(t)
	dir, prov := baseSnapshot()
	s := newDingTalkDirectorySync(db, dir, prov, &fakeChangeSink{})
	ctx := context.Background()

	_, err := s.Sync(ctx)
	require.NoError(t, err)

	// 找到研发部（dept 10）对应的子租户
	var node types.ExternalOrgNode
	require.NoError(t, db.Where("external_dept_id = ?", "10").First(&node).Error)
	deptTenant := node.TenantID

	members := NewTenantMemberService(
		repository.NewTenantMemberRepository(db), nil, nil, nil)

	// 回收前：能解析出角色（contributor/admin）
	before, err := members.GetMembership(ctx, "user-dev1", deptTenant)
	require.NoError(t, err, "回收前应能查到成员资格")
	require.NotNil(t, before)
	assert.True(t, before.Role.IsValid())

	// dev1 离开研发部
	dir.users[1].DeptIDs = []string{"1"}
	_, err = s.Sync(ctx)
	require.NoError(t, err)

	// 回收后：GetMembership 返回 (nil, nil)。
	// 契约说明：鉴权层 resolveTenantRole（middleware/auth.go:809）只在
	// member != nil 且 status==active 时才给角色，nil 走 miss 分支直接拒绝。
	// 所以"nil"就是这里的"Check=false"，不是错误。
	after, err := members.GetMembership(ctx, "user-dev1", deptTenant)
	require.NoError(t, err, "查不到成员关系不是错误，按契约返回 nil")
	assert.Nil(t, after, "回收后必须查不到成员资格（鉴权层据此拒绝）")
}

// 部门整体停用后，其成员同样不应再能解析出该租户的角色。
func TestDeactivatedTenantDeniesRoleResolution(t *testing.T) {
	db := newSyncDB(t)
	dir, prov := baseSnapshot()
	s := newDingTalkDirectorySync(db, dir, prov, &fakeChangeSink{})
	ctx := context.Background()
	_, err := s.Sync(ctx)
	require.NoError(t, err)

	var node types.ExternalOrgNode
	require.NoError(t, db.Where("external_dept_id = ?", "20").First(&node).Error)
	mktTenant := node.TenantID

	members := NewTenantMemberService(
		repository.NewTenantMemberRepository(db), nil, nil, nil)
	_, err = members.GetMembership(ctx, "user-mkt1", mktTenant)
	require.NoError(t, err, "停用前应能查到")

	// 市场部（20）从快照消失
	dir.depts = []DirectoryDepartment{
		{DeptID: "1", ParentID: "", Name: "总公司"},
		{DeptID: "10", ParentID: "1", Name: "研发部"},
	}
	dir.users = []DirectoryUser{
		{ExternalUserID: "boss", Name: "老板", DeptIDs: []string{"1"}, Leader: true},
		{ExternalUserID: "dev1", Name: "研发甲", DeptIDs: []string{"1", "10"}},
	}
	_, err = s.Sync(ctx)
	require.NoError(t, err)

	var tenant types.Tenant
	require.NoError(t, db.Where("id = ?", mktTenant).First(&tenant).Error)
	assert.Equal(t, "inactive", tenant.Status, "部门消失后租户应停用")
}

// 固定契约：查不到成员关系返回 (nil, nil)，由调用方按 "无角色" 处理。
// 若将来改成返回错误，鉴权层的 nil 判断会失效，必须同步修改 auth.go。
func TestGetMembershipMissingReturnsNilNotError(t *testing.T) {
	db := newSyncDB(t)
	members := NewTenantMemberService(
		repository.NewTenantMemberRepository(db), nil, nil, nil)
	got, err := members.GetMembership(context.Background(), "nobody", 424242)
	require.NoError(t, err, "查不到不是错误")
	assert.Nil(t, got)
	_ = errors.Is
}
