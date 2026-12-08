package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/reranking"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type depthTenantLookup struct {
	tenants map[uint64]*types.Tenant
}

func (d *depthTenantLookup) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	return d.tenants[id], nil
}

func (d *depthTenantLookup) ListChildTenants(_ context.Context, parentID uint64) ([]*types.Tenant, error) {
	var out []*types.Tenant
	for _, t := range d.tenants {
		if t.ParentID != nil && *t.ParentID == parentID {
			out = append(out, t)
		}
	}
	return out, nil
}

func (d *depthTenantLookup) ListTenants(_ context.Context) ([]*types.Tenant, error) {
	out := make([]*types.Tenant, 0, len(d.tenants))
	for _, t := range d.tenants {
		out = append(out, t)
	}
	return out, nil
}

func TestProdAuditBudgetResolvesMultiHopCompanyRoot(t *testing.T) {
	rootID := uint64(1)
	deptID := uint64(10)
	subDeptID := uint64(100)
	svc := newBudgetQuotaServiceCore()
	svc.tenants = &depthTenantLookup{
		tenants: map[uint64]*types.Tenant{
			rootID:    {ID: rootID, Name: "Company"},
			deptID:    {ID: deptID, Name: "Engineering", ParentID: &rootID},
			subDeptID: {ID: subDeptID, Name: "Platform Team", ParentID: &deptID},
		},
	}

	gotRoot, gotDept, err := svc.resolveCallerRootAndDept(context.Background(), subDeptID)
	require.NoError(t, err)
	assert.Equal(t, rootID, gotRoot, "depth-2 sub-department must resolve to true company root")
	assert.Equal(t, subDeptID, gotDept)
}

func TestProdAuditRerankPreservesDemoteExpiryWeight(t *testing.T) {
	fresh := &types.SearchResult{Score: 0.9, IsExpired: false}
	expired := &types.SearchResult{Score: 0.9 * types.DemoteExpiryWeight, IsExpired: true}

	freshScore := reranking.CompositeScore(fresh, 0.95, fresh.Score)
	expiredScore := reranking.CompositeScore(expired, 0.95, expired.Score)

	assert.Less(t, expiredScore, freshScore*0.5, "reranked expired chunk must retain demote penalty")
}

func TestProdAuditLocalLoginGuardLocksAndResets(t *testing.T) {
	g := NewLoginGuard(nil)
	ctx := context.Background()
	id := "audit-user@example.com"
	for i := 0; i < loginLockThreshold-1; i++ {
		assert.False(t, g.RecordFailure(ctx, id))
		assert.False(t, g.Locked(ctx, id))
	}
	assert.True(t, g.RecordFailure(ctx, id))
	assert.True(t, g.Locked(ctx, id))
	g.Reset(ctx, id)
	assert.False(t, g.Locked(ctx, id))
}
