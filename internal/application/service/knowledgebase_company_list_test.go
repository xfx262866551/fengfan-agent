package service

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func expiryPtr(t time.Time) *time.Time { return &t }

// 任务73/A65：列表聚合的有界候选集。

type listScopeKBRepo struct {
	interfaces.KnowledgeBaseRepository
	byTenant map[uint64][]*types.KnowledgeBase
	byID     map[string]*types.KnowledgeBase
}

func (r *listScopeKBRepo) ListKnowledgeBasesByTenantID(
	_ context.Context, tenantID uint64,
) ([]*types.KnowledgeBase, error) {
	return r.byTenant[tenantID], nil
}

func (r *listScopeKBRepo) GetKnowledgeBaseByIDs(
	_ context.Context, ids []string,
) ([]*types.KnowledgeBase, error) {
	out := make([]*types.KnowledgeBase, 0, len(ids))
	for _, id := range ids {
		if kb, ok := r.byID[id]; ok {
			out = append(out, kb)
		}
	}
	return out, nil
}

type listScopeTenantRepo struct {
	interfaces.TenantRepository
	root    *types.Tenant
	tenants map[uint64]*types.Tenant
}

func (r *listScopeTenantRepo) GetCompanyRootTenant(context.Context) (*types.Tenant, error) {
	return r.root, nil
}

func (r *listScopeTenantRepo) GetTenantsByIDs(
	_ context.Context, ids []uint64,
) (map[uint64]*types.Tenant, error) {
	out := make(map[uint64]*types.Tenant, len(ids))
	for _, id := range ids {
		if tenant, ok := r.tenants[id]; ok {
			out[id] = tenant
		}
	}
	return out, nil
}

type listScopeGrants struct {
	user   []*types.KBBorrowGrant
	tenant []*types.KBBorrowGrant
}

func (g *listScopeGrants) ListActiveForUser(context.Context, string) ([]*types.KBBorrowGrant, error) {
	return g.user, nil
}

func (g *listScopeGrants) ListActiveForTenant(context.Context, uint64) ([]*types.KBBorrowGrant, error) {
	return g.tenant, nil
}

func kbIDs(kbs []*types.KnowledgeBase) []string {
	out := make([]string, 0, len(kbs))
	for _, kb := range kbs {
		out = append(out, kb.ID)
	}
	return out
}

