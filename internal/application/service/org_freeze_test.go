package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// 任务59（A52⑤⑥⑦、A60）：部门停用 → 该部门知识库冻结——agent 检索不到、
// 原成员（含同租户捷径）拿不到；公司管理者例外（A60③）；恢复后全部还原。
//
// 冻结判定插在 WireEnterpriseTierGate 的 ShareReadable 闭包最前面（先于
// 同租户捷径），因此内容读取与 agent 检索共用同一道门；这里用真实 sqlite
// 端到端验证 agent 侧（buildSearchTargets）。
func orgFreezeHarness(t *testing.T) (*gorm.DB, *sessionService, func()) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.Tenant{}, &types.TenantMember{},
		&types.KnowledgeBase{}, &types.Organization{}, &types.OrganizationTenantMember{},
		&types.KnowledgeBaseShare{}, &types.KBAccessRequest{}, &types.AuditLog{},
		&types.EnterprisePlatformSettings{},
	))
	// hierarchy/data_level 自任务60 起在 types.KnowledgeBase 上，AutoMigrate 直接建列。

	companyRoot := uint64(1)
	for _, tenant := range []*types.Tenant{
		{ID: 1, Name: "公司"},
		{ID: 2, Name: "研发部", ParentID: &companyRoot, Status: types.DepartmentStatusDisabled},
		{ID: 3, Name: "市场部", ParentID: &companyRoot, Status: types.DepartmentStatusActive},
		{ID: 4, Name: "他公司", Status: types.DepartmentStatusActive},
	} {
		require.NoError(t, db.Create(tenant).Error)
	}
	for _, member := range []*types.TenantMember{
		{UserID: "emp", TenantID: 2, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
		{UserID: "dept-admin", TenantID: 2, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
		{UserID: "admin", TenantID: 1, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive},
		{UserID: "root-admin", TenantID: 1, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
		{UserID: "other-admin", TenantID: 4, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
		{UserID: "emp3", TenantID: 3, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
	} {
		require.NoError(t, db.Create(member).Error)
	}
	for _, kb := range []*types.KnowledgeBase{
		{ID: "kb-frozen", TenantID: 2, Name: "研发部库", Type: "wiki", Hierarchy: types.KBHierarchyDepartment},
		{ID: "kb-active", TenantID: 3, Name: "市场部库", Type: "wiki", Hierarchy: types.KBHierarchyDepartment},
		{ID: "kb-sensitive", TenantID: 3, Name: "市场部敏感库", Type: "wiki", Hierarchy: types.KBHierarchyDepartment, DataLevel: "sensitive"},
		{ID: "kb-personal", TenantID: 3, Name: "个人库", Type: "wiki", CreatorID: "someone", Hierarchy: types.KBHierarchyPersonal},
		{ID: "kb-foreign", TenantID: 4, Name: "他公司部门库", Type: "wiki", Hierarchy: types.KBHierarchyDepartment},
	} {
		require.NoError(t, db.Create(kb).Error)
	}

	shareSvc := NewKBShareService(
		repository.NewKBShareRepository(db),
		repository.NewOrganizationRepository(db),
		repository.NewKnowledgeBaseRepository(db),
		nil, nil, &stubAuditService{},
		repository.NewEnterpriseTierMetaRepository(db),
	)
	kbs := &knowledgeBaseService{repo: repository.NewKnowledgeBaseRepository(db)}
	WireEnterpriseTierGate(kbs, db, shareSvc, &stubAuditService{},
		NewTenantMemberService(repository.NewTenantMemberRepository(db), nil, nil, nil))
	WireEnterpriseAgentScope(kbs, &agentScopeSettingStub{value: true})
	svc := &sessionService{knowledgeBaseService: kbs, kbShareService: shareSvc}
	return db, svc, func() {}
}

func searchTargetsContain(targets types.SearchTargets, kbID string) bool {
	for _, t := range targets {
		if t.KnowledgeBaseID == kbID {
			return true
		}
	}
	return false
}

func TestFrozenDepartmentKBHiddenFromAgentSearch(t *testing.T) {
	_, svc, _ := orgFreezeHarness(t)

	// A52⑦/A60②：停用部门的成员（同租户！）检索该部门库 → 不可见。
	targets, err := svc.buildSearchTargets(agentScopeCtx(2, "emp"), 2, []string{"kb-frozen"}, nil, nil)
	require.NoError(t, err)
	assert.False(t, searchTargetsContain(targets, "kb-frozen"),
		"frozen department KB must disappear from its own members' agent scope")

	// 部门管理者同样冻结（A60⑤ 负对照的前半：检索侧）。
	targets, err = svc.buildSearchTargets(agentScopeCtx(2, "dept-admin"), 2, []string{"kb-frozen"}, nil, nil)
	require.NoError(t, err)
	assert.False(t, searchTargetsContain(targets, "kb-frozen"))

	// 对照组：启用部门的成员检索本部门库不受影响。
	targets, err = svc.buildSearchTargets(agentScopeCtx(3, "emp3"), 3, []string{"kb-active"}, nil, nil)
	require.NoError(t, err)
	assert.True(t, searchTargetsContain(targets, "kb-active"))
}

func TestFrozenDepartmentKBStillVisibleToCompanyAdmin(t *testing.T) {
	_, svc, _ := orgFreezeHarness(t)

	// A60③：公司管理者仍可查看冻结库（跨租户、非成员）。
	targets, err := svc.buildSearchTargets(agentScopeCtx(1, "admin"), 1, []string{"kb-frozen"}, nil, nil)
	require.NoError(t, err)
	assert.True(t, searchTargetsContain(targets, "kb-frozen"),
		"company admin must keep access to frozen department KBs")
}

func TestR27CandidateEnumerationUsesReadGate(t *testing.T) {
	_, svc, _ := orgFreezeHarness(t)
	ctx := types.WithCaller(context.Background(), types.Caller{TenantID: 1, UserID: "admin", Role: types.TenantRoleOwner})
	kbs, err := svc.knowledgeBaseService.(*knowledgeBaseService).ListSupervisedDepartmentKBs(ctx)
	require.NoError(t, err)
	ids := make([]string, 0, len(kbs))
	for _, kb := range kbs {
		ids = append(ids, kb.ID)
	}
	assert.ElementsMatch(t, []string{"kb-active"}, ids,
		"daily supervised directory must include only active non-sensitive department KBs")
}

func TestR27DailyCompanySupervisorPermissionsAndAgentScope(t *testing.T) {
	_, svc, _ := orgFreezeHarness(t)
	kbs := svc.knowledgeBaseService.(*knowledgeBaseService)
	activeKB := &types.KnowledgeBase{ID: "kb-active", TenantID: 3, Hierarchy: types.KBHierarchyDepartment}

	for _, caller := range []types.Caller{
		{TenantID: 1, UserID: "admin", Role: types.TenantRoleOwner},
		{TenantID: 1, UserID: "root-admin", Role: types.TenantRoleAdmin},
	} {
		ctx := types.WithCaller(context.Background(), caller)
		for _, id := range []string{"kb-active", "kb-frozen"} {
			tenantID := uint64(3)
			if id == "kb-frozen" {
				tenantID = 2
			}
			allowed, err := kbs.CheckOrgReadable(ctx, id, tenantID)
			require.NoError(t, err)
			assert.True(t, allowed, id)
		}
		// ResolveKB read grants Viewer only; write is strictly denied.
		readGrant, err := access.ResolveKB(ctx, access.KBRequest{
			Caller:      caller,
			TierLookup:  kbs,
			OrgReadable: kbs.CheckOrgReadable,
		}, activeKB, types.OrgRoleViewer, nil, nil)
		require.NoError(t, err)
		assert.Equal(t, types.OrgRoleViewer, readGrant.Permission)

		_, writeErr := access.ResolveKB(ctx, access.KBRequest{
			Caller:      caller,
			TierLookup:  kbs,
			OrgReadable: kbs.CheckOrgReadable,
		}, activeKB, types.OrgRoleEditor, nil, nil)
		require.ErrorIs(t, writeErr, access.ErrForbidden)

		// Sensitive department KB without signed agreement remains blocked.
		allowed, err := kbs.CheckOrgReadable(ctx, "kb-sensitive", 3)
		require.ErrorIs(t, err, access.ErrForbidden)
		assert.False(t, allowed)

		// Personal KB is strictly forbidden.
		allowed, err = kbs.CheckOrgReadable(ctx, "kb-personal", 3)
		require.ErrorIs(t, err, access.ErrForbidden)
		assert.False(t, allowed)

		// Foreign company department KB is strictly forbidden.
		allowed, err = kbs.CheckOrgReadable(ctx, "kb-foreign", 4)
		require.NoError(t, err)
		assert.False(t, allowed)

		// Daily Agent search scope reaches active department KB.
		targets, err := svc.buildSearchTargets(ctx, 1, []string{"kb-active", "kb-frozen"}, nil, nil)
		require.NoError(t, err)
		assert.True(t, searchTargetsContain(targets, "kb-active"))
		assert.True(t, searchTargetsContain(targets, "kb-frozen"))
	}

	for _, caller := range []types.Caller{
		{TenantID: 1, UserID: "emp", Role: types.TenantRoleContributor},
		{TenantID: 1, UserID: "auditor", Role: types.TenantRoleAuditor},
		{TenantID: 2, UserID: "dept-admin", Role: types.TenantRoleAdmin},
	} {
		ctx := types.WithCaller(context.Background(), caller)
		allowed, err := kbs.CheckOrgReadable(ctx, "kb-active", 3)
		require.NoError(t, err)
		assert.False(t, allowed, caller.UserID)
	}

	// Evaluation uses only its explicit list even for root admins.
	ctx := types.WithUsageScene(types.WithCaller(types.WithEvalSuperviseKBs(context.Background(), []string{"kb-active"}),
		types.Caller{TenantID: 1, UserID: "admin", Role: types.TenantRoleOwner}), types.SceneEval)
	allowed, err := kbs.CheckOrgReadable(ctx, "kb-active", 3)
	require.NoError(t, err)
	assert.True(t, allowed)
	allowed, err = kbs.CheckOrgReadable(ctx, "kb-frozen", 2)
	require.ErrorIs(t, err, access.ErrForbidden)
	assert.False(t, allowed)
	// Eval context without explicit allowlist must not leak active department KB.
	evalNoAllow := types.WithUsageScene(types.WithCaller(context.Background(),
		types.Caller{TenantID: 1, UserID: "admin", Role: types.TenantRoleOwner}), types.SceneEval)
	allowed, err = kbs.CheckOrgReadable(evalNoAllow, "kb-active", 3)
	require.ErrorIs(t, err, access.ErrForbidden)
	assert.False(t, allowed)
}

func TestRestoredDepartmentKBComesBack(t *testing.T) {
	db, svc, _ := orgFreezeHarness(t)

	// 恢复部门（A60④）：成员权限与知识库检索随之还原，不删任何数据。
	require.NoError(t, db.Model(&types.Tenant{}).Where("id = ?", 2).
		Update("status", types.DepartmentStatusActive).Error)

	targets, err := svc.buildSearchTargets(agentScopeCtx(2, "emp"), 2, []string{"kb-frozen"}, nil, nil)
	require.NoError(t, err)
	assert.True(t, searchTargetsContain(targets, "kb-frozen"),
		"restoring the department must bring its KBs back into the agent scope")
}
