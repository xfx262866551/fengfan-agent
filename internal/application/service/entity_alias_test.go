package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// 任务176/A87：企业实体别名归一词表。
//
// 本组测试锁死三件事：
//  1. 写权限按作用域复用层级写门（公司库仅公司管理员、部门库仅该部门管理员、
//     个人库仅本人），越权返回 ErrEntityAliasForbidden；
//  2. 检索扩展只加载 SearchTargets 交集内的词条——他部门/未授权个人库的别名
//     「0 泄漏」；
//  3. 同一作用域内别名唯一，避免同名简称指向两个实体。

// aliasKBStub 实现 EntityAlias 服务需要的两个知识库方法，并记录写门判定的
// 调用，便于断言「权限判定确实走了既有层级写门」。
type aliasKBStub struct {
	kbs map[string]*types.KnowledgeBase
	// writable 是「当前调用者对这些库是否可写」的判定表；nil 表示全不可写。
	writable map[string]bool
}

func (s *aliasKBStub) GetKnowledgeBaseByIDForCaller(
	_ context.Context, id string,
) (*types.KnowledgeBase, error) {
	if kb, ok := s.kbs[id]; ok {
		return kb, nil
	}
	return nil, nil
}

func (s *aliasKBStub) CheckWritableForKB(
	_ context.Context, kbID string, _ uint64,
) (bool, error) {
	return s.writable[kbID], nil
}

type aliasAuditStub struct {
	entries []*types.AuditLog
	err     error
}

func (a *aliasAuditStub) Log(_ context.Context, e *types.AuditLog) error {
	if a.err != nil {
		return a.err
	}
	a.entries = append(a.entries, e)
	return nil
}

func newEntityAliasHarness(t *testing.T) (*EntityAliasService, *gorm.DB, *aliasKBStub, *aliasAuditStub) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.EntityAlias{}))

	kbStub := &aliasKBStub{
		kbs: map[string]*types.KnowledgeBase{
			"kb-company": {ID: "kb-company", TenantID: 1, Name: "公司库", Hierarchy: types.KBHierarchyEnterprise},
			"kb-dept11":  {ID: "kb-dept11", TenantID: 11, Name: "研发部库", Hierarchy: types.KBHierarchyDepartment},
			"kb-dept12":  {ID: "kb-dept12", TenantID: 12, Name: "市场部库", Hierarchy: types.KBHierarchyDepartment},
			"kb-mine":    {ID: "kb-mine", TenantID: 11, Name: "我的库", CreatorID: "user-me", Hierarchy: types.KBHierarchyPersonal},
			"kb-other":   {ID: "kb-other", TenantID: 11, Name: "同事库", CreatorID: "user-other", Hierarchy: types.KBHierarchyPersonal},
		},
		writable: map[string]bool{
			"kb-company": true,  // 公司管理员
			"kb-dept11":  true,  // 研发部管理员
			"kb-dept12":  false, // 跨部门
			"kb-mine":    true,  // 本人
			"kb-other":   false, // 他人个人库
		},
	}
	audit := &aliasAuditStub{}
	repo := repository.NewEntityAliasRepository(db)
	svc := &EntityAliasService{
		repo:      repo,
		kbRepo:    kbStub,
		writeGate: kbStub,
		audit:     audit,
		// 任务176/177 返工（P1-5）：company 作用域必须有根租户才能真正写入。
		// 未装配时 fail-closed——这正是我们想要的默认行为，所以这里显式装配。
		rootTenants: newAliasRootTenantStub(1, 11, 12),
	}
	return svc, db, kbStub, audit
}

// aliasRootTenantStub 提供根租户与部门租户表（P1-5 依赖）。
type aliasRootTenantStub struct {
	root *types.Tenant
	byID map[uint64]*types.Tenant
}

func (s *aliasRootTenantStub) GetCompanyRootTenant(context.Context) (*types.Tenant, error) {
	return s.root, nil
}

func (s *aliasRootTenantStub) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	if t, ok := s.byID[id]; ok {
		return t, nil
	}
	return nil, nil
}