func TestAppendCompanyVisibleKnowledgeBases(t *testing.T) {
	rootID := uint64(1)
	deptID := uint64(11)
	otherDeptID := uint64(2)
	thirdDeptID := uint64(3)
	disabledDeptID := uint64(4)

	rootEnterprise := &types.KnowledgeBase{ID: "company", TenantID: rootID, Hierarchy: types.KBHierarchyEnterprise}
	rootPersonal := &types.KnowledgeBase{ID: "root-personal", TenantID: rootID, Hierarchy: types.KBHierarchyPersonal}
	ownDept := &types.KnowledgeBase{ID: "own-dept", TenantID: deptID, Hierarchy: types.KBHierarchyDepartment}
	otherDept := &types.KnowledgeBase{ID: "other-dept", TenantID: otherDeptID, Hierarchy: types.KBHierarchyDepartment}
	thirdDept := &types.KnowledgeBase{ID: "third-dept", TenantID: thirdDeptID, Hierarchy: types.KBHierarchyDepartment}
	disabledDept := &types.KnowledgeBase{ID: "disabled-dept", TenantID: disabledDeptID, Hierarchy: types.KBHierarchyDepartment}

	repo := &listScopeKBRepo{
		byTenant: map[uint64][]*types.KnowledgeBase{
			rootID:         {rootEnterprise, rootPersonal},
			deptID:         {ownDept},
			otherDeptID:    {otherDept},
			thirdDeptID:    {thirdDept},
			disabledDeptID: {disabledDept},
		},
		byID: map[string]*types.KnowledgeBase{
			"company":       rootEnterprise,
			"root-personal": rootPersonal,
			"own-dept":      ownDept,
			"other-dept":    otherDept,
			"third-dept":    thirdDept,
			"disabled-dept": disabledDept,
		},
	}
	tenants := &listScopeTenantRepo{
		root: &types.Tenant{ID: rootID, Name: "公司", Status: types.DepartmentStatusActive},
		tenants: map[uint64]*types.Tenant{
			rootID:         {ID: rootID, Status: types.DepartmentStatusActive},
			deptID:         {ID: deptID, ParentID: &rootID, Status: types.DepartmentStatusActive},
			otherDeptID:    {ID: otherDeptID, ParentID: &rootID, Status: types.DepartmentStatusActive},
			thirdDeptID:    {ID: thirdDeptID, ParentID: &rootID, Status: types.DepartmentStatusActive},
			disabledDeptID: {ID: disabledDeptID, ParentID: &rootID, Status: types.DepartmentStatusDisabled},
		},
	}
	grants := &listScopeGrants{
		user: []*types.KBBorrowGrant{
			// 任务38/A33：借调授权带 7 天有效期，卡片角标应显示「剩 X 天」。
			{KBID: "other-dept", GrantKind: types.KBGrantKindBorrow, GranteeUserID: strPtr("user-1"),
				ExpiresAt: expiryPtr(time.Now().Add(7 * 24 * time.Hour))},
			{KBID: "disabled-dept", GrantKind: types.KBGrantKindBorrow, GranteeUserID: strPtr("user-1")},
		},
	}
	svc := &knowledgeBaseService{repo: repo, tenantRepo: tenants, kbGrantRepo: grants}

	ctx := types.WithCaller(context.Background(),
		types.Caller{TenantID: deptID, UserID: "user-1", Role: types.TenantRoleContributor})
	got := svc.appendCompanyVisibleKnowledgeBases(ctx, deptID, []*types.KnowledgeBase{ownDept})
	ids := kbIDs(got)

	assert.Contains(t, ids, "own-dept")
	assert.Contains(t, ids, "company", "company enterprise KB must be visible to department employees (A65①)")
	assert.Contains(t, ids, "other-dept", "active grant must surface in the list")
	assert.NotContains(t, ids, "root-personal", "root personal KB must not leak")
	assert.NotContains(t, ids, "third-dept", "ungranted other-department KB must not leak (A65③)")
	assert.NotContains(t, ids, "disabled-dept", "disabled department grant must not surface for ordinary employees (A65④)")

	// 任务38/A33：每张卡都有来源标注。
	byID := map[string]*types.KnowledgeBase{}
	for _, kb := range got {
		byID[kb.ID] = kb
	}
	assert.Equal(t, "company", byID["company"].AccessSource)
	assert.Equal(t, "department", byID["own-dept"].AccessSource)
	assert.Equal(t, "grant", byID["other-dept"].AccessSource)
	assert.Equal(t, string(types.KBGrantKindBorrow), byID["other-dept"].AccessGrantKind)
	require.NotNil(t, byID["other-dept"].AccessGrantExpiresAt, "borrow expiry must reach the badge")
}

func TestAppendCompanyVisibleKnowledgeBasesCompanyAdminNoDuplicate(t *testing.T) {
	rootID := uint64(1)
	enterprise := &types.KnowledgeBase{ID: "company", TenantID: rootID, Hierarchy: types.KBHierarchyEnterprise}
	repo := &listScopeKBRepo{
		byTenant: map[uint64][]*types.KnowledgeBase{rootID: {enterprise}},
		byID:     map[string]*types.KnowledgeBase{"company": enterprise},
	}
	tenants := &listScopeTenantRepo{
		root:    &types.Tenant{ID: rootID, Status: types.DepartmentStatusActive},
		tenants: map[uint64]*types.Tenant{rootID: {ID: rootID, Status: types.DepartmentStatusActive}},
	}
	svc := &knowledgeBaseService{repo: repo, tenantRepo: tenants, kbGrantRepo: &listScopeGrants{}}

	ctx := types.WithCaller(context.Background(),
		types.Caller{TenantID: rootID, UserID: "admin", Role: types.TenantRoleOwner})
	got := svc.appendCompanyVisibleKnowledgeBases(ctx, rootID, []*types.KnowledgeBase{enterprise})
	require.Len(t, got, 1, "company admin must not see the company KB twice (A65⑤)")
	assert.Equal(t, "company", got[0].ID)
	// 任务38/A33：公司管理者的列表同样有来源标注。
	assert.Equal(t, "company", got[0].AccessSource)
}

