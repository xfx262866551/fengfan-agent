package service

import (
	"context"
	"strconv"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// fakeDirectory 可配置的目录快照。
type fakeDirectory struct {
	depts []DirectoryDepartment
	users []DirectoryUser
}

func (f *fakeDirectory) FetchDepartments(ctx context.Context) ([]DirectoryDepartment, error) {
	return f.depts, nil
}

func (f *fakeDirectory) FetchUsers(ctx context.Context) ([]DirectoryUser, error) {
	return f.users, nil
}

type fakeProvisioner struct {
	ids   map[string]string // external → user id
	count int
}

func (p *fakeProvisioner) ProvisionUser(ctx context.Context, source, externalUserID, displayName string) (string, bool, error) {
	if id, ok := p.ids[externalUserID]; ok {
		return id, false, nil
	}
	p.count++
	id := "user-" + externalUserID
	p.ids[externalUserID] = id
	return id, true, nil
}

type fakeChangeSink struct {
	added, removed, deactivated []string // "tenant|user" / "tenant"
}

func (s *fakeChangeSink) UserAddedToTenant(ctx context.Context, tenantID uint64, userID string) error {
	s.added = append(s.added, fmtTuple(tenantID, userID))
	return nil
}

func (s *fakeChangeSink) UserRemovedFromTenant(ctx context.Context, tenantID uint64, userID string) error {
	s.removed = append(s.removed, fmtTuple(tenantID, userID))
	return nil
}

func (s *fakeChangeSink) TenantDeactivated(ctx context.Context, tenantID uint64) error {
	s.deactivated = append(s.deactivated, fmtTuple(tenantID, ""))
	return nil
}

func fmtTuple(tenantID uint64, userID string) string {
	return strconv.FormatUint(tenantID, 10) + "|" + userID
}

func newSyncDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.Tenant{}, &types.TenantMember{},
		&types.ExternalOrgNode{}, &types.ExternalIdentity{},
	))
	return db
}

func baseSnapshot() (*fakeDirectory, *fakeProvisioner) {
	dir := &fakeDirectory{
		depts: []DirectoryDepartment{
			{DeptID: "1", ParentID: "", Name: "总公司"},
			{DeptID: "10", ParentID: "1", Name: "研发部"},
			{DeptID: "20", ParentID: "1", Name: "市场部"},
		},
		users: []DirectoryUser{
			{ExternalUserID: "boss", Name: "老板", DeptIDs: []string{"1"}, Leader: true},
			{ExternalUserID: "dev1", Name: "研发甲", DeptIDs: []string{"1", "10"}},
			{ExternalUserID: "mkt1", Name: "市场乙", DeptIDs: []string{"20"}, Leader: true},
		},
	}
	return dir, &fakeProvisioner{ids: map[string]string{}}
}

// 全量首同步：部门→租户、用户→身份+成员、主管→admin
func TestFirstSyncBuildsTenantsIdentitiesMemberships(t *testing.T) {
	db := newSyncDB(t)
	dir, prov := baseSnapshot()
	sink := &fakeChangeSink{}
	s := newDingTalkDirectorySync(db, dir, prov, sink)
	result, err := s.Sync(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 3, result.TenantsCreated)
	assert.Equal(t, 3, result.UsersCreated)
	assert.Equal(t, 3, result.IdentitiesUpserted)
	assert.Equal(t, 4, result.MembershipsAdded) // boss→1, dev1→1+10, mkt1→20
	assert.Empty(t, result.Warnings)

	// 主管 → 部门租户 admin
	var rootMembers []types.TenantMember
	require.NoError(t, db.Where("tenant_id = (SELECT tenant_id FROM external_org_nodes WHERE external_dept_id = '1')").
		Find(&rootMembers).Error)
	roles := map[string]types.TenantRole{}
	for _, m := range rootMembers {
		roles[m.UserID] = m.Role
	}
	assert.Equal(t, types.TenantRoleAdmin, roles["user-boss"])
	assert.Equal(t, types.TenantRoleContributor, roles["user-dev1"])
}

// 幂等：同快照再跑 → 增量为零（身份刷新计数 IdentitiesUpserted 每轮+1 属正常）
func TestSecondSyncIsNoop(t *testing.T) {
	db := newSyncDB(t)
	dir, prov := baseSnapshot()
	s := newDingTalkDirectorySync(db, dir, prov, &fakeChangeSink{})
	_, err := s.Sync(context.Background())
	require.NoError(t, err)
	result, err := s.Sync(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 0, result.TenantsCreated+result.TenantsUpdated+result.TenantsDeactivated)
	assert.Equal(t, 0, result.UsersCreated)
	assert.Equal(t, 0, result.MembershipsAdded+result.MembershipsRemoved)
	assert.Equal(t, 3, result.IdentitiesUpserted) // 每轮刷新 synced_at
}

// 撤销：用户离开部门 → 成员资格删除 + 撤销事件（任务7 事件源）
func TestMembershipRemovedWhenUserLeavesDept(t *testing.T) {
	db := newSyncDB(t)
	dir, prov := baseSnapshot()
	sink := &fakeChangeSink{}
	s := newDingTalkDirectorySync(db, dir, prov, sink)
	_, err := s.Sync(context.Background())
	require.NoError(t, err)

	// dev1 离开研发部（10）
	dir.users[1].DeptIDs = []string{"1"}
	result, err := s.Sync(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, result.MembershipsRemoved)
	require.Len(t, sink.removed, 1)
	assert.Equal(t, "2|user-dev1", sink.removed[0]) // 部门 10 的子租户（tenant=2）撤销事件
}

