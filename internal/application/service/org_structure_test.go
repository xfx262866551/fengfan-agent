package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// 任务55/56/57（A49③、A50、A51）：组织架构服务层测试。
// 底层数据模型（单一根租户索引、三级租户拦截）见 database / tenant_hierarchy 测试。

// orgFlagStub 只覆写 GetBool：组织开关。
type orgFlagStub struct {
	interfaces.SystemSettingService // embedded nil，仅覆盖用到的方法
	enabled                         bool
}

func (s *orgFlagStub) GetBool(_ context.Context, key, _ string, _ bool) bool {
	return s.enabled && key == "enterprise.org_structure"
}

// orgUserStub 只覆写 GetUserByID。
type orgUserStub struct {
	interfaces.UserService
	users map[string]*types.User
}

func (s *orgUserStub) GetUserByID(_ context.Context, id string) (*types.User, error) {
	if u, ok := s.users[id]; ok {
		return u, nil
	}
	return nil, errors.New("user not found")
}

func (s *orgUserStub) GetUsersByIDs(_ context.Context, ids []string) (map[string]*types.User, error) {
	out := make(map[string]*types.User, len(ids))
	for _, id := range ids {
		if u, ok := s.users[id]; ok {
			out[id] = u
		}
	}
	return out, nil
}

// orgPersonalKBStub 记录自动建个人库的调用（任务57 批准后触发）。
type orgPersonalKBStub struct {
	calls []personalKBProvisionCall
}

type personalKBProvisionCall struct {
	userID   string
	tenantID uint64
}

func (s *orgPersonalKBStub) EnsureDefaultPersonalKB(_ context.Context, userID string, tenant *types.Tenant) error {
	s.calls = append(s.calls, personalKBProvisionCall{userID: userID, tenantID: tenant.ID})
	return nil
}

func newOrgHarness(t *testing.T, enabled bool) (interfaces.OrgStructureService, *orgPersonalKBStub, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Tenant{}, &types.TenantMember{}, &types.User{}, &types.DepartmentJoinRequest{}))

	companyRoot := uint64(1)
	for _, tenant := range []*types.Tenant{
		{ID: 1, Name: "公司"},
		{ID: 2, Name: "研发部", ParentID: &companyRoot},
	} {
		require.NoError(t, db.Create(tenant).Error)
	}
	now := time.Now()
	for _, member := range []*types.TenantMember{
		{UserID: "admin", TenantID: 1, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive, JoinedAt: now},
		{UserID: "emp", TenantID: 2, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive, JoinedAt: now},
	} {
		require.NoError(t, db.Create(member).Error)
	}
	for _, user := range []*types.User{
		{ID: "admin", Username: "管理员", Email: "admin@fengfan.local", TenantID: 1, IsActive: true},
		{ID: "emp", Username: "员工", Email: "emp@fengfan.local", TenantID: 2, IsActive: true},
		{ID: "newbie", Username: "新人", Email: "newbie@fengfan.local", TenantID: 1, IsActive: true},
		{ID: "outsider", Username: "外部人员", Email: "outsider@other.local", TenantID: 99, IsActive: true},
	} {
		require.NoError(t, db.Create(user).Error)
	}

	tenantRepo := repository.NewTenantRepository(db)
	kbStub := &orgPersonalKBStub{}
	auditStub := &stubAuditService{}
	svc := NewOrgStructureService(
		tenantRepo,
		NewTenantService(tenantRepo, nil, nil),
		// 审计接到成员服务：管理者指定/加入审批的成员变更也要落审计（任务61）。
		NewTenantMemberService(repository.NewTenantMemberRepository(db), auditStub, nil, nil),
		&orgFlagStub{enabled: enabled},
		kbStub,
		&orgUserStub{users: map[string]*types.User{
			"admin":    {ID: "admin", Username: "管理员", Email: "admin@fengfan.local", IsActive: true},
			"emp":      {ID: "emp", Username: "员工", Email: "emp@fengfan.local", IsActive: true},
			"newbie":   {ID: "newbie", Username: "新人", Email: "newbie@fengfan.local", IsActive: true},
			"outsider": {ID: "outsider", Username: "外部人员", Email: "outsider@other.local", IsActive: true},
		}},
		auditStub,
		db,
	)
	return svc, kbStub, db
}

