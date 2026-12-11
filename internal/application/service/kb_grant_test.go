package service

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// 任务63/64（A56/A57/A58）：借调、分享与再分配的服务层测试。
// 授权结果落 kb_access_grants（design D5），读取门的放行在批次7（任务65）验证
// agent 清单来源；这里验证规则与转授禁令。

func kbGrantHarness(t *testing.T) (interfaces.KBBorrowService, *gorm.DB, *stubAuditService) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.Tenant{}, &types.TenantMember{}, &types.User{},
		&types.KnowledgeBase{}, &types.Knowledge{},
		&types.KBBorrowGrant{}, &types.KBBorrowRequest{}, &types.Notification{},
	))

	companyRoot := uint64(1)
	for _, tenant := range []*types.Tenant{
		{ID: 1, Name: "公司"},
		{ID: 2, Name: "研发部", ParentID: &companyRoot, Status: types.DepartmentStatusActive},
		{ID: 3, Name: "市场部", ParentID: &companyRoot, Status: types.DepartmentStatusActive},
		{ID: 4, Name: "财务部", ParentID: &companyRoot, Status: types.DepartmentStatusActive},
		{ID: 99, Name: "外部公司", Status: types.DepartmentStatusActive},
	} {
		require.NoError(t, db.Create(tenant).Error)
	}
	for _, member := range []*types.TenantMember{
		{UserID: "admin", TenantID: 1, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive},
		{UserID: "mgr", TenantID: 2, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
		{UserID: "emp", TenantID: 2, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
		{UserID: "mgr3", TenantID: 3, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
		{UserID: "emp3", TenantID: 3, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
		{UserID: "outsider", TenantID: 99, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive},
	} {
		require.NoError(t, db.Create(member).Error)
	}
	for _, user := range []*types.User{
		{ID: "admin", Username: "管理员", Email: "admin@t.local", TenantID: 1},
		{ID: "mgr", Username: "研发部管理者", Email: "mgr@t.local", TenantID: 2},
		{ID: "emp", Username: "研发部员工", Email: "emp@t.local", TenantID: 2},
		{ID: "mgr3", Username: "市场部管理者", Email: "mgr3@t.local", TenantID: 3},
		{ID: "emp3", Username: "市场部员工", Email: "emp3@t.local", TenantID: 3},
		{ID: "newbie", Username: "无部门新人", Email: "newbie@t.local", TenantID: 1},
		{ID: "outsider", Username: "外部用户", Email: "outsider@other.local", TenantID: 99},
	} {
		require.NoError(t, db.Create(user).Error)
	}
	for _, kb := range []*types.KnowledgeBase{
		{ID: "kb-dept2", TenantID: 2, Name: "研发部库", Hierarchy: types.KBHierarchyDepartment},
		{ID: "kb-dept3", TenantID: 3, Name: "市场部库", Hierarchy: types.KBHierarchyDepartment},
		{ID: "kb-dept4", TenantID: 4, Name: "财务部库", Hierarchy: types.KBHierarchyDepartment},
		{ID: "kb-personal-emp", TenantID: 2, Name: "emp 的个人库", CreatorID: "emp", Hierarchy: types.KBHierarchyPersonal},
	} {
		require.NoError(t, db.Create(kb).Error)
	}

	auditStub := &stubAuditService{}
	svc := NewKBBorrowService(
		db,
		&orgFlagStub{enabled: true},
		NewTenantMemberService(repository.NewTenantMemberRepository(db), auditStub, nil, nil),
		repository.NewTenantRepository(db),
		auditStub,
		&orgUserStub{users: map[string]*types.User{
			// 任务175/P2：待审队列要用姓名 + 邮箱一起兜底展示，stub 同步带上 Email。
			"admin":    {ID: "admin", Username: "管理员", Email: "admin@t.local"},
			"mgr":      {ID: "mgr", Username: "研发部管理者", Email: "mgr@t.local"},
			"emp":      {ID: "emp", Username: "研发部员工", Email: "emp@t.local"},
			"mgr3":     {ID: "mgr3", Username: "市场部管理者", Email: "mgr3@t.local"},
			"emp3":     {ID: "emp3", Username: "市场部员工", Email: "emp3@t.local"},
			"newbie":   {ID: "newbie", Username: "无部门新人", Email: "newbie@t.local"},
			"outsider": {ID: "outsider", Username: "外部用户", Email: "outsider@other.local"},
		}},
	)
	return svc, db, auditStub
}

func TestCreateBorrowRequestRules(t *testing.T) {
	svc, _, _ := kbGrantHarness(t)
	ctx := context.Background()
	empCaller := types.Caller{TenantID: 2, UserID: "emp"}

	// A56②：一次勾选多个库批量申请（同 batch_id）；都是外部门的库。
	requests, err := svc.CreateBorrowRequest(ctx, empCaller,
		[]string{"kb-dept3", "kb-dept4"}, nil, "跨部门协作需要")
	require.NoError(t, err)
	require.Len(t, requests, 2)
	assert.Equal(t, requests[0].BatchID, requests[1].BatchID)
	assert.Nil(t, requests[0].Days, "nil days = permanent (A56①)")

	// A56①：天数最小 1。
	_, err = svc.CreateBorrowRequest(ctx, empCaller, []string{"kb-dept3"}, intPtr(0), "")
	require.Error(t, err, "days must be at least 1")

	// 个人库不可借调。
	_, err = svc.CreateBorrowRequest(ctx, empCaller, []string{"kb-personal-emp"}, nil, "")
	require.Error(t, err)

	// 同库重复 pending → 冲突。
	_, err = svc.CreateBorrowRequest(ctx, empCaller, []string{"kb-dept3"}, intPtr(7), "再借一次")
	require.Error(t, err)
}

func TestReviewBorrowRequestPermissionsAndTargets(t *testing.T) {
	svc, db, _ := kbGrantHarness(t)
	ctx := context.Background()
	empCaller := types.Caller{TenantID: 2, UserID: "emp"}
	mgr3Caller := types.Caller{TenantID: 3, UserID: "mgr3"}

	// emp（研发部）借市场部的库（owner=dept 3）；审批人是市场部管理者。
	requests, err := svc.CreateBorrowRequest(ctx, empCaller, []string{"kb-dept3"}, intPtr(7), "借市场部库")
	require.NoError(t, err)
	req := requests[0]

	// 借自己部门的库 → 拒绝（成员本就可读）。
	_, err = svc.CreateBorrowRequest(ctx, empCaller, []string{"kb-dept2"}, nil, "借自己部门的")
	require.Error(t, err)

	// A56⑥：普通员工调审批 API → 403（「借到本部门」选项不可达）。
	_, err = svc.ReviewBorrowRequest(ctx, empCaller, req.ID, true, types.KBBorrowTargetDepartment, nil, "")
	requireForbidden(t, err)

	// 跨部门管理者（研发部管理者审市场部的申请）→ 403：只有库所属部门的管理者能批。
	_, err = svc.ReviewBorrowRequest(ctx, types.Caller{TenantID: 2, UserID: "mgr"}, req.ID, true, types.KBBorrowTargetSelf, nil, "")
	requireForbidden(t, err)

	// 正对照：市场部管理者批准 target=self → grant(grantee_user=申请人)，沿用申请天数。
	reviewed, err := svc.ReviewBorrowRequest(ctx, mgr3Caller, req.ID, true, types.KBBorrowTargetSelf, nil, "")
	require.NoError(t, err)
	assert.Equal(t, types.KBBorrowStatusApproved, reviewed.Status)
	require.NotNil(t, reviewed.GrantID)

	grantRepo := repository.NewKBAccessGrantRepository(db)
	grant, err := grantRepo.GetByID(ctx, *reviewed.GrantID)
	require.NoError(t, err)
	assert.Equal(t, types.KBGrantKindBorrow, grant.GrantKind)
	require.NotNil(t, grant.GranteeUserID)
	assert.Equal(t, "emp", *grant.GranteeUserID)
	require.NotNil(t, grant.ExpiresAt, "7 days → expires_at set")
	assert.Nil(t, grant.ParentGrantID, "self-borrow is a root grant (no re-grant)")

	// A56④：管理者批准 target=department → grant(grantee_tenant=申请人的部门)。
	requests2, err := svc.CreateBorrowRequest(ctx, empCaller, []string{"kb-dept3"}, nil, "借到部门")
	require.NoError(t, err)
	reviewed2, err := svc.ReviewBorrowRequest(ctx, mgr3Caller, requests2[0].ID, true, types.KBBorrowTargetDepartment, nil, "")
	require.NoError(t, err)
	grant2, err := grantRepo.GetByID(ctx, *reviewed2.GrantID)
	require.NoError(t, err)
	require.NotNil(t, grant2.GranteeTenantID)
	assert.Equal(t, uint64(2), *grant2.GranteeTenantID, "borrow-to-department lands on the requester's department")
}

func TestAssignDepartmentGrantAndReGrantBan(t *testing.T) {
	svc, db, _ := kbGrantHarness(t)
	ctx := context.Background()
	empCaller := types.Caller{TenantID: 2, UserID: "emp"}
	mgr3Caller := types.Caller{TenantID: 3, UserID: "mgr3"}
	mgrCaller := types.Caller{TenantID: 2, UserID: "mgr"}

	// 管理者（库所属部门=市场部）批准「借到本部门」→ 落到申请人的部门（研发部）。
	requests, err := svc.CreateBorrowRequest(ctx, empCaller, []string{"kb-dept3"}, nil, "借到部门")
	require.NoError(t, err)
	reviewed, err := svc.ReviewBorrowRequest(ctx, mgr3Caller, requests[0].ID, true, types.KBBorrowTargetDepartment, nil, "")
	require.NoError(t, err)
	deptGrantID := *reviewed.GrantID

	// A57①：再分配是【借入部门管理者】的职权——库所属部门的管理者（mgr3）
	// 不能替研发部分配。
	_, err = svc.AssignDepartmentGrant(ctx, mgr3Caller, deptGrantID, []string{"emp"})
	requireForbidden(t, err)

	// 只能分配给借入部门（研发部=2）的成员——emp3 在市场部 → 拒绝。
	_, err = svc.AssignDepartmentGrant(ctx, mgrCaller, deptGrantID, []string{"emp3"})
	require.Error(t, err, "assignees must be members of the borrowing department")

	// 正对照：分配给本部门成员 emp → assign grant，parent_grant_id 指向部门授权。
	assigned, err := svc.AssignDepartmentGrant(ctx, mgrCaller, deptGrantID, []string{"emp"})
	require.NoError(t, err)
	require.Len(t, assigned, 1)
	assert.Equal(t, types.KBGrantKindAssign, assigned[0].GrantKind)
	require.NotNil(t, assigned[0].ParentGrantID)
	assert.Equal(t, deptGrantID, *assigned[0].ParentGrantID)

	// A57③：被指定成员不能再转授——emp 调分配接口 → 403。
	_, err = svc.AssignDepartmentGrant(ctx, empCaller, deptGrantID, []string{"newbie"})
	requireForbidden(t, err)

	// A57⑤：emp 被借调/被分配后试图分享给 B → 403（分享仅限库创建者）。
	_, err = svc.SharePersonalKB(ctx, empCaller, "kb-dept3", "newbie", nil)
	requireForbidden(t, err)

	// A57④：取消部门授权（审批人=授权方）→ assign 子授权级联撤销。
	require.NoError(t, svc.RevokeGrant(ctx, mgr3Caller, deptGrantID))
	grantRepo := repository.NewKBAccessGrantRepository(db)
	child, err := grantRepo.GetByID(ctx, assigned[0].ID)
	require.NoError(t, err)
	assert.Equal(t, types.KBGrantStatusRevoked, child.Status)
}

func TestSharePersonalKB(t *testing.T) {
	svc, _, _ := kbGrantHarness(t)
	ctx := context.Background()
	empCaller := types.Caller{TenantID: 2, UserID: "emp"}

	// A58②：本人分享个人库给同事。
	grant, err := svc.SharePersonalKB(ctx, empCaller, "kb-personal-emp", "newbie", intPtr(30))
	require.NoError(t, err)
	assert.Equal(t, types.KBGrantKindShare, grant.GrantKind)
	require.NotNil(t, grant.GranteeUserID)
	assert.Equal(t, "newbie", *grant.GranteeUserID)
	require.NotNil(t, grant.ExpiresAt)
	assert.Nil(t, grant.ParentGrantID)

	// A58⑥：分享给不存在的用户 → 拒绝。
	_, err = svc.SharePersonalKB(ctx, empCaller, "kb-personal-emp", "ghost", nil)
	require.Error(t, err)

	// A66③：分享给外部租户的用户 → 拒绝（不是本公司员工）。
	_, err = svc.SharePersonalKB(ctx, empCaller, "kb-personal-emp", "outsider", nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "不是本公司员工")

	// A58⑤：被分享人不能再分享给第三方 → 403。
	newbieCaller := types.Caller{TenantID: 1, UserID: "newbie"}
	_, err = svc.SharePersonalKB(ctx, newbieCaller, "kb-personal-emp", "emp3", nil)
	requireForbidden(t, err)

	// 分享别人的个人库 → 403。
	_, err = svc.SharePersonalKB(ctx, newbieCaller, "kb-personal-emp", "emp3", nil)
	requireForbidden(t, err)

	// 分享部门库 → 403（部门库走借调，无分享入口；A57⑤ 同语义）。
	_, err = svc.SharePersonalKB(ctx, empCaller, "kb-dept2", "newbie", nil)
	requireForbidden(t, err)
}

func TestRevokeGrantAndBorrowerCannotRevokeOthers(t *testing.T) {
	svc, db, _ := kbGrantHarness(t)
	ctx := context.Background()
	empCaller := types.Caller{TenantID: 2, UserID: "emp"}

	// emp 分享自己的库 → granted_by=emp，emp 可取消（A58④）。
	grant, err := svc.SharePersonalKB(ctx, empCaller, "kb-personal-emp", "newbie", intPtr(30))
	require.NoError(t, err)
	require.NoError(t, svc.RevokeGrant(ctx, empCaller, grant.ID))
	grantRepo := repository.NewKBAccessGrantRepository(db)
	revoked, err := grantRepo.GetByID(ctx, grant.ID)
	require.NoError(t, err)
	assert.Equal(t, types.KBGrantStatusRevoked, revoked.Status)
	// A58⑦：取消落审计。
	// （audit 断言在 TaskShareAuditTrail 中）

	// 被分享人（newbie）不能取消别人的授权——没有 active 授权行可取消，
	// 直接用 share grant id 再撤一次 → 冲突/未找到。
	err = svc.RevokeGrant(ctx, types.Caller{TenantID: 1, UserID: "newbie"}, grant.ID)
	require.Error(t, err)
}

func TestGrantExpiryPassiveSettlement(t *testing.T) {
	svc, db, _ := kbGrantHarness(t)
	ctx := context.Background()

	// 造一条已过期的 share 授权（grantee=newbie）。
	past := time.Now().Add(-24 * time.Hour)
	expired := &types.KBBorrowGrant{
		KBID: "kb-personal-emp", GrantKind: types.KBGrantKindShare,
		GranteeUserID: strPtr("newbie"), ExpiresAt: &past,
		GrantedBy: "emp", Status: types.KBGrantStatusActive,
	}
	require.NoError(t, db.Create(expired).Error)

	// A56⑨：过期的授权在读取门里不可见。
	grantRepo := repository.NewKBAccessGrantRepository(db)
	ok, err := grantRepo.HasActiveGrantForUser(ctx, "newbie", "kb-personal-emp")
	require.NoError(t, err)
	assert.False(t, ok, "expired grants must not grant access")

	// A56⑦：查询我的授权触发被动结算 → 状态转 expired + 站内通知。
	grants, err := svc.ListMyGrants(ctx, "newbie")
	require.NoError(t, err)
	assert.Empty(t, grants, "expired grants disappear from the visible list")
	var settled types.KBBorrowGrant
	require.NoError(t, db.Where("id = ?", expired.ID).First(&settled).Error)
	assert.Equal(t, types.KBGrantStatusExpired, settled.Status)
	var notifications int64
	require.NoError(t, db.Model(&types.Notification{}).
		Where("user_id = ? AND kind = ?", "newbie", "kb_grant").Count(&notifications).Error)
	assert.Positive(t, notifications, "expiry must notify the grantee")
}

// P0-04 (GO-BIZ-9): ListMyGrants must only settle the caller's own expired grants
// (no global cross-user write), and ApproveWithGrant must atomically roll back
// grant creation when a borrow request was already processed concurrently.
func TestKBBorrowAtomicApprovalAndScopedMyGrantsSettlement(t *testing.T) {
	svc, db, _ := kbGrantHarness(t)
	ctx := context.Background()

	// 1. Scoped settlement: ListMyGrants("newbie") must NOT touch "emp"'s expired grant.
	past := time.Now().UTC().Add(-2 * time.Hour)
	newbieExp := &types.KBBorrowGrant{
		ID: "g-exp-newbie-p004", KBID: "kb-personal-emp", GrantKind: types.KBGrantKindShare,
		GranteeUserID: strPtr("newbie"), ExpiresAt: &past,
		GrantedBy: "emp", Status: types.KBGrantStatusActive,
	}
	otherExp := &types.KBBorrowGrant{
		ID: "g-exp-emp-p004", KBID: "kb-dept3", GrantKind: types.KBGrantKindBorrow,
		GranteeUserID: strPtr("emp"), ExpiresAt: &past,
		GrantedBy: "mgr3", Status: types.KBGrantStatusActive,
	}
	require.NoError(t, db.Create(newbieExp).Error)
	require.NoError(t, db.Create(otherExp).Error)

	_, err := svc.ListMyGrants(ctx, "newbie")
	require.NoError(t, err)

	var newbieRow, otherRow types.KBBorrowGrant
	require.NoError(t, db.Where("id = ?", newbieExp.ID).First(&newbieRow).Error)
	require.NoError(t, db.Where("id = ?", otherExp.ID).First(&otherRow).Error)
	assert.Equal(t, types.KBGrantStatusExpired, newbieRow.Status, "caller's own expired grant is settled")
	assert.Equal(t, types.KBGrantStatusActive, otherRow.Status,
		"other user's expired grant must NOT be modified by caller's GET /mine")

	// 2. Atomic approval tx: if borrow request is no longer pending, ApproveWithGrant rolls back grant creation cleanly.
	empCaller := types.Caller{TenantID: 2, UserID: "emp"}
	reqs, err := svc.CreateBorrowRequest(ctx, empCaller, []string{"kb-dept3"}, intPtr(7), "need access")
	require.NoError(t, err)
	reqID := reqs[0].ID

	// Pre-mark rejected to simulate a losing concurrent approval.
	require.NoError(t, db.Model(&types.KBBorrowRequest{}).
		Where("id = ?", reqID).
		Update("status", types.KBBorrowStatusRejected).Error)

	reqRepo := repository.NewKBBorrowRequestRepository(db)
	orphanCandidate := &types.KBBorrowGrant{
		KBID: "kb-dept3", GrantKind: types.KBGrantKindBorrow,
		GranteeUserID: strPtr("emp"), GrantedBy: "mgr3",
	}
	err = reqRepo.ApproveWithGrant(ctx, reqID, types.KBBorrowTargetSelf, "mgr3", "", orphanCandidate)
	require.ErrorIs(t, err, repository.ErrKBBorrowGrantNotFound)

	var orphanCount int64
	require.NoError(t, db.Model(&types.KBBorrowGrant{}).Where("id = ?", orphanCandidate.ID).Count(&orphanCount).Error)
	assert.Zero(t, orphanCount, "rolled-back approval transaction must leave zero orphan grants")

	// 3. Nil grant validation fails cleanly without panic.
	require.Error(t, reqRepo.ApproveWithGrant(ctx, reqID, types.KBBorrowTargetSelf, "mgr3", "", nil))

	// 4. ListDepartmentBorrowGrants filters expired department grants using UTC without writing DB.
	dept2 := uint64(2)
	expDept := &types.KBBorrowGrant{
		ID: "g-dept-exp-p004", KBID: "kb-dept3", GrantKind: types.KBGrantKindBorrow,
		GranteeTenantID: &dept2, ExpiresAt: &past, GrantedBy: "mgr3", Status: types.KBGrantStatusActive,
	}
	require.NoError(t, db.Create(expDept).Error)
	deptGrants, err := svc.ListDepartmentBorrowGrants(ctx, types.Caller{TenantID: 2, UserID: "mgr"})
	require.NoError(t, err)
	assert.Empty(t, deptGrants, "expired department borrow grant must be filtered out in UTC")
	var stillUntouched types.KBBorrowGrant
	require.NoError(t, db.Where("id = ?", expDept.ID).First(&stillUntouched).Error)
	assert.Equal(t, types.KBGrantStatusActive, stillUntouched.Status, "ListDepartmentBorrowGrants must stay read-only")
}

func strPtr(s string) *string { return &s }

func intPtr(v int) *int { return &v }

// 任务39/A34：审批意见对申请人可见；批准后 view 带授权有效期。
func TestBorrowReviewCommentVisibleToRequester(t *testing.T) {
	svc, _, _ := kbGrantHarness(t)
	ctx := context.Background()
	empCaller := types.Caller{TenantID: 2, UserID: "emp"}
	mgr3Caller := types.Caller{TenantID: 3, UserID: "mgr3"}

	// 拒绝并写审批意见。
	requests, err := svc.CreateBorrowRequest(ctx, empCaller, []string{"kb-dept3"}, intPtr(7), "项目需要")
	require.NoError(t, err)
	rejected, err := svc.ReviewBorrowRequest(ctx, mgr3Caller, requests[0].ID, false, "", nil, "非项目需要，暂不外借")
	require.NoError(t, err)
	require.NotNil(t, rejected.ReviewComment)
	assert.Equal(t, "非项目需要，暂不外借", *rejected.ReviewComment)

	// A34：申请人自查 —— 状态/库名/审批意见/审批人。
	views, err := svc.ListMyBorrowRequests(ctx, "emp")
	require.NoError(t, err)
	require.Len(t, views, 1)
	view := views[0]
	assert.Equal(t, types.KBBorrowStatusRejected, view.Status)
	assert.Equal(t, "市场部库", view.KBName)
	require.NotNil(t, view.ReviewComment)
	assert.Equal(t, "非项目需要，暂不外借", *view.ReviewComment)
	assert.Equal(t, "市场部管理者", view.ReviewedByName)
	assert.Nil(t, view.GrantExpiresAt, "rejected request has no grant expiry")

	// 拒绝后可重新申请（唯一索引只拦 pending）；批准 7 天 → view 带授权到期。
	requests2, err := svc.CreateBorrowRequest(ctx, empCaller, []string{"kb-dept3"}, intPtr(7), "再次申请")
	require.NoError(t, err)
	approved, err := svc.ReviewBorrowRequest(ctx, mgr3Caller, requests2[0].ID, true, types.KBBorrowTargetSelf, intPtr(7), "同意 7 天")
	require.NoError(t, err)
	require.NotNil(t, approved.GrantID)

	views, err = svc.ListMyBorrowRequests(ctx, "emp")
	require.NoError(t, err)
	require.Len(t, views, 2)
	byStatus := map[string]*types.KBBorrowRequestView{}
	for _, v := range views {
		byStatus[v.Status] = v
	}
	approvedView := byStatus[types.KBBorrowStatusApproved]
	require.NotNil(t, approvedView, "approved request must be visible to the requester")
	require.NotNil(t, approvedView.GrantExpiresAt, "approved request surfaces grant expiry (A34)")
	require.NotNil(t, approvedView.ReviewComment)
	assert.Equal(t, "同意 7 天", *approvedView.ReviewComment)
	assert.Equal(t, "市场部库", approvedView.KBName)
}

// 任务175/P2：借调待审队列必须展示申请人姓名，而不是一串 UUID。
func TestListPendingBorrowRequestsFillsRequesterName(t *testing.T) {
	svc, _, _ := kbGrantHarness(t)
	ctx := context.Background()

	requests, err := svc.CreateBorrowRequest(ctx,
		types.Caller{TenantID: 2, UserID: "emp"}, []string{"kb-dept3"}, nil, "需要市场部资料")
	require.NoError(t, err)
	require.Len(t, requests, 1)

	// Username/Email 是 gorm:"-" 非持久化列，仓储层查不出来；这里断言的是
	// 服务层补全真的发生了（而不是碰巧从库里读到）。
	pending, err := svc.ListPendingBorrowRequests(ctx,
		types.Caller{TenantID: 3, UserID: "mgr3"})
	require.NoError(t, err)
	require.Len(t, pending, 1)
	assert.Equal(t, "emp", pending[0].RequesterUserID, "requester_user_id must stay for backward compatibility")
	assert.Equal(t, "研发部员工", pending[0].Username, "审批人必须看到真实姓名")
	assert.Equal(t, "emp@t.local", pending[0].Email)
}

// 任务175/P2 负对照：查不到用户时不能整条队列报错，只保留 UUID 由前端兜底。
func TestListPendingBorrowRequestsToleratesUnknownRequester(t *testing.T) {
	svc, db, _ := kbGrantHarness(t)
	ctx := context.Background()

	requests, err := svc.CreateBorrowRequest(ctx,
		types.Caller{TenantID: 2, UserID: "emp"}, []string{"kb-dept3"}, nil, "")
	require.NoError(t, err)

	// 直接改写申请人 ID 为不存在的用户，模拟账号已注销的历史数据。
	require.NoError(t, db.Model(&types.KBBorrowRequest{}).
		Where("id = ?", requests[0].ID).
		Update("requester_user_id", "ghost-user").Error)

	pending, err := svc.ListPendingBorrowRequests(ctx,
		types.Caller{TenantID: 3, UserID: "mgr3"})
	require.NoError(t, err, "unknown requester must not break the whole queue")
	require.Len(t, pending, 1)
	assert.Equal(t, "ghost-user", pending[0].RequesterUserID)
	assert.Equal(t, "", pending[0].Username, "no profile found → frontend falls back to the id")
}

// 任务203 真机核查回归：target=self 跨部门借调批准后，审批部门管理者必须在 ListGrantedByMe 可见且可随时调用 RevokeGrant 立即撤销，借阅人本人不得伪装授权方调用撤销。
func TestSelfBorrowGrantRevocableByApprovingDeptManager(t *testing.T) {
	svc, db, _ := kbGrantHarness(t)
	ctx := context.Background()
	empCaller := types.Caller{TenantID: 2, UserID: "emp"}
	mgr3Caller := types.Caller{TenantID: 3, UserID: "mgr3"}

	requests, err := svc.CreateBorrowRequest(ctx, empCaller, []string{"kb-dept3"}, intPtr(7), "联调借阅")
	require.NoError(t, err)
	approved, err := svc.ReviewBorrowRequest(ctx, mgr3Caller, requests[0].ID, true, types.KBBorrowTargetSelf, intPtr(7), "同意")
	require.NoError(t, err)
	require.NotNil(t, approved.GrantID)

	grantedByMgr, err := svc.ListGrantedByMe(ctx, "mgr3")
	require.NoError(t, err)
	require.Len(t, grantedByMgr, 1)
	assert.Equal(t, *approved.GrantID, grantedByMgr[0].ID)

	// 借阅人本人不得调用管理侧取消授权
	requireForbidden(t, svc.RevokeGrant(ctx, empCaller, *approved.GrantID))

	// 审批部门管理者可立即取消授权，状态翻转为 revoked
	require.NoError(t, svc.RevokeGrant(ctx, mgr3Caller, *approved.GrantID))
	grantRepo := repository.NewKBAccessGrantRepository(db)
	has, err := grantRepo.HasActiveGrantForUser(ctx, "emp", "kb-dept3")
	require.NoError(t, err)
	assert.False(t, has)
}

// R15-P1-06：普通员工发起借调并由库所属部门管理者批准为「借到本部门」后，
// 借入部门管理者（既非申请人也非审批人）必须能通过 ListDepartmentBorrowGrants 查询到该部门授权并执行二次分配。
func TestTask224_ListDepartmentBorrowGrantsVisibleToBorrowingManager(t *testing.T) {
	svc, _, _ := kbGrantHarness(t)
	ctx := context.Background()
	empCaller := types.Caller{TenantID: 2, UserID: "emp"}
	mgr2Caller := types.Caller{TenantID: 2, UserID: "mgr"}
	mgr3Caller := types.Caller{TenantID: 3, UserID: "mgr3"}

	requests, err := svc.CreateBorrowRequest(ctx, empCaller, []string{"kb-dept3"}, intPtr(14), "研发联调需要市场部资料")
	require.NoError(t, err)
	reviewed, err := svc.ReviewBorrowRequest(ctx, mgr3Caller, requests[0].ID, true, types.KBBorrowTargetDepartment, intPtr(14), "同意借到研发部")
	require.NoError(t, err)
	require.NotNil(t, reviewed.GrantID)

	// 普通员工调用部门授权列表不暴露任何部门级授权，直接尝试分配 → 403
	empDeptGrants, err := svc.ListDepartmentBorrowGrants(ctx, empCaller)
	require.NoError(t, err)
	assert.Empty(t, empDeptGrants)
	_, err = svc.AssignDepartmentGrant(ctx, empCaller, *reviewed.GrantID, []string{"emp"})
	requireForbidden(t, err)

	// 借出方管理者（市场部 mgr3，不是研发部管理者）不应看到借入研发部的待分配授权
	mgr3DeptGrants, err := svc.ListDepartmentBorrowGrants(ctx, mgr3Caller)
	require.NoError(t, err)
	assert.Empty(t, mgr3DeptGrants)

	// 借入方管理者（研发部 mgr）可见并可直接分配给本部门成员
	mgr2DeptGrants, err := svc.ListDepartmentBorrowGrants(ctx, mgr2Caller)
	require.NoError(t, err)
	require.Len(t, mgr2DeptGrants, 1)
	assert.Equal(t, *reviewed.GrantID, mgr2DeptGrants[0].ID)
	assert.Equal(t, "市场部库", mgr2DeptGrants[0].KBName)
	require.NotNil(t, mgr2DeptGrants[0].GranteeTenantID)
	assert.Equal(t, uint64(2), *mgr2DeptGrants[0].GranteeTenantID)

	assigned, err := svc.AssignDepartmentGrant(ctx, mgr2Caller, mgr2DeptGrants[0].ID, []string{"emp"})
	require.NoError(t, err)
	require.Len(t, assigned, 1)
}
