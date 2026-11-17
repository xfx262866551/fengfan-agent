package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
			{KBID: "other-dept", GranteeUserID: strPtr("user-1")},
			{KBID: "disabled-dept", GranteeUserID: strPtr("user-1")},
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
}