func orgAdminCaller() types.Caller {
	return types.Caller{TenantID: 1, UserID: "admin", Role: types.TenantRoleOwner}
}

func orgEmployeeCaller() types.Caller {
	return types.Caller{TenantID: 2, UserID: "emp", Role: types.TenantRoleContributor}
}

func requireForbidden(t *testing.T, err error) {
	t.Helper()
	require.Error(t, err)
	var appErr *werrors.AppError
	require.ErrorAs(t, err, &appErr)
	require.Equal(t, 403, appErr.HTTPCode, "expected 403 Forbidden, got %v", err)
}

// ---------- 任务55（A49③）：开关门 + 权限门 + 不可改名/删除 ----------

func TestOrgStructureDisabledGatesEverything(t *testing.T) {
	svc, _, _ := newOrgHarness(t, false)
	ctx := context.Background()

	// 开关关闭（默认）：所有组织 API 一律 403，回到旧流程。
	_, err := svc.CreateDepartment(ctx, orgAdminCaller(), "市场部")
	requireForbidden(t, err)
	_, err = svc.ListDepartments(ctx)
	requireForbidden(t, err)
	_, err = svc.SetDepartmentStatus(ctx, orgAdminCaller(), 2, types.DepartmentStatusDisabled)
	requireForbidden(t, err)
	_, err = svc.CreateJoinRequest(ctx, types.Caller{UserID: "newbie"}, 2, "")
	requireForbidden(t, err)
	_, err = svc.SetDepartmentManager(ctx, orgAdminCaller(), 2, "newbie")
	requireForbidden(t, err)
	// 任务192/A103 返工 P1-1：单条读端点不得绕过开关。
	_, err = svc.GetDepartmentByID(ctx, 2)
	requireForbidden(t, err)
}

// TestGetDepartmentByIDRequiresOrgSwitch 是 P1-1 的正反对照：
// 开关关闭 403，开启后按 id 读到部门；根租户/不存在仍按原语义报错。
func TestGetDepartmentByIDRequiresOrgSwitch(t *testing.T) {
	offSvc, _, _ := newOrgHarness(t, false)
	_, err := offSvc.GetDepartmentByID(context.Background(), 2)
	requireForbidden(t, err)

	onSvc, _, db := newOrgHarness(t, true)
	dept, err := onSvc.CreateDepartment(context.Background(), orgAdminCaller(), "数据部")
	require.NoError(t, err)
	got, err := onSvc.GetDepartmentByID(context.Background(), dept.ID)
	require.NoError(t, err)
	require.Equal(t, dept.ID, got.ID)

	// 根租户不是部门 → 校验错误（与原语义一致，不因加门而改变）。
	_, err = onSvc.GetDepartmentByID(context.Background(), 1)
	require.Error(t, err)

	// 不存在 → 404 语义。
	require.NoError(t, db.Where("id = ?", 9999).Delete(&types.Tenant{}).Error)
	_, err = onSvc.GetDepartmentByID(context.Background(), 9999)
	require.Error(t, err)
}

func TestCreateDepartmentPermissionAndParenting(t *testing.T) {
	svc, _, _ := newOrgHarness(t, true)
	ctx := context.Background()

	// 负对照（A49③）：普通员工建部门 → 403。
	_, err := svc.CreateDepartment(ctx, orgEmployeeCaller(), "偷偷建的部门")
	require.Error(t, err, "only company admins may create departments")

	// 正对照：公司管理员建部门，parent_id 指向公司根租户。
	dept, err := svc.CreateDepartment(ctx, orgAdminCaller(), "市场部")
	require.NoError(t, err)
	require.NotNil(t, dept.ParentID)
	require.Equal(t, uint64(1), *dept.ParentID)
	require.Equal(t, types.DepartmentStatusActive, dept.Status)
}