// 角色提升：成员变主管 → contributor 升 admin
func TestMemberPromotedToLeader(t *testing.T) {
	db := newSyncDB(t)
	dir, prov := baseSnapshot()
	s := newDingTalkDirectorySync(db, dir, prov, &fakeChangeSink{})
	_, err := s.Sync(context.Background())
	require.NoError(t, err)

	dir.users[1].Leader = true // dev1 成为研发部主管
	_, err = s.Sync(context.Background())
	require.NoError(t, err)
	var member types.TenantMember
	require.NoError(t, db.Where("user_id = ? AND tenant_id = (SELECT tenant_id FROM external_org_nodes WHERE external_dept_id = '10')",
		"user-dev1").First(&member).Error)
	assert.Equal(t, types.TenantRoleAdmin, member.Role)
}

// 部门停用：快照去掉部门 → 租户 inactive + 停用事件
func TestDeptRemovalDeactivatesTenant(t *testing.T) {
	db := newSyncDB(t)
	dir, prov := baseSnapshot()
	sink := &fakeChangeSink{}
	s := newDingTalkDirectorySync(db, dir, prov, sink)
	_, err := s.Sync(context.Background())
	require.NoError(t, err)

	dir.depts = []DirectoryDepartment{dir.depts[0], dir.depts[1]} // 市场部(20) 从快照消失
	dir.users = dir.users[:2]                                     // mkt1 也消失
	result, err := s.Sync(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, result.TenantsDeactivated)
	var tenant types.Tenant
	require.NoError(t, db.Where("name = '市场部'").First(&tenant).Error)
	assert.Equal(t, "inactive", tenant.Status)
}

// 未知部门引用 → 告警不阻塞
func TestUnknownDeptReferenceWarns(t *testing.T) {
	db := newSyncDB(t)
	dir, prov := baseSnapshot()
	dir.users = append(dir.users, DirectoryUser{ExternalUserID: "ghost", Name: "幽灵", DeptIDs: []string{"999"}})
	s := newDingTalkDirectorySync(db, dir, prov, &fakeChangeSink{})
	result, err := s.Sync(context.Background())
	require.NoError(t, err)
	require.Len(t, result.Warnings, 1)
	assert.Contains(t, result.Warnings[0], "999")
}

// 部门层级必须落到 tenants.parent_id（不再只存在 external_org_nodes）。
func TestSyncWritesTenantParentID(t *testing.T) {
	db := newSyncDB(t)
	dir, prov := baseSnapshot()
	s := newDingTalkDirectorySync(db, dir, prov, &fakeChangeSink{})
	_, err := s.Sync(context.Background())
	require.NoError(t, err)

	var root, dev, mkt types.Tenant
	require.NoError(t, db.Where("name = '总公司'").First(&root).Error)
	require.NoError(t, db.Where("name = '研发部'").First(&dev).Error)
	require.NoError(t, db.Where("name = '市场部'").First(&mkt).Error)

	assert.Nil(t, root.ParentID, "根部门没有上级")
	require.NotNil(t, dev.ParentID)
	assert.Equal(t, root.ID, *dev.ParentID, "研发部的上级应是总公司")
	require.NotNil(t, mkt.ParentID)
	assert.Equal(t, root.ID, *mkt.ParentID)
}

// 部门乱序到达（子级先于父级）也必须正确建立层级。
func TestSyncHandlesOutOfOrderDepartments(t *testing.T) {
	db := newSyncDB(t)
	dir, prov := baseSnapshot()
	dir.depts = []DirectoryDepartment{
		{DeptID: "30", ParentID: "10", Name: "后端组"},
		{DeptID: "10", ParentID: "1", Name: "研发部"},
		{DeptID: "1", ParentID: "", Name: "总公司"},
	}
	s := newDingTalkDirectorySync(db, dir, prov, &fakeChangeSink{})
	_, err := s.Sync(context.Background())
	require.NoError(t, err)

	var root, dev, team types.Tenant
	require.NoError(t, db.Where("name = '总公司'").First(&root).Error)
	require.NoError(t, db.Where("name = '研发部'").First(&dev).Error)
	require.NoError(t, db.Where("name = '后端组'").First(&team).Error)

	require.NotNil(t, dev.ParentID)
	assert.Equal(t, root.ID, *dev.ParentID)
	require.NotNil(t, team.ParentID, "三级部门也必须有上级")
	assert.Equal(t, dev.ID, *team.ParentID, "后端组应挂在研发部下")
}

// 父级在本次快照中无法解析 → parent_id 置空，而不是保留错误层级。
func TestSyncClearsParentWhenParentMissing(t *testing.T) {
	db := newSyncDB(t)
	dir, prov := baseSnapshot()
	s := newDingTalkDirectorySync(db, dir, prov, &fakeChangeSink{})
	_, err := s.Sync(context.Background())
	require.NoError(t, err)

	var dev types.Tenant
	require.NoError(t, db.Where("name = '研发部'").First(&dev).Error)
	require.NotNil(t, dev.ParentID)

	// 第二轮：总公司消失，研发部的父级 999 不在快照里
	dir.depts = []DirectoryDepartment{
		{DeptID: "10", ParentID: "999", Name: "研发部"},
	}
	_, err = s.Sync(context.Background())
	require.NoError(t, err)

	var after types.Tenant
	require.NoError(t, db.Where("name = '研发部'").First(&after).Error)
	assert.Nil(t, after.ParentID, "父级无法解析时应置空而不是瞎猜")
}
