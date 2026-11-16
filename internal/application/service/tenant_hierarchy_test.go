package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// 任务54（A49①②）：三层租户结构的应用层校验。
// 单一根租户由迁移唯一索引保证（见 database 包 migration_org_structure_test.go）；
// 「禁止三级租户」是跨行引用，DB 索引拦不住，必须由
// tenantService.validateTenantParentHierarchy 在 Create/Update 两个入口拦截。
func newTenantHierarchyHarness(t *testing.T) interfaces.TenantService {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Tenant{}))

	companyRoot := uint64(1)
	for _, tenant := range []*types.Tenant{
		{ID: 1, Name: "company"},
		{ID: 2, Name: "dept-a", ParentID: &companyRoot},
		{ID: 3, Name: "dept-b", ParentID: &companyRoot},
	} {
		require.NoError(t, db.Create(tenant).Error)
	}

	// storageRepo 传 nil：CreateTenant 对 nil 安全，跳过默认存储后端创建；
	// settings 传 nil：ResolveDefaultTenantStorageQuota 对 nil 安全。
	return NewTenantService(repository.NewTenantRepository(db), nil, nil)
}

func requireValidationError(t *testing.T, err error) {
	t.Helper()
	require.Error(t, err)
	var appErr *werrors.AppError
	require.ErrorAs(t, err, &appErr)
	require.Equal(t, werrors.ErrValidation, appErr.Code)
}

func TestCreateTenantRejectsThreeLevelHierarchy(t *testing.T) {
	svc := newTenantHierarchyHarness(t)
	ctx := context.Background()

	deptA := uint64(2)
	missing := uint64(99)

	// 负对照 ①：把新租户挂到部门（子租户）下面 → 三级租户，拒绝
	_, err := svc.CreateTenant(ctx, &types.Tenant{Name: "sub-dept", ParentID: &deptA})
	requireValidationError(t, err)

	// 负对照 ②：父租户不存在 → 拒绝
	_, err = svc.CreateTenant(ctx, &types.Tenant{Name: "orphan", ParentID: &missing})
	requireValidationError(t, err)

	// 正对照：挂到根租户（公司）下面 → 部门，允许且 parent_id 落库
	company := uint64(1)
	created, err := svc.CreateTenant(ctx, &types.Tenant{Name: "dept-c", ParentID: &company})
	require.NoError(t, err)
	require.NotNil(t, created.ParentID)
	require.Equal(t, company, *created.ParentID)
}

func TestUpdateTenantRejectsThreeLevelHierarchy(t *testing.T) {
	svc := newTenantHierarchyHarness(t)
	ctx := context.Background()

	deptA := uint64(2)

	// 负对照：部门 B 改挂到部门 A 下面 → 三级租户，拒绝
	_, err := svc.UpdateTenant(ctx, &types.Tenant{ID: 3, Name: "dept-b", ParentID: &deptA})
	requireValidationError(t, err)

	// 负对照：自己当自己的父级 → 拒绝
	self := uint64(2)
	_, err = svc.UpdateTenant(ctx, &types.Tenant{ID: 2, Name: "dept-a", ParentID: &self})
	requireValidationError(t, err)

	// 正对照：部门 A 保持挂在根租户下 → 允许
	company := uint64(1)
	updated, err := svc.UpdateTenant(ctx, &types.Tenant{ID: 2, Name: "dept-a", ParentID: &company})
	require.NoError(t, err)
	require.NotNil(t, updated.ParentID)
	require.Equal(t, company, *updated.ParentID)
}

func TestCreateTenantWithoutParentStillWorks(t *testing.T) {
	svc := newTenantHierarchyHarness(t)
	ctx := context.Background()

	// 旧流程（org_structure 关闭时）：注册即建根租户，不带 parent_id —— 必须不受影响
	created, err := svc.CreateTenant(ctx, &types.Tenant{Name: "legacy-personal"})
	require.NoError(t, err)
	require.Nil(t, created.ParentID)
}
