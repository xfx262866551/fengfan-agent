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

// 任务176/177 返工：实体别名词表的三道越权封堵（返工单 P1-3 / P1-4 / P1-5 / P2-1）。
//
// 三条都是复核者在 :18081 现场实测复现过的真实越权：
//   - P1-3 同租户跨库 IDOR：借自己个人库的 kb_id 过写门，再改部门库/同事个人库词条；
//   - P1-4 跨部门读：改 scope_tenant_id 就能读任意他部门词表；
//   - P1-5 伪造公司词：部门管理员传 scope_type="company" 往公司词表写词；
//   - P2-1 只读 UX：只读成员打开公司库词表面板被写门拦成 403。

// aliasSecurityKBStub 提供读门（ForCaller）与写门两套判定。
//
// 刻意分开维护：只读成员 readable 为真、writable 为假——这正是 P2-1 的场景，
// 也是「读门与写门必须解耦」的测试基础。
type aliasSecurityKBStub struct {
	kbs      map[string]*types.KnowledgeBase
	readable map[string]bool
	writable map[string]bool
}

func (s *aliasSecurityKBStub) GetKnowledgeBaseByIDForCaller(
	_ context.Context, id string,
) (*types.KnowledgeBase, error) {
	if !s.readable[id] {
		return nil, errors.New("knowledge base access denied")
	}
	if kb, ok := s.kbs[id]; ok {
		return kb, nil
	}
	return nil, nil
}

func (s *aliasSecurityKBStub) CheckWritableForKB(
	_ context.Context, kbID string, _ uint64,
) (bool, error) {
	return s.writable[kbID], nil
}

// aliasSecurityTenantStub 提供根租户与单租户查询（P1-5 的依赖）。
type aliasSecurityTenantStub struct {
	root    *types.Tenant
	byID    map[uint64]*types.Tenant
	rootErr error
}

func (s *aliasSecurityTenantStub) GetCompanyRootTenant(_ context.Context) (*types.Tenant, error) {
	if s.rootErr != nil {
		return nil, s.rootErr
	}
	return s.root, nil
}

func (s *aliasSecurityTenantStub) GetTenantByID(
	_ context.Context, id uint64,
) (*types.Tenant, error) {
	if t, ok := s.byID[id]; ok {
		return t, nil
	}
	return nil, nil
}

// aliasSecurityHarness 建一套「公司根租户 1 + 研发部 11 + 市场部 12」的组织。
func aliasSecurityHarness(t *testing.T) (*EntityAliasService, *gorm.DB, *aliasSecurityKBStub) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.EntityAlias{}))

	kbStub := &aliasSecurityKBStub{
		kbs: map[string]*types.KnowledgeBase{
			"kb-company": {ID: "kb-company", TenantID: 1, Name: "公司库", Hierarchy: types.KBHierarchyEnterprise},
			"kb-dept11":  {ID: "kb-dept11", TenantID: 11, Name: "研发部库", Hierarchy: types.KBHierarchyDepartment},
			"kb-dept12":  {ID: "kb-dept12", TenantID: 12, Name: "市场部库", Hierarchy: types.KBHierarchyDepartment},
			"kb-mine":    {ID: "kb-mine", TenantID: 11, Name: "我的库", CreatorID: "user-staff", Hierarchy: types.KBHierarchyPersonal},
			"kb-other":   {ID: "kb-other", TenantID: 11, Name: "同事库", CreatorID: "user-other", Hierarchy: types.KBHierarchyPersonal},
		},
		// 读：公司库与本科室库可读，跨部门/他人个人库不可读。
		readable: map[string]bool{
			"kb-company": true, "kb-dept11": true, "kb-dept12": false,
			"kb-mine": true, "kb-other": false,
		},
		// 写：公司管理员/本科室管理员/本人可写。
		writable: map[string]bool{
			"kb-company": true, "kb-dept11": true, "kb-dept12": false,
			"kb-mine": true, "kb-other": false,
		},
	}
	rootID := uint64(1)
	tenantStub := &aliasSecurityTenantStub{
		root: &types.Tenant{ID: 1, Name: "风帆科技"},
		byID: map[uint64]*types.Tenant{
			1:  {ID: 1, Name: "风帆科技"},
			11: {ID: 11, Name: "研发部", ParentID: &rootID},
			12: {ID: 12, Name: "市场部", ParentID: &rootID},
		},
	}
	svc := &EntityAliasService{
		repo:        repository.NewEntityAliasRepository(db),
		kbRepo:      kbStub,
		writeGate:   kbStub,
		rootTenants: tenantStub,
	}
	return svc, db, kbStub
}

