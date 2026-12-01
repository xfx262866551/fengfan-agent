package service

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type orgChangeCall struct {
	companyTenantID uint64
	reason          string
}

type recordingOrgNotifier struct {
	calls []orgChangeCall
	check func(companyTenantID uint64, reason string)
}

func (n *recordingOrgNotifier) NotifyOrgChanged(companyTenantID uint64, reason string) {
	if n.check != nil {
		n.check(companyTenantID, reason)
	}
	n.calls = append(n.calls, orgChangeCall{companyTenantID: companyTenantID, reason: reason})
}

type fixedOrgRootRepo struct{ rootID uint64 }

func (r fixedOrgRootRepo) GetCompanyRootTenant(context.Context) (*types.Tenant, error) {
	return &types.Tenant{ID: r.rootID}, nil
}

func requireOrgCalls(t *testing.T, notifier *recordingOrgNotifier, rootID uint64, reasons ...string) {
	t.Helper()
	require.Len(t, notifier.calls, len(reasons))
	for i, reason := range reasons {
		require.Equal(t, orgChangeCall{companyTenantID: rootID, reason: reason}, notifier.calls[i])
	}
}

func TestTenantMemberOrgChangeNotifications(t *testing.T) {
	repo := newFakeRepo()
	svc := NewTenantMemberService(repo, nil, nil, nil).(*tenantMemberService)
	svc.SetCompanyRootTenantResolver(fixedOrgRootRepo{rootID: 42})
	notifier := &recordingOrgNotifier{}
	svc.SetOrgChangeNotifier(notifier)
	ctx := context.WithValue(context.Background(), types.UserIDContextKey, "admin")

	_, err := svc.AddMember(ctx, "alice", 42, types.TenantRoleContributor, nil)
	require.NoError(t, err)
	_, err = svc.EnsureOwner(ctx, "owner", 42)
	require.NoError(t, err)
	_, err = svc.EnsureOwner(ctx, "owner", 42)
	require.NoError(t, err)
	require.NoError(t, svc.UpdateRole(ctx, "alice", 42, types.TenantRoleAdmin))
	require.NoError(t, svc.UpdateRole(ctx, "alice", 42, types.TenantRoleAdmin))
	require.NoError(t, svc.RemoveMember(ctx, "alice", 42))
	require.Error(t, svc.RemoveMember(ctx, "bob", 42))

	// Self-removal (the Leave endpoint) takes the same single broadcast path.
	_, err = svc.AddMember(ctx, "leaver", 42, types.TenantRoleViewer, nil)
	require.NoError(t, err)
	leaveCtx := context.WithValue(ctx, types.UserIDContextKey, "leaver")
	require.NoError(t, svc.RemoveMember(leaveCtx, "leaver", 42))

	requireOrgCalls(t, notifier, 42,
		"member.added", "member.owner_ensured", "member.role_changed", "member.removed",
		"member.added", "member.removed")
}

func TestTenantMemberOrgChangeNotificationSeesCommittedWriteAndSkipsFailures(t *testing.T) {
	repo := newFakeRepo()
	svc := NewTenantMemberService(repo, nil, nil, nil).(*tenantMemberService)
	svc.SetCompanyRootTenantResolver(fixedOrgRootRepo{rootID: 7})
	var notifier *recordingOrgNotifier
	notifier = &recordingOrgNotifier{check: func(rootID uint64, reason string) {
		member, err := repo.Get(context.Background(), "alice", 7)
		require.NoError(t, err)
		switch reason {
		case "member.added", "member.role_changed":
			require.NotNil(t, member, "notification must follow the repository write")
			wantRole := types.TenantRoleAdmin
			if len(notifier.calls) > 0 {
				wantRole = types.TenantRoleViewer
			}
			require.Equal(t, wantRole, member.Role)
		case "member.removed":
			require.Nil(t, member, "notification must follow soft deletion")
		}
	}}
	svc.SetOrgChangeNotifier(notifier)
	ctx := context.Background()
	_, err := svc.AddMember(ctx, "alice", 7, types.TenantRoleAdmin, nil)
	require.NoError(t, err)

	repo.failUpdateRole = errors.New("update failed")
	require.Error(t, svc.UpdateRole(ctx, "alice", 7, types.TenantRoleViewer))
	repo.failUpdateRole = nil
	require.NoError(t, svc.UpdateRole(ctx, "alice", 7, types.TenantRoleViewer))
	repo.failSoftDelete = errors.New("delete failed")
	require.Error(t, svc.RemoveMember(ctx, "alice", 7))
	repo.failSoftDelete = nil
	require.NoError(t, svc.RemoveMember(ctx, "alice", 7))
	require.Len(t, notifier.calls, 3)
}

