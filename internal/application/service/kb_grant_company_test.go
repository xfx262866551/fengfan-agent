package service

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func requireGrantCounts(t *testing.T, db *gorm.DB, grants, notifications int64) {
	t.Helper()
	var count int64
	require.NoError(t, db.Unscoped().Model(&types.KBBorrowGrant{}).Count(&count).Error)
	require.Equal(t, grants, count)
	require.NoError(t, db.Unscoped().Model(&types.Notification{}).Count(&count).Error)
	require.Equal(t, notifications, count)
}

func TestR26BorrowInboxAndExpiry(t *testing.T) {
	api, db, _ := kbGrantHarness(t)
	svc := api.(*kbBorrowService)
	ctx := context.Background()
	manager := types.Caller{TenantID: 3, UserID: "mgr3"}
	emp := types.Caller{TenantID: 2, UserID: "emp"}
	for _, approve := range []bool{false, true} {
		reqs, err := api.CreateBorrowRequest(ctx, emp, []string{"kb-dept3", "kb-dept3"}, intPtr(1), "")
		require.NoError(t, err)
		require.Len(t, reqs, 1)
		id := reqs[0].ID
		var rows []types.Notification
		require.NoError(t, db.Where("source_id = ?", id).Find(&rows).Error)
		require.Len(t, rows, 1)
		require.Equal(t, "mgr3", rows[0].UserID)
		require.EqualValues(t, 3, rows[0].TenantID)
		require.Equal(t, "kb_borrow_request", rows[0].SourceType)
		inbox := NewNotificationService(db)
		managerCtx := context.WithValue(ctx, types.CallerContextKey, manager)
		var unread int64
		require.NoError(t, inbox.history(managerCtx).
			Where("source_id = ? AND read_at IS NULL", id).Count(&unread).Error)
		require.EqualValues(t, 1, unread)
		reviewed, err := api.ReviewBorrowRequest(ctx, manager, id, approve, "", nil, "")
		require.NoError(t, err)
		var result types.Notification
		require.NoError(t, db.Where("tenant_id = 2 AND user_id = 'emp' AND source_id = ?", id).First(&result).Error)
		if !approve {
			require.Equal(t, types.KBBorrowStatusRejected, reviewed.Status)
			require.Contains(t, result.Title, "拒绝")
			continue
		}
		require.Equal(t, types.KBBorrowStatusApproved, reviewed.Status)
		require.Contains(t, result.Title, "批准")
		require.NotNil(t, reviewed.GrantID)
		past := time.Now().UTC().Add(-time.Hour)
		require.NoError(t, db.Model(&types.KBBorrowGrant{}).Where("id = ?", *reviewed.GrantID).
			Update("expires_at", past).Error)
		dept := uint64(2)
		require.NoError(t, db.Create(&types.KBBorrowGrant{
			ID: "due-dept", KBID: "kb-dept3", GrantKind: types.KBGrantKindBorrow,
			GranteeTenantID: &dept, ExpiresAt: &past, GrantedBy: "mgr3", Status: types.KBGrantStatusActive,
		}).Error)
		for _, want := range []int{2, 0} {
			n, err := svc.SettleExpiredGrants(ctx)
			require.NoError(t, err)
			require.Equal(t, want, n)
		}
		var notices []types.Notification
		require.NoError(t, db.Where("kind = 'kb_grant'").Order("user_id").Find(&notices).Error)
		require.Len(t, notices, 2)
		require.Equal(t, "emp", notices[0].UserID)
		require.Equal(t, *reviewed.GrantID, notices[0].SourceID)
		require.Equal(t, "mgr", notices[1].UserID)
		require.Equal(t, "due-dept", notices[1].SourceID)
		require.EqualValues(t, 2, notices[1].TenantID)
	}
}

func TestR26InboxFailureRollsBack(t *testing.T) {
	svc, db, _ := kbGrantHarness(t)
	ctx := context.Background()
	create := func() ([]*types.KBBorrowRequest, error) {
		return svc.CreateBorrowRequest(ctx, types.Caller{TenantID: 2, UserID: "emp"}, []string{"kb-dept3"}, nil, "")
	}
	block := func() {
		require.NoError(t, db.Exec(`CREATE TRIGGER block_notice BEFORE INSERT ON notifications
			BEGIN SELECT RAISE(ABORT, 'inbox unavailable'); END`).Error)
	}
	block()
	_, err := create()
	require.ErrorContains(t, err, "inbox unavailable")
	require.NoError(t, db.Exec("DROP TRIGGER block_notice").Error)
	reqs, err := create()
	require.NoError(t, err)
	block()
	for _, approve := range []bool{false, true} {
		reviewer := types.Caller{TenantID: 3, UserID: "mgr3"}
		_, err = svc.ReviewBorrowRequest(ctx, reviewer, reqs[0].ID, approve, "", nil, "")
		require.ErrorContains(t, err, "inbox unavailable")
		row, err := repository.NewKBBorrowRequestRepository(db).GetByID(ctx, reqs[0].ID)
		require.NoError(t, err)
		require.Equal(t, types.KBBorrowStatusPending, row.Status)
		requireGrantCounts(t, db, 0, 1)
	}
}