// P1-3：同租户员工借自己个人库的 kb_id，改/停/删部门库词条必须全部失败。
//
// 这是复核者在 :18081 实测到的最严重一条：PATCH 返回 200，部门库词条被改成
// enabled=false。根因是写门只看传入的 kb_id，而目标行按 (id, tenant_id) 定位。
func TestEntityAliasCrossKBBorrowedScopeCannotMutate(t *testing.T) {
	svc, db, _ := aliasSecurityHarness(t)

	// 研发部管理员先在部门库建一条词条。
	deptAdmin := aliasCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin)
	deptAlias, err := svc.CreateAlias(deptAdmin, EntityAliasWrite{
		ScopeType: types.EntityAliasScopeKB, KBID: "kb-dept11",
		CanonicalName: "研发部制度", AliasName: "研发制度",
	})
	require.NoError(t, err)

	// 攻击者：同租户普通员工，借自己个人库 kb-mine 的写权限去动 kb-dept11 的词条。
	staff := aliasCallerCtx(11, "user-staff", types.TenantRoleContributor)
	enabled := false

	// ① 改：必须失败，且原值不变。
	_, err = svc.UpdateAlias(staff, deptAlias.ID, EntityAliasWrite{
		ScopeType: types.EntityAliasScopeKB, KBID: "kb-mine",
		CanonicalName: "被篡改的实体", AliasName: "被篡改", Enabled: &enabled,
	})
	require.Error(t, err, "updating another KB's alias via a borrowed kb_id must fail")
	assert.True(t, errors.Is(err, types.ErrEntityAliasNotFound), "got %v", err)

	// ② 停用：必须失败。
	_, err = svc.SetEnabled(staff, types.EntityAliasScopeKB, 11, "kb-mine", deptAlias.ID, false)
	require.Error(t, err, "disabling another KB's alias via a borrowed kb_id must fail")
	assert.True(t, errors.Is(err, types.ErrEntityAliasNotFound), "got %v", err)

	// ③ 删除：必须失败。
	err = svc.DeleteAlias(staff, types.EntityAliasScopeKB, 11, "kb-mine", deptAlias.ID)
	require.Error(t, err, "deleting another KB's alias via a borrowed kb_id must fail")
	assert.True(t, errors.Is(err, types.ErrEntityAliasNotFound), "got %v", err)

	// 数据面：原词条仍存在、原文与原启用状态都没被改。
	var stored types.EntityAlias
	require.NoError(t, db.Where("id = ?", deptAlias.ID).First(&stored).Error)
	assert.Equal(t, "研发部制度", stored.CanonicalName, "canonical name must be untouched")
	assert.Equal(t, "研发制度", stored.AliasName, "alias name must be untouched")
	assert.True(t, stored.Enabled, "enabled flag must be untouched")

	// 正对照：部门库管理员用正确的 kb_id 走同一路径必须成功——
	// 证明上面的失败来自作用域校验，而不是整条写路径坏了。
	updated, err := svc.SetEnabled(deptAdmin, types.EntityAliasScopeKB, 11, "kb-dept11", deptAlias.ID, false)
	require.NoError(t, err, "the owning admin must still be able to disable it")
	assert.False(t, updated.Enabled)
}