// newAliasRootTenantStub 把 rootID 当公司根租户，其余 ID 作为其子部门。
func newAliasRootTenantStub(rootID uint64, deptIDs ...uint64) *aliasRootTenantStub {
	root := &types.Tenant{ID: rootID, Name: "公司根租户"}
	byID := map[uint64]*types.Tenant{rootID: root}
	for _, id := range deptIDs {
		parent := rootID
		byID[id] = &types.Tenant{ID: id, Name: "部门", ParentID: &parent}
	}
	return &aliasRootTenantStub{root: root, byID: byID}
}

// aliasCallerCtx 构造一个带调用者身份与角色的 ctx（本文件专用命名，
// 避免与同包既有 callerCtx 辅助函数重名）。
func aliasCallerCtx(tenantID uint64, userID string, role types.TenantRole) context.Context {
	return types.WithCaller(context.Background(), types.Caller{
		TenantID: tenantID, UserID: userID, Role: role,
	})
}

// A87②：库级词表写权限复用层级写门——有权限可写，越权 403。
func TestEntityAliasKBBScopeWriteGate(t *testing.T) {
	svc, _, _, audit := newEntityAliasHarness(t)
	ctx := aliasCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin)

	// 正例：研发部管理员改本部门库词表。
	row, err := svc.CreateAlias(ctx, EntityAliasWrite{
		ScopeType: types.EntityAliasScopeKB, KBID: "kb-dept11",
		CanonicalName: "华为云", AliasName: "HC",
	})
	require.NoError(t, err)
	require.NotNil(t, row)
	assert.Equal(t, uint64(11), row.TenantID, "kb scope must inherit the KB's tenant")
	assert.Equal(t, "华为云", row.CanonicalName)
	require.Len(t, audit.entries, 1, "create must write an audit entry")
	assert.Equal(t, types.AuditAction("entityalias.created"), audit.entries[0].Action)

	// 反例：跨部门库 403。
	_, err = svc.CreateAlias(ctx, EntityAliasWrite{
		ScopeType: types.EntityAliasScopeKB, KBID: "kb-dept12",
		CanonicalName: "市场活动", AliasName: "MK",
	})
	require.Error(t, err)
	assert.True(t, errors.Is(err, types.ErrEntityAliasForbidden),
		"cross-department KB write must be 403, got %v", err)

	// 反例：他人个人库 403。
	_, err = svc.CreateAlias(ctx, EntityAliasWrite{
		ScopeType: types.EntityAliasScopeKB, KBID: "kb-other",
		CanonicalName: "同事的秘密", AliasName: "SS",
	})
	require.Error(t, err)
	assert.True(t, errors.Is(err, types.ErrEntityAliasForbidden),
		"another person's personal KB must be 403, got %v", err)
}

// A87②：租户级词表（company / department）只允许同租户管理员改。
func TestEntityAliasTenantScopeWriteGate(t *testing.T) {
	svc, _, _, _ := newEntityAliasHarness(t)

	// 公司词表：根租户 Owner 可写。
	_, err := svc.CreateAlias(aliasCallerCtx(1, "user-owner", types.TenantRoleOwner), EntityAliasWrite{
		ScopeType: types.EntityAliasScopeCompany, TenantID: 1,
		CanonicalName: "风帆科技", AliasName: "FF",
	})
	require.NoError(t, err)

	// 反例：部门管理员改公司词表 403。
	_, err = svc.CreateAlias(aliasCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin), EntityAliasWrite{
		ScopeType: types.EntityAliasScopeCompany, TenantID: 1,
		CanonicalName: "风帆科技", AliasName: "风帆公司",
	})
	require.Error(t, err)
	assert.True(t, errors.Is(err, types.ErrEntityAliasForbidden))

	// 反例：普通员工改本部门词表 403（不是 Admin/Owner）。
	_, err = svc.CreateAlias(aliasCallerCtx(11, "user-staff", types.TenantRoleContributor), EntityAliasWrite{
		ScopeType: types.EntityAliasScopeDepartment, TenantID: 11,
		CanonicalName: "研发部", AliasName: "RD",
	})
	require.Error(t, err)
	assert.True(t, errors.Is(err, types.ErrEntityAliasForbidden))

	// 反例：部门管理员改「别的」部门词表 403。
	_, err = svc.CreateAlias(aliasCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin), EntityAliasWrite{
		ScopeType: types.EntityAliasScopeDepartment, TenantID: 12,
		CanonicalName: "市场部", AliasName: "MKT",
	})
	require.Error(t, err)
	assert.True(t, errors.Is(err, types.ErrEntityAliasForbidden))
}

