package service

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type stubOrgEnabledSettings struct {
	interfaces.SystemSettingService
}

func (s *stubOrgEnabledSettings) GetBool(_ context.Context, key string, _ string, def bool) bool {
	if key == types.OrgStructureSettingKey {
		return true
	}
	return def
}

func TestOrgJoinRequestListIncludesApplicantNameAndEmail(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.Tenant{},
		&types.TenantMember{},
		&types.User{},
		&types.DepartmentJoinRequest{},
	))

	rootID := uint64(1)
	require.NoError(t, db.Create(&types.Tenant{ID: 1, Name: "风帆科技", Status: types.DepartmentStatusActive}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 11, Name: "研发部", ParentID: &rootID, Status: types.DepartmentStatusActive}).Error)

	now := time.Now().UTC()
	require.NoError(t, db.Create(&types.User{
		ID: "admin-1", Username: "公司管理员", Email: "admin@fengfan.local", PasswordHash: "x", TenantID: 1, IsActive: true,
	}).Error)
	require.NoError(t, db.Create(&types.User{
		ID: "req-uuid-1234", Username: "陈小华", Email: "chenxiaohua@fengfan.local", PasswordHash: "x", TenantID: 1, IsActive: true,
	}).Error)
	require.NoError(t, db.Create(&types.TenantMember{
		UserID: "admin-1", TenantID: 1, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive, JoinedAt: now,
	}).Error)
	require.NoError(t, db.Create(&types.DepartmentJoinRequest{
		ID:           "jr-1",
		UserID:       "req-uuid-1234",
		DeptTenantID: 11,
		Reason:       "调入研发部",
		Status:       types.DepartmentJoinStatusPending,
		CreatedAt:    now,
	}).Error)

	tenantRepo := repository.NewTenantRepository(db)
	memberRepo := repository.NewTenantMemberRepository(db)
	memberSvc := NewTenantMemberService(memberRepo, nil, nil, nil)
	userRepo := repository.NewUserRepository(db)
	tokenRepo := repository.NewAuthTokenRepository(db)
	userSvc := NewUserService(nil, userRepo, tokenRepo, NewTenantService(tenantRepo, nil, nil), memberSvc, nil)

	orgSvc := NewOrgStructureService(tenantRepo, nil, memberSvc, &stubOrgEnabledSettings{}, nil, userSvc, nil, db)

	items, err := orgSvc.ListPendingJoinRequests(context.Background(), types.Caller{UserID: "admin-1"})
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "req-uuid-1234", items[0].UserID)
	require.Equal(t, "陈小华", items[0].Username)
	require.Equal(t, "chenxiaohua@fengfan.local", items[0].Email)
}