// P1-3 第二层：仓储层自身也带 scope_type + kb_id 约束（服务层之外的双保险）。
func TestEntityAliasRepositoryScopeConstraintIsEnforced(t *testing.T) {
	_, db, _ := aliasSecurityHarness(t)
	repo := repository.NewEntityAliasRepository(db)
	ctx := context.Background()

	row := &types.EntityAlias{
		ID: "alias-dept", TenantID: 11, KBID: "kb-dept11",
		ScopeType:     types.EntityAliasScopeKB,
		CanonicalName: "研发部制度", AliasName: "研发制度", Enabled: true,
	}
	require.NoError(t, repo.Create(ctx, row))

	// 用错误的 kb_id 更新：影响 0 行 → 必须报 NotFound，且原值不变。
	wrong := *row
	wrong.KBID = "kb-mine"
	wrong.CanonicalName = "被篡改"
	err := repo.Update(ctx, &wrong)
	require.Error(t, err, "repository must reject a mismatched kb_id")
	assert.True(t, errors.Is(err, types.ErrEntityAliasNotFound), "got %v", err)

	err = repo.SetEnabled(ctx, 11, types.EntityAliasScopeKB, "kb-mine", "alias-dept", false)
	require.Error(t, err, "repository must reject SetEnabled with a mismatched kb_id")
	assert.True(t, errors.Is(err, types.ErrEntityAliasNotFound), "got %v", err)

	err = repo.Delete(ctx, 11, types.EntityAliasScopeKB, "kb-mine", "alias-dept")
	require.Error(t, err, "repository must reject Delete with a mismatched kb_id")
	assert.True(t, errors.Is(err, types.ErrEntityAliasNotFound), "got %v", err)

	var stored types.EntityAlias
	require.NoError(t, db.Where("id = ?", "alias-dept").First(&stored).Error)
	assert.Equal(t, "研发部制度", stored.CanonicalName)
	assert.True(t, stored.Enabled)
}

// P1-4 + P2-1：ListAliases 的三档读权限。
func TestEntityAliasListAliasesReadGates(t *testing.T) {
	svc, _, kbStub := aliasSecurityHarness(t)

	// 公司管理员建一条公司库词条（作为只读成员要看的数据）。
	owner := aliasCallerCtx(1, "user-root-owner", types.TenantRoleOwner)
	_, err := svc.CreateAlias(owner, EntityAliasWrite{
		ScopeType: types.EntityAliasScopeKB, KBID: "kb-company",
		CanonicalName: "公司制度汇编", AliasName: "制度汇编",
	})
	require.NoError(t, err)

	// ① kb：只读成员（reader）能列，不再 403 —— P2-1 的直接回归。
	reader := aliasCallerCtx(11, "user-lisi", types.TenantRoleViewer)
	kbStub.writable["kb-company"] = false // 只读：写门拒，读门放
	rows, err := svc.ListAliases(reader, types.EntityAliasScopeKB, 11, "kb-company")
	require.NoError(t, err, "a read-only member must be able to browse the alias panel")
	assert.Len(t, rows, 1, "the company KB alias must be listed")

	// 但写操作仍被 403 拦死（读门放宽不得外溢到写门）。
	enabled := true
	_, err = svc.CreateAlias(reader, EntityAliasWrite{
		ScopeType: types.EntityAliasScopeKB, KBID: "kb-company",
		CanonicalName: "越权写入", AliasName: "越权",
	})
	require.Error(t, err, "a read-only member must not create aliases")
	assert.True(t, errors.Is(err, types.ErrEntityAliasForbidden), "got %v", err)
	_, err = svc.UpdateAlias(reader, rows[0].ID, EntityAliasWrite{
		ScopeType: types.EntityAliasScopeKB, KBID: "kb-company",
		CanonicalName: "越权改名", AliasName: "制度汇编", Enabled: &enabled,
	})
	require.Error(t, err, "a read-only member must not update aliases")
	err = svc.DeleteAlias(reader, types.EntityAliasScopeKB, 11, "kb-company", rows[0].ID)
	require.Error(t, err, "a read-only member must not delete aliases")

	// ② kb：无读权的库（跨部门 kb-dept12）必须被拒。
	_, err = svc.ListAliases(reader, types.EntityAliasScopeKB, 12, "kb-dept12")
	require.Error(t, err, "an unreadable KB must be rejected even for listing")

	// ③ department：跨部门返回 Forbidden。
	deptAlias := aliasCallerCtx(11, "user-lisi", types.TenantRoleViewer)
	_, err = svc.ListAliases(deptAlias, types.EntityAliasScopeDepartment, 12, "")
	require.Error(t, err, "cross-department listing must be 403")
	assert.True(t, errors.Is(err, types.ErrEntityAliasForbidden), "got %v", err)

	// 本部门成员可读。
	_, err = svc.ListAliases(deptAlias, types.EntityAliasScopeDepartment, 11, "")
	assert.NoError(t, err, "a department member may read its own department list")

	// 根租户管理员可读任意部门。
	_, err = svc.ListAliases(owner, types.EntityAliasScopeDepartment, 12, "")
	assert.NoError(t, err, "a company root admin may read any department list")

	// ④ company：非根租户 ID 返回 Forbidden。
	_, err = svc.ListAliases(deptAlias, types.EntityAliasScopeCompany, 11, "")
	require.Error(t, err, "a non-root tenant id in company scope must be 403")
	assert.True(t, errors.Is(err, types.ErrEntityAliasForbidden), "got %v", err)

	// 部门成员读真正的公司词表（scopeTenant = 根租户）应放行：同属本公司。
	_, err = svc.ListAliases(deptAlias, types.EntityAliasScopeCompany, 1, "")
	assert.NoError(t, err, "a department member belongs to the company and may read its list")
}