// A87②：同一作用域内别名唯一（409），改名排除自身。
func TestEntityAliasScopeUniqueness(t *testing.T) {
	svc, _, _, _ := newEntityAliasHarness(t)
	ctx := aliasCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin)

	first, err := svc.CreateAlias(ctx, EntityAliasWrite{
		ScopeType: types.EntityAliasScopeKB, KBID: "kb-dept11",
		CanonicalName: "华为云", AliasName: "HC",
	})
	require.NoError(t, err)

	// 同一别名绑定另一个标准实体 → 409。
	_, err = svc.CreateAlias(ctx, EntityAliasWrite{
		ScopeType: types.EntityAliasScopeKB, KBID: "kb-dept11",
		CanonicalName: "华为技术", AliasName: "HC",
	})
	require.Error(t, err)
	assert.True(t, errors.Is(err, types.ErrEntityAliasConflict), "got %v", err)

	// 改名到自身原名不算冲突。
	enabled := true
	_, err = svc.UpdateAlias(ctx, first.ID, EntityAliasWrite{
		ScopeType: types.EntityAliasScopeKB, KBID: "kb-dept11",
		CanonicalName: "华为云科技", AliasName: "HC", Enabled: &enabled,
	})
	require.NoError(t, err, "renaming to the row's own alias must not conflict")
}

// A87②：名称归一与最小长度约束（design D1 风险应对）。
func TestEntityAliasNameValidation(t *testing.T) {
	svc, _, _, _ := newEntityAliasHarness(t)
	ctx := aliasCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin)

	// 单字别名被拒（会误命中大量无关文档）。
	_, err := svc.CreateAlias(ctx, EntityAliasWrite{
		ScopeType: types.EntityAliasScopeKB, KBID: "kb-dept11",
		CanonicalName: "云", AliasName: "云",
	})
	require.Error(t, err)
	assert.True(t, errors.Is(err, types.ErrEntityAliasInvalid), "one-rune alias must be rejected, got %v", err)

	// 大小写与多余空白被归一：Huawei  Cloud 与 huawei cloud 视为同一别名。
	row, err := svc.CreateAlias(ctx, EntityAliasWrite{
		ScopeType: types.EntityAliasScopeKB, KBID: "kb-dept11",
		CanonicalName: "Huawei Cloud", AliasName: "Huawei  Cloud",
	})
	require.NoError(t, err)
	assert.Equal(t, "huawei cloud", row.AliasName)
	assert.Equal(t, "huawei cloud", row.CanonicalName)

	_, err = svc.CreateAlias(ctx, EntityAliasWrite{
		ScopeType: types.EntityAliasScopeKB, KBID: "kb-dept11",
		CanonicalName: "HW", AliasName: "HUAWEI CLOUD",
	})
	require.Error(t, err)
	assert.True(t, errors.Is(err, types.ErrEntityAliasConflict),
		"normalized duplicate alias must conflict, got %v", err)
}