// 任务175/P1-1：同部门同事的个人库不得进入彼此的知识库列表；
// A 显式分享给 B 之后，B 的列表可以看到并标注 grant。
func TestAppendCompanyVisibleKnowledgeBasesHidesColleaguePersonalKB(t *testing.T) {
	rootID := uint64(1)
	deptID := uint64(11)

	company := &types.KnowledgeBase{ID: "company", TenantID: rootID, Hierarchy: types.KBHierarchyEnterprise}
	deptShared := &types.KnowledgeBase{ID: "dept-shared", TenantID: deptID, Hierarchy: types.KBHierarchyDepartment}
	alicePersonal := &types.KnowledgeBase{
		ID: "alice-personal", TenantID: deptID, Hierarchy: types.KBHierarchyPersonal, CreatorID: "user-a",
	}
	bobPersonal := &types.KnowledgeBase{
		ID: "bob-personal", TenantID: deptID, Hierarchy: types.KBHierarchyPersonal, CreatorID: "user-b",
	}
	legacyPersonal := &types.KnowledgeBase{
		// CreatorID 为空的「归档 / 无主」个人库：任务157/A83 离职归档会清空
		// CreatorID 并迁入公司根租户。口径必须与内容门 hierarchy.go:82-84 一致
		// ——仅同租户 Owner/Admin 可读，普通成员列表不该看到（任务175返工 P2-1）。
		ID: "legacy-personal", TenantID: deptID, Hierarchy: types.KBHierarchyPersonal,
	}
	ownTenantKBs := []*types.KnowledgeBase{deptShared, alicePersonal, bobPersonal, legacyPersonal}

	repo := &listScopeKBRepo{
		byTenant: map[uint64][]*types.KnowledgeBase{
			rootID: {company},
			deptID: ownTenantKBs,
		},
		byID: map[string]*types.KnowledgeBase{
			"company":         company,
			"dept-shared":     deptShared,
			"alice-personal":  alicePersonal,
			"bob-personal":    bobPersonal,
			"legacy-personal": legacyPersonal,
		},
	}
	tenants := &listScopeTenantRepo{
		root:    &types.Tenant{ID: rootID, Status: types.DepartmentStatusActive},
		tenants: map[uint64]*types.Tenant{rootID: {ID: rootID, Status: types.DepartmentStatusActive}},
	}
	grants := &listScopeGrants{}
	svc := &knowledgeBaseService{repo: repo, tenantRepo: tenants, kbGrantRepo: grants}

	// ① 未分享：A 只看得到自己的个人库，看不到 B 的。
	ctxA := types.WithCaller(context.Background(),
		types.Caller{TenantID: deptID, UserID: "user-a", Role: types.TenantRoleContributor})
	gotA := svc.appendCompanyVisibleKnowledgeBases(ctxA, deptID, ownTenantKBs)
	idsA := kbIDs(gotA)
	assert.Contains(t, idsA, "alice-personal", "own personal KB must stay visible")
	assert.NotContains(t, idsA, "bob-personal", "colleague personal KB must not leak (任务175/P1-1)")
	assert.NotContains(t, idsA, "legacy-personal",
		"creator-less (archived) personal KB must be hidden from same-tenant contributors (任务175返工 P2-1)")
	assert.Contains(t, idsA, "dept-shared")
	assert.Contains(t, idsA, "company")

	// ② 反向：B 也看不到 A 的。
	ctxB := types.WithCaller(context.Background(),
		types.Caller{TenantID: deptID, UserID: "user-b", Role: types.TenantRoleContributor})
	idsB := kbIDs(svc.appendCompanyVisibleKnowledgeBases(ctxB, deptID, ownTenantKBs))
	assert.Contains(t, idsB, "bob-personal")
	assert.NotContains(t, idsB, "alice-personal")

	// ③ A 显式分享给 B：B 的列表出现该库，来源标注 grant，且不是 personal。
	grants.user = []*types.KBBorrowGrant{{
		KBID: "alice-personal", GrantKind: types.KBGrantKindShare, GranteeUserID: strPtr("user-b"),
	}}
	gotBShared := svc.appendCompanyVisibleKnowledgeBases(ctxB, deptID, ownTenantKBs)
	byID := map[string]*types.KnowledgeBase{}
	for _, kb := range gotBShared {
		byID[kb.ID] = kb
	}
	require.Contains(t, byID, "alice-personal", "explicitly shared personal KB must be visible")
	assert.Equal(t, "grant", byID["alice-personal"].AccessSource)
	assert.Equal(t, string(types.KBGrantKindShare), byID["alice-personal"].AccessGrantKind)
}

