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

// 任务63/64（A56⑧⑨/A58③④）：授权接进读取门（ShareReadable）。
// 被分享人/被借调人能在 agent 检索清单里看到授权库；取消/到期立即失效。

func kbGrantGateHarness(t *testing.T) (*sessionService, *gorm.DB, interfaces.KBBorrowService) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.Tenant{}, &types.TenantMember{}, &types.User{},
		&types.KnowledgeBase{}, &types.Organization{}, &types.OrganizationTenantMember{},
		&types.KnowledgeBaseShare{}, &types.KBAccessRequest{}, &types.AuditLog{},
		&types.EnterprisePlatformSettings{}, &types.KBBorrowGrant{}, &types.Notification{},
	))

	companyRoot := uint64(1)
	for _, tenant := range []*types.Tenant{
		{ID: 1, Name: "公司"},
		{ID: 2, Name: "研发部", ParentID: &companyRoot, Status: types.DepartmentStatusActive},
		{ID: 3, Name: "市场部", ParentID: &companyRoot, Status: types.DepartmentStatusActive},
	} {
		require.NoError(t, db.Create(tenant).Error)
	}
	for _, member := range []*types.TenantMember{
		{UserID: "emp", TenantID: 2, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
		{UserID: "mgr", TenantID: 2, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
	} {
		require.NoError(t, db.Create(member).Error)
	}
	for _, kb := range []*types.KnowledgeBase{
		{ID: "kb-personal-mkt", TenantID: 3, Name: "市场部同事的个人库", CreatorID: "someone", Hierarchy: types.KBHierarchyPersonal},
		{ID: "kb-dept3", TenantID: 3, Name: "市场部库", Hierarchy: types.KBHierarchyDepartment},
		{ID: "kb-company", TenantID: 1, Name: "公司库", Hierarchy: types.KBHierarchyEnterprise},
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

	borrow := NewKBBorrowService(db, &orgFlagStub{enabled: true},
		NewTenantMemberService(repository.NewTenantMemberRepository(db), nil, nil, nil),
		repository.NewTenantRepository(db), &stubAuditService{},
		&orgUserStub{users: map[string]*types.User{"emp": {ID: "emp"}}})
	return svc, db, borrow
}

func TestGrantedKBReachesAgentScopeAndRevocationKillsIt(t *testing.T) {
	svc, db, borrow := kbGrantGateHarness(t)
	ctx := agentScopeCtx(2, "emp")

	// 未授权：市场部的库不在 emp 的检索清单；公司库（全公司）在（A59②）。
	targets, err := svc.buildSearchTargets(ctx, 2, []string{"kb-personal-mkt", "kb-dept3", "kb-company"}, nil, nil)
	require.NoError(t, err)
	assert.False(t, searchTargetsContain(targets, "kb-personal-mkt"))
	assert.False(t, searchTargetsContain(targets, "kb-dept3"))
	assert.True(t, searchTargetsContain(targets, "kb-company"),
		"company KBs are visible to every department member (A59②)")
	// A59⑤：越权库被静默丢弃——响应只含授权库、不报错、不泄露存在性。
	assert.Len(t, targets, 1)

	// A58③：别部门同事把个人库分享给 emp → agent 检索清单出现。
	grantRepo := repository.NewKBAccessGrantRepository(db)
	uid := "emp"
	require.NoError(t, grantRepo.Create(ctx, &types.KBBorrowGrant{
		KBID: "kb-personal-mkt", GrantKind: types.KBGrantKindShare,
		GranteeUserID: &uid, GrantedBy: "someone", ExpiresAt: nil,
	}))
	targets, err = svc.buildSearchTargets(ctx, 2, []string{"kb-personal-mkt"}, nil, nil)
	require.NoError(t, err)
	assert.True(t, searchTargetsContain(targets, "kb-personal-mkt"),
		"shared personal KB must appear in the grantee's agent scope")

	// A56④/A57：借到本部门（grantee_tenant=研发部）→ 借入部门管理者检索得到。
	tid := uint64(2)
	require.NoError(t, grantRepo.Create(ctx, &types.KBBorrowGrant{
		KBID: "kb-dept3", GrantKind: types.KBGrantKindBorrow,
		GranteeTenantID: &tid, GrantedBy: "emp",
	}))
	mgrCtx := agentScopeCtx(2, "mgr")
	// 管理者视角：caller.Role 需要 admin——agentScopeCtx 是 viewer，手动带角色。
	mgrCtx = types.WithCaller(mgrCtx, types.Caller{TenantID: 2, UserID: "mgr", Role: types.TenantRoleAdmin})
	mgrCtx = context.WithValue(mgrCtx, types.TenantIDContextKey, uint64(2))
	targets, err = svc.buildSearchTargets(mgrCtx, 2, []string{"kb-dept3"}, nil, nil)
	require.NoError(t, err)
	assert.True(t, searchTargetsContain(targets, "kb-dept3"),
		"the borrowing department's manager sees the department grant before re-assignment")

	// 普通成员在再分配前看不到（A57①：指定后才可用）。
	targets, err = svc.buildSearchTargets(ctx, 2, []string{"kb-dept3"}, nil, nil)
	require.NoError(t, err)
	assert.False(t, searchTargetsContain(targets, "kb-dept3"),
		"department grant alone must not leak to members before assignment")

	// A56⑧：取消立即生效——分享授权被撤后从清单消失。
	grants, _ := grantRepo.ListByKB(ctx, "kb-personal-mkt")
	require.NoError(t, grantRepo.Revoke(ctx, grants[0].ID), "newest grant is the active one")
	targets, err = svc.buildSearchTargets(ctx, 2, []string{"kb-personal-mkt"}, nil, nil)
	require.NoError(t, err)
	assert.False(t, searchTargetsContain(targets, "kb-personal-mkt"),
		"revoked grants must disappear immediately")

	// borrow service 的取消入口同样生效（A56⑧/A58④）。
	uid2 := "emp"
	require.NoError(t, grantRepo.Create(ctx, &types.KBBorrowGrant{
		KBID: "kb-personal-mkt", GrantKind: types.KBGrantKindShare,
		GranteeUserID: &uid2, GrantedBy: "someone",
	}))
	grants, _ = grantRepo.ListByKB(ctx, "kb-personal-mkt")
	require.NoError(t, borrow.RevokeGrant(ctx, types.Caller{TenantID: 2, UserID: "someone"}, grants[0].ID))
	targets, err = svc.buildSearchTargets(ctx, 2, []string{"kb-personal-mkt"}, nil, nil)
	require.NoError(t, err)
	assert.False(t, searchTargetsContain(targets, "kb-personal-mkt"))
}

func TestExpiredGrantNeverReachesAgentScope(t *testing.T) {
	svc, db, _ := kbGrantGateHarness(t)
	ctx := agentScopeCtx(2, "emp")

	// A56⑨：过期授权不进检索清单（active 过滤）。
	past := time.Now().Add(-time.Hour)
	grantRepo := repository.NewKBAccessGrantRepository(db)
	uid := "emp"
	require.NoError(t, grantRepo.Create(ctx, &types.KBBorrowGrant{
		KBID: "kb-personal-mkt", GrantKind: types.KBGrantKindShare,
		GranteeUserID: &uid, GrantedBy: "someone", ExpiresAt: &past,
	}))
	targets, err := svc.buildSearchTargets(ctx, 2, []string{"kb-personal-mkt"}, nil, nil)
	require.NoError(t, err)
	assert.False(t, searchTargetsContain(targets, "kb-personal-mkt"),
		"expired grants must not reach the agent scope")
}
