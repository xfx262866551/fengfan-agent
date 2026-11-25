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

// fakeQualityRepo 返回固定行，并记录调用参数，用于断言权限口径与查询口径。
type fakeQualityRepo struct {
	rows     []*interfaces.ZeroHitDocRow
	scopes   [][]uint64
	maxHits  []int
	sinceGot []time.Time
}

func (r *fakeQualityRepo) ZeroHitDocs(
	_ context.Context, scopeTenantIDs []uint64, since time.Time, maxHits int, _ int,
) ([]*interfaces.ZeroHitDocRow, error) {
	r.scopes = append(r.scopes, scopeTenantIDs)
	r.maxHits = append(r.maxHits, maxHits)
	r.sinceGot = append(r.sinceGot, since)
	return r.rows, nil
}

// fakeQualityTenants 提供 GetTenantByID + ListChildTenants。
type fakeQualityTenants struct {
	tenants  map[uint64]*types.Tenant
	children []*types.Tenant
}

func (r *fakeQualityTenants) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	return r.tenants[id], nil
}

func (r *fakeQualityTenants) ListChildTenants(_ context.Context, _ uint64) ([]*types.Tenant, error) {
	return r.children, nil
}

func newQualityService(t *testing.T) (*KnowledgeQualityService, *fakeQualityRepo) {
	t.Helper()
	repo := &fakeQualityRepo{}
	tenants := &fakeQualityTenants{
		tenants: map[uint64]*types.Tenant{
			1: {ID: 1, ParentID: nil},
			2: {ID: 2, ParentID: uint64Ptr(1)},
		},
		children: []*types.Tenant{{ID: 2, ParentID: uint64Ptr(1)}},
	}
	// 直接设置窄接口字段：dig 只认完整 TenantRepository，但测试只需要
	// 两个方法，用窄接口替身更省。
	svc := NewKnowledgeQualityService(repo, nil)
	svc.tenants = tenants
	return svc, repo
}

func uint64Ptr(v uint64) *uint64 { return &v }

// 公司管理员：作用域覆盖根租户 + 全部子部门。
func TestZeroHitDocsCompanyAdminScope(t *testing.T) {
	svc, repo := newQualityService(t)
	now := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	svc.WithClock(func() time.Time { return now })
	repo.rows = []*interfaces.ZeroHitDocRow{
		{KnowledgeID: "k1", Title: "零命中文档", HitCount: 0},
	}

	res, err := svc.ZeroHitDocs(context.Background(), types.Caller{
		TenantID: 1, UserID: "admin", Role: types.TenantRoleAdmin,
	}, 30, 0, 200)
	require.NoError(t, err)
	assert.Equal(t, 1, res.Total)
	assert.Equal(t, 30, res.Days)
	assert.Equal(t, 0, res.MaxHits)
	assert.Equal(t, 2, res.ScopeTenant, "根 + 一个子部门")

	require.Len(t, repo.scopes, 1)
	assert.ElementsMatch(t, []uint64{1, 2}, repo.scopes[0])
	require.Len(t, repo.sinceGot, 1)
	assert.Equal(t, now.Add(-30*24*time.Hour), repo.sinceGot[0])
}

// 平台系统管理员：即使活动租户是根，也要拿到根 + 子部门的完整范围。
// 曾经的实现只返回活动租户，导致系统管理员看不到部门数据。
func TestZeroHitDocsSystemAdminExpandsToCompany(t *testing.T) {
	svc, repo := newQualityService(t)
	ctx := context.WithValue(context.Background(), types.SystemAdminContextKey, true)

	_, err := svc.ZeroHitDocs(ctx, types.Caller{
		TenantID: 1, UserID: "sysadmin", Role: types.TenantRoleViewer,
	}, 30, 0, 200)
	require.NoError(t, err)
	require.Len(t, repo.scopes, 1)
	assert.ElementsMatch(t, []uint64{1, 2}, repo.scopes[0])
}

// 任务156 ⑥（负对照）：部门管理员访问巡检 → 403。
func TestZeroHitDocsDepartmentAdminForbidden(t *testing.T) {
	svc, repo := newQualityService(t)
	_, err := svc.ZeroHitDocs(context.Background(), types.Caller{
		TenantID: 2, UserID: "dept-admin", Role: types.TenantRoleAdmin,
	}, 30, 0, 200)
	require.Error(t, err)
	assert.Empty(t, repo.scopes, "被拒的调用不得触到仓储")
}

// 任务156 ⑥（负对照）：员工访问巡检 → 403。
func TestZeroHitDocsViewerForbidden(t *testing.T) {
	svc, repo := newQualityService(t)
	_, err := svc.ZeroHitDocs(context.Background(), types.Caller{
		TenantID: 1, UserID: "staff", Role: types.TenantRoleViewer,
	}, 30, 0, 200)
	require.Error(t, err)
	assert.Empty(t, repo.scopes)
}

// 未登录调用直接挡住。
func TestZeroHitDocsUnauthenticated(t *testing.T) {
	svc, repo := newQualityService(t)
	_, err := svc.ZeroHitDocs(context.Background(), types.Caller{TenantID: 1}, 30, 0, 200)
	require.Error(t, err)
	assert.Empty(t, repo.scopes)
}

// 窗口与上限入参被夹紧，避免负天数/超大 limit 打到库上。
func TestZeroHitDocsClampsQuery(t *testing.T) {
	svc, repo := newQualityService(t)
	now := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	svc.WithClock(func() time.Time { return now })

	_, err := svc.ZeroHitDocs(context.Background(), types.Caller{
		TenantID: 1, UserID: "admin", Role: types.TenantRoleAdmin,
	}, 0, -5, 100000)
	require.NoError(t, err)
	require.Len(t, repo.sinceGot, 1)
	assert.Equal(t, now.Add(-30*24*time.Hour), repo.sinceGot[0], "0 天回落到 30")
	assert.Equal(t, 0, repo.maxHits[0], "负数 max_hits 夹到 0")
}