// 任务175/P1-1 负对照：列表过滤不得影响公司管理员对本部门全部个人库的可见性
// 之外的其他口径——管理员同样只能看到自己的个人库，但公司库/部门库不受影响。
func TestAppendCompanyVisibleKnowledgeBasesPersonalFilterKeepsOtherTiers(t *testing.T) {
	rootID := uint64(1)
	deptID := uint64(11)
	company := &types.KnowledgeBase{ID: "company", TenantID: rootID, Hierarchy: types.KBHierarchyEnterprise}
	deptShared := &types.KnowledgeBase{ID: "dept-shared", TenantID: deptID, Hierarchy: types.KBHierarchyDepartment}
	staffPersonal := &types.KnowledgeBase{
		ID: "staff-personal", TenantID: deptID, Hierarchy: types.KBHierarchyPersonal, CreatorID: "user-staff",
	}
	ownKBs := []*types.KnowledgeBase{deptShared, staffPersonal}

	repo := &listScopeKBRepo{
		byTenant: map[uint64][]*types.KnowledgeBase{rootID: {company}, deptID: ownKBs},
		byID:     map[string]*types.KnowledgeBase{"company": company, "dept-shared": deptShared, "staff-personal": staffPersonal},
	}
	tenants := &listScopeTenantRepo{
		root:    &types.Tenant{ID: rootID, Status: types.DepartmentStatusActive},
		tenants: map[uint64]*types.Tenant{rootID: {ID: rootID, Status: types.DepartmentStatusActive}},
	}
	svc := &knowledgeBaseService{repo: repo, tenantRepo: tenants, kbGrantRepo: &listScopeGrants{}}

	// 部门管理员看本部门列表时，员工的个人库同样不进入其卡片列表。
	ctxAdmin := types.WithCaller(context.Background(),
		types.Caller{TenantID: deptID, UserID: "user-admin", Role: types.TenantRoleAdmin})
	ids := kbIDs(svc.appendCompanyVisibleKnowledgeBases(ctxAdmin, deptID, ownKBs))
	assert.NotContains(t, ids, "staff-personal")
	assert.Contains(t, ids, "dept-shared")
	assert.Contains(t, ids, "company")
}

