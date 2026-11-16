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

// A32 / PRD 7.2-32：写权限按层级锁定，且写 ⊆ 读。
func newWriteTierHarness(t *testing.T, agentSigned bool) (*knowledgeBaseService, func(types.Caller) context.Context) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Tenant{}, &types.EnterpriseKBColumns{}))

	parent1 := uint64(1)
	parent2 := uint64(2)
	for _, tenant := range []*types.Tenant{
		{ID: 1, Name: "root"},
		{ID: 2, Name: "dept", ParentID: &parent1},
		{ID: 3, Name: "subdept", ParentID: &parent2},
	} {
		require.NoError(t, db.Create(tenant).Error)
	}
	for _, kb := range []*types.EnterpriseKBColumns{
		{ID: "kb-personal", TenantID: 2, CreatorID: "u-owner", Name: "personal", Hierarchy: "personal", DataLevel: "normal"},
		{ID: "kb-dept", TenantID: 2, CreatorID: "u-contrib", Name: "dept", Hierarchy: "department", DataLevel: "normal"},
		{ID: "kb-enterprise", TenantID: 1, CreatorID: "u-admin", Name: "enterprise", Hierarchy: "enterprise", DataLevel: "normal"},
		{ID: "kb-sensitive", TenantID: 2, CreatorID: "u-admin", Name: "sensitive", Hierarchy: "department", DataLevel: "sensitive"},
		{ID: "kb-unknown", TenantID: 2, CreatorID: "u-admin", Name: "unknown", Hierarchy: "mega", DataLevel: "normal"},
	} {
		require.NoError(t, db.Create(kb).Error)
	}

	svc := &knowledgeBaseService{
		tenantRepo: repository.NewTenantRepository(db),
		enterpriseGates: access.EnterpriseGates{
			Meta: &tierMetaLookupAdapter{repo: repository.NewEnterpriseTierMetaRepository(db)},
			ShareReadable: func(ctx context.Context, _ string, kbTenantID uint64, _ types.OrgMemberRole) (bool, error) {
				return types.CallerFromContext(ctx).TenantID == kbTenantID, nil
			},
			Agreement: access.StaticAgreementGate{Signed: agentSigned},
		},
		enterpriseTierWriteGate: func(context.Context) bool { return true },
	}
	ctxFor := func(caller types.Caller) context.Context {
		return types.WithCaller(context.Background(), caller.Normalize())
	}
	return svc, ctxFor
}

func TestCheckWritableForKBTierMatrix(t *testing.T) {
	svc, ctxFor := newWriteTierHarness(t, false)

	cases := []struct {
		name   string
		caller types.Caller
		kbID   string
		want   bool
	}{
		{"personal creator writes", types.Caller{TenantID: 2, UserID: "u-owner", Role: types.TenantRoleViewer}, "kb-personal", true},
		{"personal other denied even as admin", types.Caller{TenantID: 2, UserID: "u-admin", Role: types.TenantRoleAdmin}, "kb-personal", false},
		{"department contributor denied", types.Caller{TenantID: 2, UserID: "u-contrib", Role: types.TenantRoleContributor}, "kb-dept", false},
		{"department admin writes", types.Caller{TenantID: 2, UserID: "u-admin", Role: types.TenantRoleAdmin}, "kb-dept", true},
		{"root admin cannot write child dept KB", types.Caller{TenantID: 1, UserID: "u-admin", Role: types.TenantRoleAdmin}, "kb-dept", false},
		{"enterprise employee denied", types.Caller{TenantID: 1, UserID: "u-emp", Role: types.TenantRoleContributor}, "kb-enterprise", false},
		{"enterprise root admin writes", types.Caller{TenantID: 1, UserID: "u-admin", Role: types.TenantRoleAdmin}, "kb-enterprise", true},
		{"dept admin cannot write enterprise KB", types.Caller{TenantID: 2, UserID: "u-admin", Role: types.TenantRoleAdmin}, "kb-enterprise", false},
		{"sensitive unsigned read blocked so write blocked", types.Caller{TenantID: 2, UserID: "u-admin", Role: types.TenantRoleAdmin}, "kb-sensitive", false},
		{"unknown hierarchy denied", types.Caller{TenantID: 2, UserID: "u-admin", Role: types.TenantRoleAdmin}, "kb-unknown", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kbTenant := map[string]uint64{
				"kb-personal": 2, "kb-dept": 2, "kb-enterprise": 1,
				"kb-sensitive": 2, "kb-unknown": 2,
			}[tc.kbID]
			got, err := svc.CheckWritableForKB(ctxFor(tc.caller), tc.kbID, kbTenant)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestCheckWritableForKBSensitiveAfterAgreement(t *testing.T) {
	svc, ctxFor := newWriteTierHarness(t, true)
	got, err := svc.CheckWritableForKB(
		ctxFor(types.Caller{TenantID: 2, UserID: "u-admin", Role: types.TenantRoleAdmin}),
		"kb-sensitive", 2)
	require.NoError(t, err)
	assert.True(t, got)
}

func TestCheckWritableForKBSwitchOffKeepsLegacy(t *testing.T) {
	svc, ctxFor := newWriteTierHarness(t, false)
	svc.enterpriseTierWriteGate = func(context.Context) bool { return false }

	for _, kb := range []string{"kb-personal", "kb-dept", "kb-enterprise", "kb-sensitive", "kb-unknown"} {
		got, err := svc.CheckWritableForKB(
			ctxFor(types.Caller{TenantID: 2, UserID: "u-contrib", Role: types.TenantRoleContributor}), kb, 2)
		require.NoError(t, err)
		assert.True(t, got, "switch off must restore the old creator-OR-admin behaviour for %s", kb)
	}
}

// 写 ⊆ 读：读门拒绝时写门不能放行（个人库他人、敏感未签、未知层级）。
func TestWritableIsSubsetOfReadable(t *testing.T) {
	svc, ctxFor := newWriteTierHarness(t, false)
	for _, tc := range []struct {
		caller types.Caller
		kbID   string
		tenant uint64
	}{
		{types.Caller{TenantID: 2, UserID: "u-other", Role: types.TenantRoleAdmin}, "kb-personal", 2},
		{types.Caller{TenantID: 2, UserID: "u-admin", Role: types.TenantRoleAdmin}, "kb-sensitive", 2},
	} {
		readable, _, err := svc.enterpriseGates.CheckReadable(ctxFor(tc.caller), tc.kbID, tc.tenant, types.OrgRoleViewer)
		require.NoError(t, err)
		require.False(t, readable)
		writable, err := svc.CheckWritableForKB(ctxFor(tc.caller), tc.kbID, tc.tenant)
		require.NoError(t, err)
		assert.False(t, writable, "write must not outlive read for %s", tc.kbID)
	}
}