func TestEnsureCompanyRootBootstrap(t *testing.T) {
	svc, _, db := newOrgHarness(t, true)
	ctx := context.Background()

	// 场景：库里没有根租户（全新部署）。首启初始化：建根 + 授予发起者 owner。
	require.NoError(t, db.Where("id = ?", 1).Delete(&types.Tenant{}).Error)
	require.NoError(t, db.Where("tenant_id = ?", 1).Delete(&types.TenantMember{}).Error)

	root, err := svc.EnsureCompanyRoot(ctx, "admin")
	require.NoError(t, err)
	require.Nil(t, root.ParentID)
	membership, err := svc.IsCompanyAdmin(ctx, "admin")
	require.NoError(t, err)
	require.True(t, membership, "bootstrap user must become company admin")

	// 幂等：再次调用返回同一根租户，不重复建。
	again, err := svc.EnsureCompanyRoot(ctx, "emp")
	require.NoError(t, err)
	require.Equal(t, root.ID, again.ID)
	// emp 不是超管也不是成员，不能借第二次调用混进来。
	ok, err := svc.IsCompanyAdmin(ctx, "emp")
	require.NoError(t, err)
	require.False(t, ok)
}

func TestR25DepartmentSummaryTracksActiveMemberships(t *testing.T) {
	svc, _, db := newOrgHarness(t, true)
	ctx := context.Background()
	check := func(want int64) {
		t.Helper()
		var stored int64
		require.NoError(t, db.Table("tenant_members").
			Where("tenant_id = 2 AND status = 'active' AND deleted_at IS NULL").Count(&stored).Error)
		require.Equal(t, want, stored)
		detail, err := svc.GetDepartmentSummary(ctx, 2)
		require.NoError(t, err)
		list, err := svc.ListDepartments(ctx)
		require.NoError(t, err)
		require.Len(t, list, 1)
		require.Equal(t, stored, detail.MemberCount)
		require.Equal(t, list[0], detail)
	}
	check(1)
	member := &types.TenantMember{UserID: "newbie", TenantID: 2, Role: types.TenantRoleAdmin,
		Status: types.TenantMemberStatusActive}
	require.NoError(t, db.Create(member).Error)
	check(2)
	require.NoError(t, db.Model(member).Update("status", types.TenantMemberStatusSuspended).Error)
	check(1)
	require.NoError(t, db.Model(member).Update("status", types.TenantMemberStatusActive).Error)
	require.NoError(t, db.Delete(member).Error)
	check(1)
	_, err := svc.GetDepartmentSummary(ctx, 1)
	require.Error(t, err)
}

func TestDepartmentCannotBeRenamedOrDeleted(t *testing.T) {
	_, _, db := newOrgHarness(t, true)
	ctx := context.Background()
	// 改名/删除走通用 TenantService；守卫在服务层统一拦截。
	tenantSvc := NewTenantService(repository.NewTenantRepository(db), nil, nil)

	// A49③：部门不可改名。
	newName := "改名的部门"
	_, err := tenantSvc.UpdateTenantProfile(ctx, 2, &newName, nil)
	require.Error(t, err, "departments cannot be renamed")

	// A49③：部门不可删除。
	err = tenantSvc.DeleteTenant(ctx, 2)
	require.Error(t, err, "departments cannot be deleted")

	// 根租户不受影响（旧流程的工作区改名/删除仍走原路径）。
	rootName := "公司总部"
	_, err = tenantSvc.UpdateTenantProfile(ctx, 1, &rootName, nil)
	require.NoError(t, err)
}

func TestSetDepartmentStatusOnlyByCompanyAdmin(t *testing.T) {
	svc, _, _ := newOrgHarness(t, true)
	ctx := context.Background()

	// 负对照：普通员工停用部门 → 403。
	_, err := svc.SetDepartmentStatus(ctx, orgEmployeeCaller(), 2, types.DepartmentStatusDisabled)
	require.Error(t, err)

	// 正对照：公司管理员停用、恢复。
	disabled, err := svc.SetDepartmentStatus(ctx, orgAdminCaller(), 2, types.DepartmentStatusDisabled)
	require.NoError(t, err)
	require.Equal(t, types.DepartmentStatusDisabled, disabled.Status)

	active, err := svc.SetDepartmentStatus(ctx, orgAdminCaller(), 2, types.DepartmentStatusActive)
	require.NoError(t, err)
	require.Equal(t, types.DepartmentStatusActive, active.Status)

	// 不能把公司根租户当部门停用。
	_, err = svc.SetDepartmentStatus(ctx, orgAdminCaller(), 1, types.DepartmentStatusDisabled)
	require.Error(t, err, "the company root is not a department")
}

// ---------- 任务56（A50）：部门管理者指定 ----------