func TestOrgStructureMemberActionsNotifyExactlyOnce(t *testing.T) {
	svc, _, db := newOrgHarness(t, true)
	org := svc.(*orgStructureService)
	notifier := &recordingOrgNotifier{}
	org.SetOrgChangeNotifier(notifier)
	org.memberSvc.(*tenantMemberService).SetOrgChangeNotifier(notifier)
	org.memberSvc.(*tenantMemberService).SetCompanyRootTenantResolver(repository.NewTenantRepository(db))
	org.tenantSvc.(*tenantService).SetOrgChangeNotifier(notifier)
	ctx := context.Background()

	_, err := svc.CreateDepartment(ctx, orgAdminCaller(), "新部门")
	require.NoError(t, err)
	_, err = svc.SetDepartmentManager(ctx, orgAdminCaller(), 2, "emp")
	require.NoError(t, err)
	_, err = svc.SetDepartmentManager(ctx, orgAdminCaller(), 2, "emp")
	require.NoError(t, err)
	require.NoError(t, svc.UnsetDepartmentManager(ctx, orgAdminCaller(), 2, "emp"))
	_, err = svc.CreateJoinRequest(ctx, types.Caller{TenantID: 1, UserID: "newbie"}, 2, "join")
	require.NoError(t, err)
	requests, err := svc.ListPendingJoinRequests(ctx, orgAdminCaller())
	require.NoError(t, err)
	require.Len(t, requests, 1)
	_, err = svc.ReviewJoinRequest(ctx, orgAdminCaller(), requests[0].ID, true)
	require.NoError(t, err)
	requireOrgCalls(t, notifier, 1,
		"tenant.created", "member.role_changed", "member.role_changed", "member.added")
}

func TestTenantCreateOrgNotificationOnlyForNewDepartment(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Tenant{}))
	svc := NewTenantService(repository.NewTenantRepository(db), nil, nil).(*tenantService)
	notifier := &recordingOrgNotifier{check: func(rootID uint64, reason string) {
		var count int64
		require.NoError(t, db.Model(&types.Tenant{}).Where("parent_id = ?", rootID).Count(&count).Error)
		require.Equal(t, int64(1), count)
	}}
	svc.SetOrgChangeNotifier(notifier)
	ctx := context.Background()
	root, err := svc.CreateTenant(ctx, &types.Tenant{Name: "root"})
	require.NoError(t, err)
	require.Empty(t, notifier.calls)
	_, err = svc.CreateTenant(ctx, &types.Tenant{Name: "dept", ParentID: &root.ID})
	require.NoError(t, err)
	requireOrgCalls(t, notifier, root.ID, "tenant.created")
}

func TestOrgLifecycleOrgChangeNotifications(t *testing.T) {
	h := newLifecycleHarness(t)
	notifier := &recordingOrgNotifier{check: func(rootID uint64, reason string) {
		require.Equal(t, uint64(1), rootID)
		var member types.TenantMember
		err := h.db.Where("user_id = ? AND tenant_id = ?", "emp-a", 11).First(&member).Error
		if reason == "member.offboarded" || reason == "member.department_transferred" {
			require.ErrorIs(t, err, gorm.ErrRecordNotFound)
		}
	}}
	h.svc.(*orgLifecycleService).SetOrgChangeNotifier(notifier)
	caller := types.Caller{TenantID: 1, UserID: "admin-1", Role: types.TenantRoleOwner}
	ctx := context.Background()

	_, err := h.svc.OffboardMember(ctx, caller, "emp-a", &types.OffboardMemberRequest{
		AssetStrategy: types.OffboardAssetStrategyArchive,
	})
	require.NoError(t, err)
	requireOrgCalls(t, notifier, 1, "member.offboarded")

	_, err = h.svc.TransferDepartment(ctx, caller, "emp-b", &types.TransferDepartmentRequest{TargetDepartmentID: 11})
	require.NoError(t, err)
	requireOrgCalls(t, notifier, 1, "member.offboarded", "member.department_transferred")

	_, err = h.svc.TransferDepartment(ctx, caller, "emp-b", &types.TransferDepartmentRequest{TargetDepartmentID: 11})
	require.Error(t, err)
	_, err = h.svc.OffboardMember(ctx, caller, "missing", &types.OffboardMemberRequest{
		AssetStrategy: types.OffboardAssetStrategyArchive,
	})
	require.Error(t, err)
	require.Len(t, notifier.calls, 2)
}