func TestKBGrantCompanyBoundary(t *testing.T) {
	svc, db, audit := kbGrantHarness(t)
	ctx := context.Background()
	emp := types.Caller{UserID: "emp", TenantID: 2}
	const personal = "kb-personal-emp"
	for _, uid := range []string{"newbie", "outsider"} {
		_, err := svc.SharePersonalKB(ctx, emp, personal, uid, intPtr(1))
		requireForbidden(t, err)
		_, err = svc.CreateBorrowRequest(ctx, types.Caller{UserID: uid, TenantID: 99}, []string{"kb-dept3"}, intPtr(1), "")
		requireForbidden(t, err)
	}
	for _, days := range []int{-1, 0} {
		_, err := svc.SharePersonalKB(ctx, emp, personal, "emp3", &days)
		require.Error(t, err)
		_, err = svc.CreateBorrowRequest(ctx, emp, []string{"kb-dept3"}, &days, "")
		require.Error(t, err)
	}
	require.NoError(t, db.Model(&types.KnowledgeBase{}).Where("id = ?", personal).Update("tenant_id", 99).Error)
	_, err := svc.SharePersonalKB(ctx, emp, personal, "emp3", nil)
	requireForbidden(t, err)
	require.NoError(t, db.Model(&types.Tenant{}).Where("id = ?", 3).Update("parent_id", 99).Error)
	_, err = svc.CreateBorrowRequest(ctx, emp, []string{"kb-dept4", "kb-dept3"}, nil, "")
	requireForbidden(t, err)
	var count int64
	require.NoError(t, db.Model(&types.KBBorrowRequest{}).Count(&count).Error)
	require.Zero(t, count)
	requireGrantCounts(t, db, 0, 0)
	require.Empty(t, audit.entries)
}

func TestKBGrantApprovalRechecksMembership(t *testing.T) {
	svc, db, audit := kbGrantHarness(t)
	ctx := context.Background()
	emp := types.Caller{UserID: "emp", TenantID: 2}
	mgr := types.Caller{UserID: "mgr3", TenantID: 3}
	reqs, err := svc.CreateBorrowRequest(ctx, emp, []string{"kb-dept3"}, intPtr(1), "")
	require.NoError(t, err)
	require.Len(t, audit.entries, 1)
	require.Equal(t, types.AuditActionKBBorrowRequested, audit.entries[0].Action)
	_, err = svc.ReviewBorrowRequest(ctx, mgr, reqs[0].ID, true, "", intPtr(0), "")
	require.Error(t, err)
	require.NoError(t, db.Model(&types.TenantMember{}).Where("user_id = ?", "emp").
		Update("status", types.TenantMemberStatusSuspended).Error)
	for _, target := range []string{types.KBBorrowTargetSelf, types.KBBorrowTargetDepartment} {
		_, err = svc.ReviewBorrowRequest(ctx, mgr, reqs[0].ID, true, target, nil, "")
		requireForbidden(t, err)
	}
	req, err := repository.NewKBBorrowRequestRepository(db).GetByID(ctx, reqs[0].ID)
	require.NoError(t, err)
	require.Equal(t, types.KBBorrowStatusPending, req.Status)
	requireGrantCounts(t, db, 0, 1) // Only the original manager notice.
	require.Len(t, audit.entries, 1)
}

func TestKBGrantBatchRejectsExternalBeforeAssignment(t *testing.T) {
	svc, db, _ := kbGrantHarness(t)
	ctx := context.Background()
	borrower := types.Caller{UserID: "mgr", TenantID: 2}
	owner := types.Caller{UserID: "mgr3", TenantID: 3}
	reqs, err := svc.(*kbBorrowService).CreateBorrowRequestWithTarget(
		ctx, borrower, []string{"kb-dept3"}, intPtr(1), "", types.KBBorrowTargetDepartment,
	)
	require.NoError(t, err)
	req, err := svc.ReviewBorrowRequest(ctx, owner, reqs[0].ID, true, "", nil, "")
	require.NoError(t, err)
	require.NotNil(t, req.GrantID)
	requireGrantCounts(t, db, 1, 2)
	_, err = svc.AssignDepartmentGrant(ctx, borrower, *req.GrantID, []string{"emp", "outsider"})
	require.Error(t, err)
	requireGrantCounts(t, db, 1, 2)
}