func TestSetDepartmentManagerPermissions(t *testing.T) {
	svc, _, _ := newOrgHarness(t, true)
	ctx := context.Background()

	// 负对照（A50④）：普通员工指定管理者 → 403。
	_, err := svc.SetDepartmentManager(ctx, orgEmployeeCaller(), 2, "newbie")
	require.Error(t, err)

	// 负对照：目标用户不存在。
	_, err = svc.SetDepartmentManager(ctx, orgAdminCaller(), 2, "ghost")
	require.Error(t, err)

	// 正对照：公司管理员指定 newbie 为研发部管理者。
	info, err := svc.SetDepartmentManager(ctx, orgAdminCaller(), 2, "newbie")
	require.NoError(t, err)
	require.Equal(t, "newbie", info.UserID)
	require.Equal(t, uint64(2), info.DepartmentID)
}

func TestSetDepartmentManagerImmediateEffect(t *testing.T) {
	svc, _, _ := newOrgHarness(t, true)
	ctx := context.Background()

	// A50②：指定后立即生效（权限按请求实时查 tenant_members，无需重登）。
	isManager, err := svc.IsDepartmentManager(ctx, "newbie", 2)
	require.NoError(t, err)
	require.False(t, isManager)

	_, err = svc.SetDepartmentManager(ctx, orgAdminCaller(), 2, "newbie")
	require.NoError(t, err)
	isManager, err = svc.IsDepartmentManager(ctx, "newbie", 2)
	require.NoError(t, err)
	require.True(t, isManager)
}

func TestManagerMayHoldCrossDepartmentRole(t *testing.T) {
	svc, _, db := newOrgHarness(t, true)
	ctx := context.Background()

	// A50③：emp 是研发部（2）成员，同时可以被指定为市场部（新部门）管理者。
	marketing, err := svc.CreateDepartment(ctx, orgAdminCaller(), "市场部")
	require.NoError(t, err)
	_, err = svc.SetDepartmentManager(ctx, orgAdminCaller(), marketing.ID, "emp")
	require.NoError(t, err)

	memberRepo := repository.NewTenantMemberRepository(db)
	inRnD, err := memberRepo.Get(ctx, "emp", 2)
	require.NoError(t, err)
	require.NotNil(t, inRnD, "emp stays a member of dept 2")
	require.Equal(t, types.TenantRoleContributor, inRnD.Role)
	inMarketing, err := memberRepo.Get(ctx, "emp", marketing.ID)
	require.NoError(t, err)
	require.NotNil(t, inMarketing)
	require.Equal(t, types.TenantRoleAdmin, inMarketing.Role, "emp is the manager of marketing")
}

func TestUnsetDepartmentManagerDemotesToContributor(t *testing.T) {
	svc, _, _ := newOrgHarness(t, true)
	ctx := context.Background()

	_, err := svc.SetDepartmentManager(ctx, orgAdminCaller(), 2, "newbie")
	require.NoError(t, err)
	require.NoError(t, svc.UnsetDepartmentManager(ctx, orgAdminCaller(), 2, "newbie"))

	isManager, err := svc.IsDepartmentManager(ctx, "newbie", 2)
	require.NoError(t, err)
	require.False(t, isManager, "demoted manager loses admin rights immediately")
}

// ---------- 任务57（A51）：加入申请与审批 ----------

func TestCreateJoinRequestRules(t *testing.T) {
	svc, _, _ := newOrgHarness(t, true)
	ctx := context.Background()

	// 正对照：无部门用户提交申请 → 待审批。
	req, err := svc.CreateJoinRequest(ctx, types.Caller{TenantID: 1, UserID: "newbie"}, 2, "想加入研发部")
	require.NoError(t, err)
	require.Equal(t, types.DepartmentJoinStatusPending, req.Status)

	// 负对照：同一部门重复申请 → 冲突。
	_, err = svc.CreateJoinRequest(ctx, types.Caller{TenantID: 1, UserID: "newbie"}, 2, "再交一次")
	require.Error(t, err, "duplicate pending request is rejected")

	// 负对照：已有部门的用户再申请 → 冲突（一人一部门）。
	_, err = svc.CreateJoinRequest(ctx, orgEmployeeCaller(), 1, "员工跳槽")
	require.Error(t, err, "users already in a department cannot apply")

	// 负对照：申请停用中的部门 → 拒绝。
	_, err = svc.SetDepartmentStatus(ctx, orgAdminCaller(), 2, types.DepartmentStatusDisabled)
	require.NoError(t, err)
	_, err = svc.CreateJoinRequest(ctx, types.Caller{UserID: "newbie2"}, 2, "停用部门")
	require.Error(t, err)
	_, err = svc.SetDepartmentStatus(ctx, orgAdminCaller(), 2, types.DepartmentStatusActive)
	require.NoError(t, err)

	// A51⑤：拒绝后可以重新申请。
	_, err = svc.ReviewJoinRequest(ctx, orgAdminCaller(), req.ID, false)
	require.NoError(t, err)
	again, err := svc.CreateJoinRequest(ctx, types.Caller{UserID: "newbie"}, 2, "再申请")
	require.NoError(t, err)
	require.Equal(t, types.DepartmentJoinStatusPending, again.Status)
}

