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
	// 任务138/#5：显式建立与 PostgreSQL 000154_org_structure 完全一致的单根租户部分唯一索引，
	// 确保任何插入第二个 parent_id IS NULL 的行为在单测阶段即报错。
	require.NoError(t, db.Exec(
		`CREATE UNIQUE INDEX uq_tenants_single_root ON tenants ((1)) WHERE parent_id IS NULL AND deleted_at IS NULL;`,
	).Error)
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

// 父级在本次快照中无法解析 → 回退挂在唯一的公司根租户下（严守 uq_tenants_single_root 单根约束）。
func TestSyncClearsParentWhenParentMissing(t *testing.T) {
	db := newSyncDB(t)
	dir, prov := baseSnapshot()
	s := newDingTalkDirectorySync(db, dir, prov, &fakeChangeSink{})
	_, err := s.Sync(context.Background())
	require.NoError(t, err)

	var root, dev types.Tenant
	require.NoError(t, db.Where("name = '总公司'").First(&root).Error)
	require.NoError(t, db.Where("name = '研发部'").First(&dev).Error)
	require.NotNil(t, dev.ParentID)

	// 第二轮：研发部的父级 999 不在快照里
	dir.depts = []DirectoryDepartment{
		{DeptID: "10", ParentID: "999", Name: "研发部"},
	}
	_, err = s.Sync(context.Background())
	require.NoError(t, err)

	var after types.Tenant
	require.NoError(t, db.Where("name = '研发部'").First(&after).Error)
	require.NotNil(t, after.ParentID, "单根约束下子部门不可变为第二个 NULL 根租户")
	assert.Equal(t, root.ID, *after.ParentID, "父级无法解析时应回退挂在唯一公司根租户下")

	var rootCount int64
	require.NoError(t, db.Model(&types.Tenant{}).Where("parent_id IS NULL AND deleted_at IS NULL").Count(&rootCount).Error)
	assert.Equal(t, int64(1), rootCount, "全表必须始终只有 1 行 parent_id IS NULL")
}

// 任务138/#5：库内已有公司根租户 + 首次同步多个父子钉钉部门（含 ParentID="0" 钉钉根与三级子部门），
// 全流程不触发 uq_tenants_single_root 冲突，且全表始终只有 1 行 parent_id IS NULL。
func TestSyncWithExistingCompanyRootAndMultipleDepartmentsHonorsSingleRootIndex(t *testing.T) {
	db := newSyncDB(t)

	// 预先存在平台初始化的公司根租户（parent_id IS NULL）
	existingRoot := types.Tenant{Name: "风帆科技（总公司）", Status: "active", ParentID: nil}
	require.NoError(t, db.Create(&existingRoot).Error)
	require.NotZero(t, existingRoot.ID)

	dir := &fakeDirectory{
		depts: []DirectoryDepartment{
			{DeptID: "1", ParentID: "0", Name: "风帆科技"},
			{DeptID: "10", ParentID: "1", Name: "研发中心"},
			{DeptID: "20", ParentID: "1", Name: "市场营销部"},
			{DeptID: "101", ParentID: "10", Name: "AI平台组"},
		},
		users: []DirectoryUser{
			{ExternalUserID: "u-ceo", UnionID: "un-ceo", Name: "总经理", DeptIDs: []string{"1"}, Leader: true},
			{ExternalUserID: "u-dev", UnionID: "un-dev", Name: "研发骨干", DeptIDs: []string{"10", "101"}, Leader: false},
			{ExternalUserID: "u-mkt", UnionID: "un-mkt", Name: "市场总监", DeptIDs: []string{"20"}, Leader: true},
		},
	}
	prov := &fakeProvisioner{ids: map[string]string{}}
	sink := &fakeChangeSink{}
	s := newDingTalkDirectorySync(db, dir, prov, sink)

	res, err := s.Sync(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 3, res.TenantsCreated, "根部门复用已有公司根租户，仅新建 3 个子部门租户")
	assert.Equal(t, 3, res.UsersCreated)
	assert.Equal(t, 4, res.MembershipsAdded)

	// 验证全表始终只有 1 行 parent_id IS NULL
	var rootTenants []types.Tenant
	require.NoError(t, db.Where("parent_id IS NULL AND deleted_at IS NULL").Find(&rootTenants).Error)
	require.Len(t, rootTenants, 1)
	assert.Equal(t, existingRoot.ID, rootTenants[0].ID)

	// 验证层级链：AI平台组(101) -> 研发中心(10) -> 公司根租户(existingRoot.ID)
	var devTenant, aiGroupTenant, mktTenant types.Tenant
	require.NoError(t, db.Where("name = '研发中心'").First(&devTenant).Error)
	require.NoError(t, db.Where("name = 'AI平台组'").First(&aiGroupTenant).Error)
	require.NoError(t, db.Where("name = '市场营销部'").First(&mktTenant).Error)

	require.NotNil(t, devTenant.ParentID)
	assert.Equal(t, existingRoot.ID, *devTenant.ParentID)
	require.NotNil(t, mktTenant.ParentID)
	assert.Equal(t, existingRoot.ID, *mktTenant.ParentID)
	require.NotNil(t, aiGroupTenant.ParentID)
	assert.Equal(t, devTenant.ID, *aiGroupTenant.ParentID)
}