// 任务175返工 P2-1：归档 / 无主个人库（CreatorID == ""）的列表口径必须与内容门
// `internal/application/access/hierarchy.go:82-84` 逐条一致——同租户 Owner/Admin
// 可见、同租户 Contributor/Viewer 隐藏；有显式授权时被授权人同样可见。
//
// 回归背景：任务157/A83 的 offboard(archive) 会清空离职员工个人库的 CreatorID
// 并迁入公司根租户。此前列表对 CreatorID=="" 无条件放行，普通员工能看见卡片、
// 点进去却被内容门 403，形成「列表可见但打不开」。
func TestAppendCompanyVisibleKnowledgeBasesArchivedPersonalKBPermissions(t *testing.T) {
	rootID := uint64(1)
	deptID := uint64(11)

	archivedPersonal := &types.KnowledgeBase{
		ID: "archived-personal", TenantID: deptID, Hierarchy: types.KBHierarchyPersonal, CreatorID: "",
	}
	repo := &listScopeKBRepo{
		byTenant: map[uint64][]*types.KnowledgeBase{deptID: {archivedPersonal}},
		byID:     map[string]*types.KnowledgeBase{"archived-personal": archivedPersonal},
	}
	tenants := &listScopeTenantRepo{
		root:    &types.Tenant{ID: rootID, Status: types.DepartmentStatusActive},
		tenants: map[uint64]*types.Tenant{rootID: {ID: rootID, Status: types.DepartmentStatusActive}},
	}
	grants := &listScopeGrants{}
	svc := &knowledgeBaseService{repo: repo, tenantRepo: tenants, kbGrantRepo: grants}

	listFor := func(caller types.Caller) []string {
		ctx := types.WithCaller(context.Background(), caller)
		return kbIDs(svc.appendCompanyVisibleKnowledgeBases(ctx, caller.TenantID,
			[]*types.KnowledgeBase{archivedPersonal}))
	}

	// 正例：同租户 Owner / Admin 可见（与内容门同一规则）。
	for _, role := range []types.TenantRole{types.TenantRoleOwner, types.TenantRoleAdmin} {
		ids := listFor(types.Caller{TenantID: deptID, UserID: "same-tenant-admin", Role: role})
		assert.Contains(t, ids, "archived-personal",
			"same-tenant %s must still see the archived personal KB (matches content gate)", role)
	}

	// 反例：同租户普通成员隐藏（否则点进去 403）。
	for _, role := range []types.TenantRole{types.TenantRoleContributor, types.TenantRoleViewer} {
		ids := listFor(types.Caller{TenantID: deptID, UserID: "same-tenant-staff", Role: role})
		assert.NotContains(t, ids, "archived-personal",
			"same-tenant %s must not see the archived personal KB (content gate would 403)", role)
	}

	// 反例：跨租户管理员也看不到（内容门要求同租户）。
	ids := listFor(types.Caller{TenantID: 99, UserID: "other-tenant-admin", Role: types.TenantRoleAdmin})
	assert.NotContains(t, ids, "archived-personal", "cross-tenant admin must not see another tenant's archived KB")

	// 反例：没有调用者信息（空 caller）时 fail-closed。
	ids = listFor(types.Caller{})
	assert.NotContains(t, ids, "archived-personal", "empty caller must fail closed")

	// 正例：显式授权优先——被授权的普通成员可见并标注 grant。
	grants.user = []*types.KBBorrowGrant{{
		KBID: "archived-personal", GrantKind: types.KBGrantKindShare, GranteeUserID: strPtr("same-tenant-staff"),
	}}
	got := svc.appendCompanyVisibleKnowledgeBases(
		types.WithCaller(context.Background(),
			types.Caller{TenantID: deptID, UserID: "same-tenant-staff", Role: types.TenantRoleContributor}),
		deptID, []*types.KnowledgeBase{archivedPersonal})
	byID := map[string]*types.KnowledgeBase{}
	for _, kb := range got {
		byID[kb.ID] = kb
	}
	require.Contains(t, byID, "archived-personal", "explicit grant must surface the archived personal KB")
	assert.Equal(t, "grant", byID["archived-personal"].AccessSource)
	assert.Equal(t, string(types.KBGrantKindShare), byID["archived-personal"].AccessGrantKind)
}