func TestReviewJoinRequestApprove(t *testing.T) {
	svc, kbStub, db := newOrgHarness(t, true)
	ctx := context.Background()

	req, err := svc.CreateJoinRequest(ctx, types.Caller{UserID: "newbie"}, 2, "申请加入")
	require.NoError(t, err)

	// 负对照（A51③）：普通员工审批 → 403。
	_, err = svc.ReviewJoinRequest(ctx, orgEmployeeCaller(), req.ID, true)
	require.Error(t, err)

	// 正对照：公司管理员批准 → 成为部门成员 + 自动建个人库（A51④ / D3）。
	reviewed, err := svc.ReviewJoinRequest(ctx, orgAdminCaller(), req.ID, true)
	require.NoError(t, err)
	require.Equal(t, types.DepartmentJoinStatusApproved, reviewed.Status)

	membership, err := repository.NewTenantMemberRepository(db).Get(ctx, "newbie", 2)
	require.NoError(t, err)
	require.NotNil(t, membership, "approved user becomes a department member")
	require.Equal(t, types.TenantRoleContributor, membership.Role)
	require.Len(t, kbStub.calls, 1)
	require.Equal(t, "newbie", kbStub.calls[0].userID)
	require.Equal(t, uint64(2), kbStub.calls[0].tenantID)

	// 幂等：已处理的申请再审批 → 冲突。
	_, err = svc.ReviewJoinRequest(ctx, orgAdminCaller(), req.ID, true)
	require.Error(t, err)
}

func TestReviewJoinRequestReject(t *testing.T) {
	svc, kbStub, db := newOrgHarness(t, true)
	ctx := context.Background()

	req, err := svc.CreateJoinRequest(ctx, types.Caller{UserID: "newbie"}, 2, "申请加入")
	require.NoError(t, err)

	reviewed, err := svc.ReviewJoinRequest(ctx, orgAdminCaller(), req.ID, false)
	require.NoError(t, err)
	require.Equal(t, types.DepartmentJoinStatusRejected, reviewed.Status)

	// 拒绝后：没有成员资格、没建个人库。
	membership, err := repository.NewTenantMemberRepository(db).Get(ctx, "newbie", 2)
	require.NoError(t, err)
	require.Nil(t, membership)
	require.Empty(t, kbStub.calls)
}

func TestListPendingJoinRequestsPermission(t *testing.T) {
	svc, _, _ := newOrgHarness(t, true)
	ctx := context.Background()

	_, err := svc.CreateJoinRequest(ctx, types.Caller{UserID: "newbie"}, 2, "申请加入")
	require.NoError(t, err)

	// 负对照：普通员工看不到审批队列。
	_, err = svc.ListPendingJoinRequests(ctx, orgEmployeeCaller())
	require.Error(t, err)

	// 正对照：公司管理员能看到待审批申请。
	pending, err := svc.ListPendingJoinRequests(ctx, orgAdminCaller())
	require.NoError(t, err)
	require.Len(t, pending, 1)
	require.Equal(t, "newbie", pending[0].UserID)
}

// ---------- A49⑤ 负对照：成员只能写进「挂了公司」的子租户 ----------

