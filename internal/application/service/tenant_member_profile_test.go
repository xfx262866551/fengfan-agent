package service

import (
	"context"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func newMemberProfileHarness(t *testing.T) (*tenantMemberService, *gorm.DB, *stubAuditService) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Tenant{}, &types.TenantMember{}))
	rootID := uint64(1)
	require.NoError(t, db.Create(&types.Tenant{ID: 1, Name: "公司"}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 2, Name: "研发部", ParentID: &rootID}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 3, Name: "市场部", ParentID: &rootID}).Error)
	for _, member := range []*types.TenantMember{
		{UserID: "root-admin", TenantID: 1, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive},
		{UserID: "dept-admin", TenantID: 2, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
		{UserID: "employee", TenantID: 2, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
		{UserID: "other", TenantID: 3, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
		{UserID: "suspended", TenantID: 2, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusSuspended},
	} {
		require.NoError(t, db.Create(member).Error)
	}
	audit := &stubAuditService{}
	repo := repository.NewTenantMemberRepository(db)
	svc, _ := NewTenantMemberServiceForContainer(repo, audit, nil, nil, repository.NewTenantRepository(db))
	return svc.(*tenantMemberService), db, audit
}

func memberProfileContext(tenantID uint64, userID string, role types.TenantRole) context.Context {
	return types.WithCaller(context.Background(), types.Caller{TenantID: tenantID, UserID: userID, Role: role})
}

func TestMemberProfileCompanyAndDepartmentAdminUpdateAuditNotify(t *testing.T) {
	svc, db, audit := newMemberProfileHarness(t)
	notifier := &orgOfficeNotifierStub{}
	svc.SetOrgChangeNotifier(notifier)
	title := "高级后端工程师"
	category := types.JobCategoryEngineering
	seat := 7

	updated, err := svc.UpdateProfile(memberProfileContext(1, "root-admin", types.TenantRoleOwner),
		"employee", 1, types.MemberProfileUpdate{JobTitle: &title, JobCategory: &category, SeatIndex: &seat})
	require.NoError(t, err)
	assert.Equal(t, title, updated.JobTitle)
	assert.Equal(t, category, updated.JobCategory)
	assert.Equal(t, seat, updated.SeatIndex)
	var persisted types.TenantMember
	require.NoError(t, db.Where("user_id = ? AND tenant_id = ?", "employee", 2).First(&persisted).Error)
	assert.Equal(t, title, persisted.JobTitle)
	assert.Equal(t, category, persisted.JobCategory)
	assert.Equal(t, seat, persisted.SeatIndex)
	require.NotEmpty(t, audit.entries)
	assert.Equal(t, types.AuditActionMemberProfileUpdated, audit.entries[len(audit.entries)-1].Action)
	assert.Equal(t, "employee", audit.entries[len(audit.entries)-1].TargetUserID)
	assert.Equal(t, []string{"member.profile_updated"}, notifier.calls)

	title = "部门管理员"
	_, err = svc.UpdateProfile(memberProfileContext(2, "dept-admin", types.TenantRoleAdmin),
		"employee", 2, types.MemberProfileUpdate{JobTitle: &title})
	require.NoError(t, err)
	assert.Len(t, notifier.calls, 2)
}

func TestMemberProfileRBAC(t *testing.T) {
	svc, _, _ := newMemberProfileHarness(t)
	title := "非法改岗"
	for _, tc := range []struct {
		name     string
		caller   context.Context
		targetID string
		tenantID uint64
	}{
		{name: "employee", caller: memberProfileContext(2, "employee", types.TenantRoleContributor), targetID: "other", tenantID: 3},
		{name: "cross_department", caller: memberProfileContext(2, "dept-admin", types.TenantRoleAdmin), targetID: "other", tenantID: 3},
		{name: "cross_department_same_path", caller: memberProfileContext(2, "dept-admin", types.TenantRoleAdmin), targetID: "other", tenantID: 2},
		{name: "department_admin_root_member", caller: memberProfileContext(2, "dept-admin", types.TenantRoleAdmin), targetID: "root-admin", tenantID: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.UpdateProfile(tc.caller, tc.targetID, tc.tenantID, types.MemberProfileUpdate{JobTitle: &title})
			requireForbidden(t, err)
		})
	}
}

func TestMemberProfileValidationAndInactiveTarget(t *testing.T) {
	svc, _, audit := newMemberProfileHarness(t)
	ctx := memberProfileContext(1, "root-admin", types.TenantRoleOwner)
	longTitle := strings.Repeat("字", 65)
	badCategory := types.JobCategory("invalid")
	badSeat := 1000
	for _, req := range []types.MemberProfileUpdate{
		{JobTitle: &longTitle},
		{JobCategory: &badCategory},
		{SeatIndex: &badSeat},
		{},
	} {
		_, err := svc.UpdateProfile(ctx, "employee", 2, req)
		require.Error(t, err)
		var appErr *apperrors.AppError
		require.ErrorAs(t, err, &appErr)
		assert.Equal(t, 400, appErr.HTTPCode)
	}
	validSeat := 1
	_, err := svc.UpdateProfile(ctx, "suspended", 2, types.MemberProfileUpdate{SeatIndex: &validSeat})
	require.ErrorIs(t, err, ErrMembershipNotFound)
	assert.Empty(t, audit.entries)
}

func TestTenantMemberRepositoryUpdateProfileScopedAndRowsAffected(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.TenantMember{}))
	require.NoError(t, db.Create(&types.TenantMember{
		UserID: "u1", TenantID: 2, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive,
	}).Error)
	repo := repository.NewTenantMemberRepository(db)
	require.NoError(t, repo.UpdateProfile(context.Background(), "u1", 2, map[string]any{
		"job_title": "工程师", "job_category": types.JobCategoryEngineering, "seat_index": 9,
	}))
	var member types.TenantMember
	require.NoError(t, db.Where("user_id = ? AND tenant_id = ?", "u1", 2).First(&member).Error)
	assert.Equal(t, "工程师", member.JobTitle)
	assert.Equal(t, 9, member.SeatIndex)
	assert.ErrorIs(t, repo.UpdateProfile(context.Background(), "u1", 3, map[string]any{"seat_index": 10}), gorm.ErrRecordNotFound)
	assert.Error(t, repo.UpdateProfile(context.Background(), "u1", 2, map[string]any{"role": types.TenantRoleOwner}))
}