// A87③：检索扩展只加载 SearchTargets 交集内的词条——他部门与未授权个人库的
// 别名「0 泄漏」。这是本任务最关键的安全断言。
func TestEntityAliasExpansionStaysInsideSearchTargets(t *testing.T) {
	svc, _, _, _ := newEntityAliasHarness(t)
	adminCtx := aliasCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin)

	// 造三条词条：本部门库、他部门库、他人个人库。
	_, err := svc.CreateAlias(adminCtx, EntityAliasWrite{
		ScopeType: types.EntityAliasScopeKB, KBID: "kb-dept11",
		CanonicalName: "研发部制度", AliasName: "研发制度",
	})
	require.NoError(t, err)

	// 他部门库与个人库的词条由各自的「有权写入者」造（绕过写门，直接落库，
	// 模拟历史数据或别的管理员写入）。
	require.NoError(t, svc.repo.Create(context.Background(), &types.EntityAlias{
		ID: "alias-market", TenantID: 12, KBID: "kb-dept12", ScopeType: types.EntityAliasScopeKB,
		CanonicalName: "市场部制度", AliasName: "市场制度", Enabled: true,
	}))
	require.NoError(t, svc.repo.Create(context.Background(), &types.EntityAlias{
		ID: "alias-other-personal", TenantID: 11, KBID: "kb-other", ScopeType: types.EntityAliasScopeKB,
		CanonicalName: "同事私有库实体", AliasName: "私有实体", Enabled: true,
	}))

	// 调用者只授权了 kb-dept11：查询里同时提到三个别名。
	targets := types.SearchTargets{{Type: types.SearchTargetTypeKnowledgeBase, KnowledgeBaseID: "kb-dept11", TenantID: 11}}
	query := "研发制度 和 市场制度 以及 私有实体 分别是什么"

	expansions, err := svc.LoadExpansions(context.Background(), targets, query)
	require.NoError(t, err)
	require.Len(t, expansions, 1, "only the authorized KB's alias may be expanded, got %+v", expansions)
	assert.Equal(t, "研发制度", expansions[0].MatchedAlias)
	assert.Equal(t, "研发部制度", expansions[0].CanonicalName)

	// 负对照：不加任何 SearchTargets 时，一条都不加载（绝不退化成全表）。
	empty, err := svc.LoadExpansions(context.Background(), nil, query)
	require.NoError(t, err)
	assert.Empty(t, empty, "no search targets must yield zero expansions")
}

// A87③：租户级词表（department / company）只在授权租户集合内生效。
func TestEntityAliasTenantScopeExpansionRespectsTenantSet(t *testing.T) {
	svc, _, _, _ := newEntityAliasHarness(t)

	require.NoError(t, svc.repo.Create(context.Background(), &types.EntityAlias{
		ID: "alias-dept11", TenantID: 11, ScopeType: types.EntityAliasScopeDepartment,
		CanonicalName: "研发部考勤制度", AliasName: "考勤制度", Enabled: true,
	}))
	require.NoError(t, svc.repo.Create(context.Background(), &types.EntityAlias{
		ID: "alias-dept12", TenantID: 12, ScopeType: types.EntityAliasScopeDepartment,
		CanonicalName: "市场部考勤制度", AliasName: "考勤制度", Enabled: true,
	}))

	query := "考勤制度怎么规定的"

	// 只授权 tenant 11 的库 → 只拿到 11 的部门词条。
	got11, err := svc.LoadExpansions(context.Background(), types.SearchTargets{
		{Type: types.SearchTargetTypeKnowledgeBase, KnowledgeBaseID: "kb-dept11", TenantID: 11},
	}, query)
	require.NoError(t, err)
	require.Len(t, got11, 1)
	assert.Equal(t, "研发部考勤制度", got11[0].CanonicalName)

	// 只授权 tenant 12 → 只拿到 12 的部门词条，11 的不可见。
	got12, err := svc.LoadExpansions(context.Background(), types.SearchTargets{
		{Type: types.SearchTargetTypeKnowledgeBase, KnowledgeBaseID: "kb-dept12", TenantID: 12},
	}, query)
	require.NoError(t, err)
	require.Len(t, got12, 1)
	assert.Equal(t, "市场部考勤制度", got12[0].CanonicalName)
}

// 停用的词条不参与扩展。
func TestEntityAliasDisabledNotExpanded(t *testing.T) {
	svc, _, _, _ := newEntityAliasHarness(t)
	require.NoError(t, svc.repo.Create(context.Background(), &types.EntityAlias{
		ID: "alias-off", TenantID: 11, KBID: "kb-dept11", ScopeType: types.EntityAliasScopeKB,
		CanonicalName: "停用实体", AliasName: "停用别名", Enabled: false,
	}))

	got, err := svc.LoadExpansions(context.Background(), types.SearchTargets{
		{Type: types.SearchTargetTypeKnowledgeBase, KnowledgeBaseID: "kb-dept11", TenantID: 11},
	}, "停用别名是什么")
	require.NoError(t, err)
	assert.Empty(t, got)
}