func TestMemberWritesRequireARealDepartment(t *testing.T) {
	svc, _, db := newOrgHarness(t, true)
	ctx := context.Background()

	// 管理者指定：目标 = 公司根租户（不是部门）→ 拒绝。
	_, err := svc.SetDepartmentManager(ctx, orgAdminCaller(), 1, "newbie")
	require.Error(t, err, "the company root is not a department")

	// 审批：请求行被篡改成根租户 → 拒绝（另一条成员授予入口）。
	req := &types.DepartmentJoinRequest{
		UserID: "newbie", DeptTenantID: 1, Status: types.DepartmentJoinStatusPending,
	}
	require.NoError(t, db.Create(req).Error)
	_, err = svc.ReviewJoinRequest(ctx, orgAdminCaller(), req.ID, true)
	require.Error(t, err, "join approval into a non-department tenant must be rejected")
	membership, mErr := repository.NewTenantMemberRepository(db).Get(ctx, "newbie", 1)
	require.NoError(t, mErr)
	require.Nil(t, membership, "no membership row may be written")
}

// ---------- 任务62（A55）：部门库目录全公司可见 ----------

func TestListCompanyDepartmentKBs(t *testing.T) {
	svc, _, db := newOrgHarness(t, true)
	ctx := context.Background()

	// 造数据：研发部（2）一个部门库（含 2 篇文档）+ 一个个人库；
	// 市场部（3）一个部门库；停用部门（4）一个部门库。
	require.NoError(t, db.Create(&types.Tenant{ID: 3, Name: "市场部", ParentID: &[]uint64{1}[0]}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 4, Name: "停用部", ParentID: &[]uint64{1}[0], Status: types.DepartmentStatusDisabled}).Error)
	require.NoError(t, db.AutoMigrate(&types.KnowledgeBase{}, &types.Knowledge{}))
	for _, kb := range []*types.KnowledgeBase{
		{ID: "kb-dept2", TenantID: 2, Name: "研发部库", Hierarchy: types.KBHierarchyDepartment},
		{ID: "kb-personal2", TenantID: 2, Name: "员工个人库", CreatorID: "emp", Hierarchy: types.KBHierarchyPersonal},
		{ID: "kb-dept3", TenantID: 3, Name: "市场部库", Hierarchy: types.KBHierarchyDepartment},
		{ID: "kb-disabled", TenantID: 4, Name: "停用部门库", Hierarchy: types.KBHierarchyDepartment},
	} {
		require.NoError(t, db.Create(kb).Error)
	}
	for i := 0; i < 2; i++ {
		require.NoError(t, db.Create(&types.Knowledge{
			ID: uuid.NewString(), TenantID: 2, KnowledgeBaseID: "kb-dept2", Title: "doc", ParseStatus: types.ParseStatusCompleted,
		}).Error)
	}

	entries, err := svc.ListCompanyDepartmentKBs(ctx)
	require.NoError(t, err)

	byID := make(map[string]*types.DepartmentKBEntry, len(entries))
	for _, e := range entries {
		byID[e.KBID] = e
	}
	// A55①：任意员工能看到别部门的库（ emp 视角调用也拿到市场部库）。
	require.NotNil(t, byID["kb-dept3"], "other departments' KBs must be listed")
	require.Equal(t, "市场部", byID["kb-dept3"].DepartmentName)
	require.NotNil(t, byID["kb-dept2"])
	// 文档数（A55①：仅名称/所属部门/文档数）。
	assert.Equal(t, int64(2), byID["kb-dept2"].DocumentCount)
	// A55④：停用部门的库不出现。
	assert.NotContains(t, byID, "kb-disabled")
	// A58① 的另一面：个人库绝不出现在目录里。
	assert.NotContains(t, byID, "kb-personal2")
}

// ---------- 任务61（A54 + A52 审计联动）：组织操作落审计 ----------

func orgAuditEntries(t *testing.T, svc interfaces.OrgStructureService) []*types.AuditLog {
	t.Helper()
	org, ok := svc.(*orgStructureService)
	require.True(t, ok)
	require.NotNil(t, org.audit)
	stub, ok := org.audit.(*stubAuditService)
	require.True(t, ok)
	return stub.entries
}

