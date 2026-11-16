package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
	werrors "github.com/Tencent/WeKnora/internal/errors"
)

// 任务60（A53，design D4）：建库层级按身份白名单。
//	公司管理者 → enterprise / personal（A53①，department → 403）
//	部门管理者 → department / personal（A53②，enterprise → 403 A53⑥）
//	普通员工   → personal（enterprise/department 均 403，A53⑤）
//	全部身份都能建 personal（A53⑦）；三类库不限数量。
func kbHierarchyHarness(t *testing.T, orgOn bool) (*orgIdentityGate, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Tenant{}, &types.TenantMember{}))

	companyRoot := uint64(1)
	for _, tenant := range []*types.Tenant{
		{ID: 1, Name: "公司"},
		{ID: 2, Name: "研发部", ParentID: &companyRoot, Status: types.DepartmentStatusActive},
	} {
		require.NoError(t, db.Create(tenant).Error)
	}
	for _, member := range []*types.TenantMember{
		{UserID: "admin", TenantID: 1, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive},
		{UserID: "dept-admin", TenantID: 2, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
		{UserID: "emp", TenantID: 2, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
	} {
		require.NoError(t, db.Create(member).Error)
	}
	gate := newOrgIdentityGate(db,
		NewTenantMemberService(repository.NewTenantMemberRepository(db), nil, nil, nil),
		&orgFlagStub{enabled: orgOn})
	return gate, db
}

func kbHierarchyCaller(tenantID uint64, userID string) context.Context {
	return types.WithCaller(context.Background(), types.Caller{
		TenantID: tenantID, UserID: userID, Role: types.TenantRoleContributor,
	})
}

func TestKBHierarchyWhitelistMatrix(t *testing.T) {
	gate, _ := kbHierarchyHarness(t, true)

	cases := []struct {
		name      string
		ctx       context.Context
		request   types.KBHierarchy
		wantErr   bool
		wantCode  int
		wantFinal types.KBHierarchy
	}{
		{"company admin creates enterprise", kbHierarchyCaller(1, "admin"), types.KBHierarchyEnterprise, false, 0, types.KBHierarchyEnterprise},
		{"company admin creates department denied", kbHierarchyCaller(1, "admin"), types.KBHierarchyDepartment, true, 403, ""},
		{"company admin creates personal", kbHierarchyCaller(1, "admin"), types.KBHierarchyPersonal, false, 0, types.KBHierarchyPersonal},
		{"dept manager creates department", kbHierarchyCaller(2, "dept-admin"), types.KBHierarchyDepartment, false, 0, types.KBHierarchyDepartment},
		{"dept manager creates enterprise denied", kbHierarchyCaller(2, "dept-admin"), types.KBHierarchyEnterprise, true, 403, ""},
		{"dept manager creates personal", kbHierarchyCaller(2, "dept-admin"), types.KBHierarchyPersonal, false, 0, types.KBHierarchyPersonal},
		{"employee creates enterprise denied", kbHierarchyCaller(2, "emp"), types.KBHierarchyEnterprise, true, 403, ""},
		{"employee creates department denied", kbHierarchyCaller(2, "emp"), types.KBHierarchyDepartment, true, 403, ""},
		{"employee creates personal", kbHierarchyCaller(2, "emp"), types.KBHierarchyPersonal, false, 0, types.KBHierarchyPersonal},
		{"empty defaults to personal for humans", kbHierarchyCaller(2, "emp"), "", false, 0, types.KBHierarchyPersonal},
		{"invalid hierarchy rejected", kbHierarchyCaller(2, "emp"), "mega", true, 400, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kb := &types.KnowledgeBase{Name: "kb", Hierarchy: tc.request}
			err := gate.enforce(tc.ctx, kb)
			if tc.wantErr {
				require.Error(t, err)
				var appErr *werrors.AppError
				require.ErrorAs(t, err, &appErr)
				require.Equal(t, tc.wantCode, appErr.HTTPCode, "unexpected HTTP code for %v", err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.wantFinal, kb.Hierarchy)
		})
	}
}

// 跨部门任职（A50③）：emp 是研发部成员、市场部管理者——在研发部执行租户里
// 只能建个人库，切到市场部（执行租户=市场部）才能建部门库。
func TestKBHierarchyCrossDepartmentManagerScopedToActiveTenant(t *testing.T) {
	gate, db := kbHierarchyHarness(t, true)
	marketingRoot := uint64(1)
	require.NoError(t, db.Create(&types.Tenant{ID: 3, Name: "市场部", ParentID: &marketingRoot}).Error)
	require.NoError(t, db.Create(&types.TenantMember{
		UserID: "emp", TenantID: 3, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive,
	}).Error)

	// 执行租户 = 研发部（只是成员）→ 部门库拒绝。
	kb := &types.KnowledgeBase{Name: "kb", Hierarchy: types.KBHierarchyDepartment}
	require.Error(t, gate.enforce(kbHierarchyCaller(2, "emp"), kb))

	// 执行租户 = 市场部（管理者）→ 部门库放行。
	kb = &types.KnowledgeBase{Name: "kb", Hierarchy: types.KBHierarchyDepartment}
	require.NoError(t, gate.enforce(kbHierarchyCaller(3, "emp"), kb))
	assert.Equal(t, types.KBHierarchyDepartment, kb.Hierarchy)
}

// 开关关闭：「回到现状」——空值落历史默认 department，显式值原样接受；
// 强制 personal 会把独立部署里管理员建的工作区库变成"仅创建者可读"，故不采用。
func TestKBHierarchyOrgOffKeepsLegacyBehaviour(t *testing.T) {
	gate, _ := kbHierarchyHarness(t, false)

	// 空值 → department（历史默认）。
	kb := &types.KnowledgeBase{Name: "kb"}
	require.NoError(t, gate.enforce(kbHierarchyCaller(1, "admin"), kb))
	assert.Equal(t, types.KBHierarchyDepartment, kb.Hierarchy)

	// 显式 enterprise 原样接受（旧部署无组织语义，不做白名单限制）。
	kb2 := &types.KnowledgeBase{Name: "kb", Hierarchy: types.KBHierarchyEnterprise}
	require.NoError(t, gate.enforce(kbHierarchyCaller(1, "admin"), kb2))
	assert.Equal(t, types.KBHierarchyEnterprise, kb2.Hierarchy)

	// 非法值兜底回 department。
	kb3 := &types.KnowledgeBase{Name: "kb", Hierarchy: "mega"}
	require.NoError(t, gate.enforce(kbHierarchyCaller(1, "admin"), kb3))
	assert.Equal(t, types.KBHierarchyDepartment, kb3.Hierarchy)
}

// 未接线（旧装配/测试）：保持历史默认 department，不做限制。
func TestKBHierarchyUnwiredGateKeepsLegacyDefault(t *testing.T) {
	svc := &knowledgeBaseService{}
	kb := &types.KnowledgeBase{Name: "kb"}
	require.NoError(t, svc.enforceKBHierarchyWhitelist(kbHierarchyCaller(2, "emp"), kb))
	assert.Equal(t, types.KBHierarchyDepartment, kb.Hierarchy)
}

// 端到端：白名单接进 CreateKnowledgeBase 后，员工传 department 被 403、
// 部门管理者建部门库落库为 department。
func TestCreateKnowledgeBaseHierarchyEndToEnd(t *testing.T) {
	_, harnessDB := kbHierarchyHarness(t, true)
	require.NoError(t, harnessDB.AutoMigrate(&types.KnowledgeBase{}))

	kbs := &knowledgeBaseService{
		repo:            repository.NewKnowledgeBaseRepository(harnessDB),
		orgIdentityGate: newOrgIdentityGate(harnessDB,
			NewTenantMemberService(repository.NewTenantMemberRepository(harnessDB), nil, nil, nil),
			&orgFlagStub{enabled: true}),
	}

	// 负对照（A53⑤）：员工传 department → 403，且库里没有该行。
	ctx := kbHierarchyCaller(2, "emp")
	ctx = context.WithValue(ctx, types.TenantIDContextKey, uint64(2))
	_, err := kbs.CreateKnowledgeBase(ctx, &types.KnowledgeBase{
		Name: "emp-dept-kb", Hierarchy: types.KBHierarchyDepartment,
	})
	require.Error(t, err)
	var count int64
	require.NoError(t, harnessDB.Model(&types.KnowledgeBase{}).Count(&count).Error)
	assert.Zero(t, count)

	// 正对照（A53②）：部门管理者建部门库 → 落库 hierarchy=department。
	adminCtx := kbHierarchyCaller(2, "dept-admin")
	adminCtx = context.WithValue(adminCtx, types.TenantIDContextKey, uint64(2))
	created, err := kbs.CreateKnowledgeBase(adminCtx, &types.KnowledgeBase{
		Name: "dept-kb", Hierarchy: types.KBHierarchyDepartment,
	})
	require.NoError(t, err)
	assert.Equal(t, types.KBHierarchyDepartment, created.Hierarchy)
}