// P1-5：部门管理员伪造 scope_type="company" 必须 403（原实现返回 201 Created）。
func TestEntityAliasForgedCompanyScopeIsRejected(t *testing.T) {
	svc, _, _ := aliasSecurityHarness(t)

	// 研发部管理员（tenant=11）传 scope_type="company", scope_tenant_id=11。
	deptAdmin := aliasCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin)
	_, err := svc.CreateAlias(deptAdmin, EntityAliasWrite{
		ScopeType: types.EntityAliasScopeCompany, TenantID: 11,
		CanonicalName: "伪造公司实体", AliasName: "伪造公司",
	})
	require.Error(t, err, "a department admin must not write the company list")
	assert.True(t, errors.Is(err, types.ErrEntityAliasForbidden), "got %v", err)

	// 即使是部门管理员，写 scope_tenant_id=1（根租户）也必须拒：他不是根租户管理员。
	_, err = svc.CreateAlias(deptAdmin, EntityAliasWrite{
		ScopeType: types.EntityAliasScopeCompany, TenantID: 1,
		CanonicalName: "伪造公司实体", AliasName: "伪造公司",
	})
	require.Error(t, err, "a department admin must not write the root tenant list either")
	assert.True(t, errors.Is(err, types.ErrEntityAliasForbidden), "got %v", err)

	// 正对照：根租户管理员写 (company, 1) 必须成功。
	rootOwner := aliasCallerCtx(1, "user-root-owner", types.TenantRoleOwner)
	_, err = svc.CreateAlias(rootOwner, EntityAliasWrite{
		ScopeType: types.EntityAliasScopeCompany, TenantID: 1,
		CanonicalName: "风帆科技", AliasName: "风帆",
	})
	require.NoError(t, err, "the company root admin must be able to write the company list")

	// 防御：部门作用域不能占用根租户 ID（那是公司作用域的坑位）。
	_, err = svc.CreateAlias(rootOwner, EntityAliasWrite{
		ScopeType: types.EntityAliasScopeDepartment, TenantID: 1,
		CanonicalName: "假部门", AliasName: "假部门",
	})
	require.Error(t, err, "the root tenant must not be used as a department scope")
	assert.True(t, errors.Is(err, types.ErrEntityAliasForbidden), "got %v", err)
}

// P1-5 依赖缺失时 fail-closed：未装配根租户读取能力，company 写入一律拒绝。
func TestEntityAliasCompanyScopeFailsClosedWithoutRootGetter(t *testing.T) {
	svc := &EntityAliasService{} // rootTenants == nil
	rootOwner := aliasCallerCtx(1, "user-root-owner", types.TenantRoleOwner)
	err := svc.authorizeTenantScope(rootOwner, types.EntityAliasScopeCompany, 1)
	require.Error(t, err, "missing root tenant getter must fail closed")
	assert.True(t, errors.Is(err, types.ErrEntityAliasForbidden), "got %v", err)
}