func TestKBGrantRevocationAndExpiryAudit(t *testing.T) {
	svc, db, audit := kbGrantHarness(t)
	ctx := context.Background()
	emp := types.Caller{UserID: "emp", TenantID: 2}
	const personal = "kb-personal-emp"
	grant, err := svc.SharePersonalKB(ctx, emp, personal, "emp3", intPtr(1))
	require.NoError(t, err)
	requireGrantCounts(t, db, 1, 1)
	require.NotNil(t, grant.ExpiresAt)
	require.WithinDuration(t, time.Now().AddDate(0, 0, 1), *grant.ExpiresAt, time.Minute)
	repo := repository.NewKBAccessGrantRepository(db)
	active, err := repo.HasActiveGrantForUser(ctx, "emp3", personal)
	require.NoError(t, err)
	require.True(t, active)
	_, err = svc.SharePersonalKB(ctx, types.Caller{UserID: "emp3", TenantID: 3}, personal, "mgr", nil)
	requireForbidden(t, err)
	requireGrantCounts(t, db, 1, 1)
	requireForbidden(t, svc.RevokeGrant(ctx, types.Caller{UserID: "outsider", TenantID: 99}, grant.ID))
	require.NoError(t, svc.RevokeGrant(ctx, emp, grant.ID))
	active, err = repo.HasActiveGrantForUser(ctx, "emp3", personal)
	require.NoError(t, err)
	require.False(t, active)
	grant, err = svc.SharePersonalKB(ctx, emp, personal, "admin", intPtr(1))
	require.NoError(t, err)
	// UTC: ExpireDue compares against time.Now().UTC(); SQLite compares the
	// stored text, so a local-offset timestamp would not be seen as expired.
	require.NoError(t, db.Model(grant).Update("expires_at", time.Now().UTC().Add(-time.Hour)).Error)
	for range 2 {
		_, err = svc.ListMyGrants(ctx, "admin")
		require.NoError(t, err)
	}
	require.Len(t, audit.entries, 4)
	require.Equal(t, types.AuditActionKBShareAdded, audit.entries[0].Action)
	require.Equal(t, types.AuditActionKBShareRemoved, audit.entries[1].Action)
	require.Equal(t, types.AuditActionKBGrantExpired, audit.entries[3].Action)
	require.Equal(t, grant.ID, audit.entries[3].TargetID)
	require.EqualValues(t, 2, audit.entries[3].TenantID)
}

func TestKBOrganizationShareCompanyBoundary(t *testing.T) {
	shares, db, _ := newPersonalShareHarness(t)
	seedEnterpriseKB(t, db)
	require.NoError(t, db.AutoMigrate(&types.Tenant{}, &types.TenantMember{}, &types.User{}))
	root := uint64(9)
	require.NoError(t, db.Create(&types.Tenant{ID: root, Name: "company"}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 7, Name: "department", ParentID: &root}).Error)
	require.NoError(t, db.Create(&types.TenantMember{TenantID: root, UserID: "u9", Role: types.TenantRoleOwner,
		Status: types.TenantMemberStatusActive}).Error)
	members := NewTenantMemberService(repository.NewTenantMemberRepository(db), nil, nil, nil)
	WireEnterpriseKBHierarchyGate(&knowledgeBaseService{kbShareService: shares}, db, &orgFlagStub{enabled: true}, members)
	ctx := context.Background()
	share, err := shares.ShareKnowledgeBase(ctx, "enterprise-kb", "org", "u9", root, types.OrgRoleViewer)
	require.NoError(t, err)
	_, allowed, err := shares.CheckTenantKBPermission(ctx, "enterprise-kb", 7, types.TenantRoleViewer)
	require.NoError(t, err)
	require.True(t, allowed)
	require.NoError(t, db.Model(&types.Tenant{}).Where("id = ?", 7).Update("parent_id", 99).Error)
	_, allowed, err = shares.CheckTenantKBPermission(ctx, "enterprise-kb", 7, types.TenantRoleViewer)
	require.NoError(t, err)
	require.False(t, allowed)
	_, err = shares.ShareKnowledgeBase(ctx, "enterprise-kb", "org", "u9", root, types.OrgRoleViewer)
	require.ErrorIs(t, err, ErrSharePermissionDenied)
	err = shares.UpdateSharePermission(ctx, share.ID, types.OrgRoleViewer, "u9", root)
	require.ErrorIs(t, err, ErrSharePermissionDenied)
}