func TestDepartmentStatusAuditTrail(t *testing.T) {
	svc, _, _ := newOrgHarness(t, true)
	ctx := context.Background()

	// 停用 → department.disabled；恢复 → department.enabled（A52 冻结审计联动）。
	_, err := svc.SetDepartmentStatus(ctx, orgAdminCaller(), 2, types.DepartmentStatusDisabled)
	require.NoError(t, err)
	_, err = svc.SetDepartmentStatus(ctx, orgAdminCaller(), 2, types.DepartmentStatusActive)
	require.NoError(t, err)

	entries := orgAuditEntries(t, svc)
	actions := make([]types.AuditAction, 0, len(entries))
	for _, e := range entries {
		actions = append(actions, e.Action)
	}
	require.Contains(t, actions, types.AuditActionDepartmentDisabled)
	require.Contains(t, actions, types.AuditActionDepartmentEnabled)
	for _, e := range entries {
		if e.Action == types.AuditActionDepartmentDisabled {
			// A54②：操作人、库/部门 ID、类型、结果齐全。
			require.Equal(t, "admin", e.ActorUserID)
			require.Equal(t, "2", e.TargetID)
			require.Equal(t, types.AuditOutcomeSuccess, e.Outcome)
		}
	}
}

func TestJoinReviewAuditTrail(t *testing.T) {
	svc, _, _ := newOrgHarness(t, true)
	ctx := context.Background()

	req, err := svc.CreateJoinRequest(ctx, types.Caller{UserID: "newbie"}, 2, "申请加入")
	require.NoError(t, err)
	_, err = svc.ReviewJoinRequest(ctx, orgAdminCaller(), req.ID, true)
	require.NoError(t, err)

	entries := orgAuditEntries(t, svc)
	actions := make([]types.AuditAction, 0, len(entries))
	for _, e := range entries {
		actions = append(actions, e.Action)
	}
	// 批准落 join_request_approved；成员变更由 memberService 自带审计。
	require.Contains(t, actions, types.AuditActionJoinRequestApproved)
	require.Contains(t, actions, types.AuditActionMemberAdded)
}

// ---------- 任务70（A61）：公司员工下拉 + 外部人员拒绝 ----------

func TestListCompanyMembersAndExternalManagerRejection(t *testing.T) {
	svc, _, db := newOrgHarness(t, true)
	ctx := context.Background()
	require.NoError(t, db.Model(&types.TenantMember{}).
		Where("user_id = ? AND tenant_id = ?", "emp", 2).
		Updates(map[string]any{"job_title": "工程师", "job_category": types.JobCategoryEngineering, "seat_index": 7}).Error)

	members, err := svc.ListCompanyMembers(ctx, orgAdminCaller())
	require.NoError(t, err)
	require.Len(t, members, 2, "root admin + one department employee")
	byID := map[string]*types.CompanyMemberInfo{}
	for _, m := range members {
		byID[m.UserID] = m
	}
	require.NotNil(t, byID["emp"])
	require.Equal(t, "员工", byID["emp"].Username)
	require.Equal(t, "emp@fengfan.local", byID["emp"].Email)
	require.NotNil(t, byID["emp"].DepartmentID)
	require.Equal(t, uint64(2), *byID["emp"].DepartmentID)
	require.Equal(t, "研发部", byID["emp"].DepartmentName)
	require.Equal(t, "工程师", byID["emp"].JobTitle)
	require.Equal(t, types.JobCategoryEngineering, byID["emp"].JobCategory)
	require.Equal(t, 7, byID["emp"].SeatIndex)
	require.NotNil(t, byID["admin"])
	require.Nil(t, byID["admin"].DepartmentID, "root admin has no department")

	// 普通员工也能列公司成员（任务74/A66：分享个人库要选同事）。
	employeeMembers, err := svc.ListCompanyMembers(ctx, orgEmployeeCaller())
	require.NoError(t, err)
	require.Len(t, employeeMembers, 2)

	// 外部租户的用户不能被设为本公司部门管理者（A61③），也不能列员工。
	require.NoError(t, db.Create(&types.Tenant{ID: 99, Name: "外部公司"}).Error)
	require.NoError(t, db.Create(&types.TenantMember{
		UserID: "outsider", TenantID: 99, Role: types.TenantRoleOwner,
		Status: types.TenantMemberStatusActive, JoinedAt: time.Now(),
	}).Error)
	_, err = svc.ListCompanyMembers(ctx, types.Caller{UserID: "outsider"})
	requireForbidden(t, err)
	_, err = svc.SetDepartmentManager(ctx, orgAdminCaller(), 2, "outsider")
	require.Error(t, err)
	require.Contains(t, err.Error(), "不是本公司员工")
}