func openDirectoryNotificationDB(t *testing.T) (*gorm.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "directory.db")
	db, err := gorm.Open(sqlite.Open(path+"?_journal_mode=WAL"), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Tenant{}, &types.TenantMember{}, &types.ExternalOrgNode{}, &types.ExternalIdentity{}))
	require.NoError(t, db.Exec(`CREATE UNIQUE INDEX uq_tenants_single_root ON tenants ((1)) WHERE parent_id IS NULL AND deleted_at IS NULL;`).Error)
	return db, path
}

func TestDingTalkOrgChangeNotificationCountsChangesAndRunsPostCommit(t *testing.T) {
	db, path := openDirectoryNotificationDB(t)
	dir, prov := baseSnapshot()
	s := newDingTalkDirectorySync(db, dir, prov, nil)
	observer, err := gorm.Open(sqlite.Open(path+"?_journal_mode=WAL"), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	observerSQL, err := observer.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = observerSQL.Close() })
	writerSQL, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = writerSQL.Close() })
	var notifier *recordingOrgNotifier
	notifier = &recordingOrgNotifier{check: func(rootID uint64, reason string) {
		require.NotZero(t, rootID)
		wantRole := types.TenantRoleContributor
		if len(notifier.calls) > 0 {
			wantRole = types.TenantRoleAdmin
		}
		var member types.TenantMember
		err := observer.Where("user_id = ? AND tenant_id = (SELECT tenant_id FROM external_org_nodes WHERE external_dept_id = '10')", "user-dev1").First(&member).Error
		// A separate WAL reader cannot see uncommitted transaction writes.
		require.NoError(t, err)
		require.Equal(t, wantRole, member.Role)
	}}
	s.SetOrgChangeNotifier(notifier)
	_, err = s.Sync(context.Background())
	require.NoError(t, err)
	require.Len(t, notifier.calls, 1)

	// Same snapshot: identity timestamp refreshes alone must stay silent.
	_, err = s.Sync(context.Background())
	require.NoError(t, err)
	require.Len(t, notifier.calls, 1)

	// Role-only change: exactly one notification after the role is visible.
	dir.users[1].Leader = true
	result, err := s.Sync(context.Background())
	require.NoError(t, err)
	require.Len(t, notifier.calls, 2)
	require.Equal(t, 2, result.MembershipsUpdated)

	// Parent-only change: exactly one notification.
	dir.depts[1].ParentID = "20"
	_, err = s.Sync(context.Background())
	require.NoError(t, err)
	require.Len(t, notifier.calls, 3)
}

func TestDingTalkOrgChangeNotificationSilentOnRollback(t *testing.T) {
	db := newSyncDB(t)
	dir, prov := baseSnapshot()
	s := newDingTalkDirectorySync(db, dir, prov, &failingDirectorySink{})
	notifier := &recordingOrgNotifier{}
	s.SetOrgChangeNotifier(notifier)
	_, err := s.Sync(context.Background())
	require.Error(t, err)
	require.Empty(t, notifier.calls)
}

type failingDirectorySink struct{}

func (*failingDirectorySink) UserAddedToTenant(context.Context, uint64, string) error {
	return fmt.Errorf("sink unavailable")
}
func (*failingDirectorySink) UserRemovedFromTenant(context.Context, uint64, string) error { return nil }
func (*failingDirectorySink) TenantDeactivated(context.Context, uint64) error             { return nil }