// 别名必须是查询里的完整词段，不能靠子串命中（防「云」命中「云南」式噪声）。
func TestEntityAliasExpansionRequiresWordBoundary(t *testing.T) {
	svc, _, _, _ := newEntityAliasHarness(t)
	require.NoError(t, svc.repo.Create(context.Background(), &types.EntityAlias{
		ID: "alias-cloud", TenantID: 11, KBID: "kb-dept11", ScopeType: types.EntityAliasScopeKB,
		CanonicalName: "华为云", AliasName: "huawei cloud", Enabled: true,
	}))

	targets := types.SearchTargets{{Type: types.SearchTargetTypeKnowledgeBase, KnowledgeBaseID: "kb-dept11", TenantID: 11}}

	hit, err := svc.LoadExpansions(context.Background(), targets, "请问 huawei cloud 是什么")
	require.NoError(t, err)
	require.Len(t, hit, 1, "whole-segment alias must match")

	// 子串不命中：「huaweicloudish」不是一个词段。
	// 两字别名不做子串匹配（design D1 噪声防线）：单独验证长度门槛。
	require.NoError(t, svc.repo.Create(context.Background(), &types.EntityAlias{
		ID: "alias-short", TenantID: 11, KBID: "kb-dept11", ScopeType: types.EntityAliasScopeKB,
		CanonicalName: "云服务", AliasName: "云服", Enabled: true,
	}))
	short, err := svc.LoadExpansions(context.Background(), targets, "云服务器怎么选")
	require.NoError(t, err)
	assert.Empty(t, short, "aliases shorter than 3 runes must not substring-match")
}

// 审计失败不能阻断已落库的变更（与既有 audit 调用口径一致）。
func TestEntityAliasAuditFailureDoesNotRollback(t *testing.T) {
	svc, _, _, audit := newEntityAliasHarness(t)
	audit.err = errors.New("audit sink down")

	row, err := svc.CreateAlias(aliasCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin), EntityAliasWrite{
		ScopeType: types.EntityAliasScopeKB, KBID: "kb-dept11",
		CanonicalName: "审计失败实体", AliasName: "AF",
	})
	require.NoError(t, err, "audit failure must not fail the business call")
	require.NotNil(t, row)

	stored, err := svc.repo.GetByID(context.Background(), 11, row.ID)
	require.NoError(t, err)
	require.NotNil(t, stored, "row must still be persisted")
}

// 任务176 真机回归：库级词表必须按**库自己的租户**定位行，而不是调用者所在租户。
//
// 真机复现：admin 的会话租户是市场部(12)，但操作的是公司库(tenant=1)。前端把
// currentTenantId 当 scope_tenant_id 传上来，导致 ListByScope/GetByID 永远查不到
// 行——表现为「列表空 + 保存报 no permission」。库级作用域下租户必须以 kb.TenantID
// 为准（前端传值只作兜底）。
func TestEntityAliasKBBScopeUsesKnowledgeBaseTenant(t *testing.T) {
	svc, _, _, _ := newEntityAliasHarness(t)
	// 调用者会话租户是 12，但写入的是 tenant=1 的公司库（写门放行）。
	ctx := aliasCallerCtx(12, "user-company-admin", types.TenantRoleOwner)

	row, err := svc.CreateAlias(ctx, EntityAliasWrite{
		ScopeType: types.EntityAliasScopeKB, KBID: "kb-company",
		CanonicalName: "公司制度汇编", AliasName: "制度汇编",
	})
	require.NoError(t, err)
	assert.Equal(t, uint64(1), row.TenantID,
		"kb-scope alias must be stored under the KB's tenant, not the caller's")

	// 列表：即使前端传错 scopeTenant(12)，也必须按库租户查到这条。
	rows, err := svc.ListAliases(ctx, types.EntityAliasScopeKB, 12, "kb-company")
	require.NoError(t, err)
	require.Len(t, rows, 1, "listing must derive the tenant from the KB, got %+v", rows)
	assert.Equal(t, row.ID, rows[0].ID)

	// 启停与删除同样按库租户定位。
	updated, err := svc.SetEnabled(ctx, types.EntityAliasScopeKB, 12, "kb-company", row.ID, false)
	require.NoError(t, err)
	assert.False(t, updated.Enabled)

	require.NoError(t, svc.DeleteAlias(ctx, types.EntityAliasScopeKB, 12, "kb-company", row.ID))
	left, err := svc.ListAliases(ctx, types.EntityAliasScopeKB, 1, "kb-company")
	require.NoError(t, err)
	assert.Empty(t, left)
}
