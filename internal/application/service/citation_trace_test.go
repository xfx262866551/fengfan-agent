package service

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// buildTraceHarness 建溯源判定底座：库 100 的部门库（正常）+ 敏感库（协议未签）。
func buildTraceHarness(t *testing.T, signed bool) (*CitationTraceChecker, *tierMetaLookup, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.EnterprisePlatformSettings{}, &types.EnterpriseKBColumns{},
		&types.KBAccessRequest{},
	))
	require.NoError(t, db.Exec(
		`INSERT INTO enterprise_platform_settings (id, enterprise_agreement_signed) VALUES (1, ?)`, signed,
	).Error)
	require.NoError(t, db.Create(&types.EnterpriseKBColumns{
		ID: "kb-dept", TenantID: 100, CreatorID: "creator-1",
		Hierarchy: "department", DataLevel: "normal",
	}).Error)
	require.NoError(t, db.Create(&types.EnterpriseKBColumns{
		ID: "kb-sens", TenantID: 100, CreatorID: "creator-1",
		Hierarchy: "department", DataLevel: "sensitive",
	}).Error)
	meta := tierMetaLookup{db: db}
	gates := access.EnterpriseGates{
		Meta: meta,
		ShareReadable: func(ctx context.Context, kbID string, kbTenantID uint64, required types.OrgMemberRole) (bool, error) {
			return kbTenantID == 100, nil
		},
		Agreement: tierAgreementGate{db: db},
	}
	checker := NewCitationTraceChecker(gates, meta)
	return checker, &meta, db
}

func callerCtx(t *testing.T, tenant uint64, userID string) context.Context {
	return types.WithCaller(context.Background(),
		types.Caller{TenantID: tenant, UserID: userID, Role: types.TenantRoleAdmin})
}

// A8 正例：全部引用可溯源 → rate 100%
func TestTraceabilityFullTraceable(t *testing.T) {
	checker, _, _ := buildTraceHarness(t, true)
	caller := callerCtx(t, 100, "user-1")
	citations := []CitationRef{
		{ChunkID: "c1", KnowledgeBaseID: "kb-dept", KnowledgeBaseTenantID: 100},
		{ChunkID: "c2", KnowledgeBaseID: "kb-dept", KnowledgeBaseTenantID: 100},
	}
	report := checker.CheckTraceability(caller, citations)
	assert.Equal(t, 2, report.Total)
	assert.Equal(t, 2, report.Traceable)
	assert.Equal(t, 1.0, report.Rate)
	assert.Empty(t, report.Untraceable)
}

// A8 负对照：无权库的引用 = 泄露 → 不可溯源
func TestTraceabilityForeignKBRefBlocked(t *testing.T) {
	checker, _, _ := buildTraceHarness(t, true)
	caller := callerCtx(t, 100, "user-1")
	citations := []CitationRef{
		{ChunkID: "c-foreign", KnowledgeBaseID: "kb-foreign", KnowledgeBaseTenantID: 200},
	}
	report := checker.CheckTraceability(caller, citations)
	assert.Equal(t, 0, report.Traceable)
	require.Len(t, report.Untraceable, 1)
	assert.Equal(t, "c-foreign", report.Untraceable[0])
}

// 负对照：敏感库引用在协议未签时 → 不可溯源（fail-closed 延伸到溯源面）
func TestTraceabilitySensitiveRefBlockedWithoutAgreement(t *testing.T) {
	checker, _, _ := buildTraceHarness(t, false)
	caller := callerCtx(t, 100, "user-1")
	citations := []CitationRef{
		{ChunkID: "c-sens", KnowledgeBaseID: "kb-sens", KnowledgeBaseTenantID: 100},
	}
	report := checker.CheckTraceability(caller, citations)
	assert.Equal(t, 0, report.Traceable)
	require.Len(t, report.Untraceable, 1)
}

// 负对照：结构残缺（缺 chunk_id 或 kb_id）→ 不可溯源
func TestTraceabilityMalformedRefBlocked(t *testing.T) {
	checker, _, _ := buildTraceHarness(t, true)
	caller := callerCtx(t, 100, "user-1")
	citations := []CitationRef{
		{ChunkID: "", KnowledgeBaseID: "kb-dept", KnowledgeBaseTenantID: 100},
		{ChunkID: "c-3", KnowledgeBaseID: "", KnowledgeBaseTenantID: 100},
	}
	report := checker.CheckTraceability(caller, citations)
	assert.Equal(t, 2, report.Total)
	assert.Equal(t, 0, report.Traceable)
}

// 正例：协议签妥后敏感库引用可溯源
func TestTraceabilitySensitiveRefTraceableAfterSigning(t *testing.T) {
	checker, _, _ := buildTraceHarness(t, true)
	caller := callerCtx(t, 100, "user-1")
	citations := []CitationRef{
		{ChunkID: "c-sens", KnowledgeBaseID: "kb-sens", KnowledgeBaseTenantID: 100},
	}
	report := checker.CheckTraceability(caller, citations)
	assert.Equal(t, 1.0, report.Rate)
}

// ---- 任务98：A3 借调授权与溯源判定同口径 ----

// newGrantAwareHarness 在标准底座上外挂 A3 授权仓储，返回带 grants 判定的 checker。
// ShareReadable 模拟检索层的真实口径：只认同租户（跨租户走 grants）。
func newGrantAwareHarness(t *testing.T) (*CitationTraceChecker, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.EnterprisePlatformSettings{}, &types.EnterpriseKBColumns{},
		&types.KBAccessRequest{},
	))
	require.NoError(t, db.Exec(
		`INSERT INTO enterprise_platform_settings (id, enterprise_agreement_signed) VALUES (1, true)`).Error)
	require.NoError(t, db.Create(&types.EnterpriseKBColumns{
		ID: "kb-company", TenantID: 100, CreatorID: "creator-1",
		Hierarchy: "enterprise", DataLevel: "normal",
	}).Error)

	meta := tierMetaLookup{db: db}
	gates := access.EnterpriseGates{
		Meta: meta,
		ShareReadable: func(ctx context.Context, kbID string, kbTenantID uint64, required types.OrgMemberRole) (bool, error) {
			// 检索层的真实口径：同租户可读；跨租户仅当持有已批准借调授权。
			caller := types.CallerFromContext(ctx)
			return caller != (types.Caller{}) && caller.TenantID == kbTenantID, nil
		},
		Agreement: tierAgreementGate{db: db},
	}
	checker := NewCitationTraceChecker(gates, meta)
	repo := repository.NewKBAccessRequestRepository(db)
	checker.WithApprovedGrants(repo.HasApprovedGrant)
	return checker, db
}

// 借调授权（A3 批准）用户的跨租户引用必须可溯源——检索层认 grants，
// 溯源若不认，借调用户的评测全红（任务98 实测发现）。
func TestTraceabilityApprovedGrantCrossTenantTraceable(t *testing.T) {
	checker, db := newGrantAwareHarness(t)
	caller := callerCtx(t, 200, "zhangsan")
	require.NoError(t, db.Create(&types.KBAccessRequest{
		ID: "req-1", KnowledgeBaseID: "kb-company", RequesterUserID: "zhangsan",
		RequesterTenantID: 200, OwnerTenantID: 100,
		Status: string(types.KBAccessRequestApproved),
	}).Error)

	citations := []CitationRef{
		{ChunkID: "c1", KnowledgeBaseID: "kb-company", KnowledgeBaseTenantID: 100},
	}
	report := checker.CheckTraceability(caller, citations)
	assert.Equal(t, 1, report.Traceable)
	assert.Empty(t, report.Untraceable)
}

// 无授权的跨租户引用保持 fail-closed：grants 判定不得放宽无权访问。
func TestTraceabilityNoGrantCrossTenantStillUntraceable(t *testing.T) {
	checker, _ := newGrantAwareHarness(t)
	caller := callerCtx(t, 200, "lisi")
	citations := []CitationRef{
		{ChunkID: "c1", KnowledgeBaseID: "kb-company", KnowledgeBaseTenantID: 100},
	}
	report := checker.CheckTraceability(caller, citations)
	assert.Equal(t, 0, report.Traceable)
	require.Len(t, report.Untraceable, 1)
}

// 过期的借调授权不算数（HasApprovedGrant 的未过期条件）。
func TestTraceabilityExpiredGrantStillUntraceable(t *testing.T) {
	checker, db := newGrantAwareHarness(t)
	caller := callerCtx(t, 200, "wangwu")
	past := time.Now().Add(-time.Hour)
	require.NoError(t, db.Create(&types.KBAccessRequest{
		ID: "req-exp", KnowledgeBaseID: "kb-company", RequesterUserID: "wangwu",
		RequesterTenantID: 200, OwnerTenantID: 100,
		Status:    string(types.KBAccessRequestApproved),
		ExpiresAt: &past,
	}).Error)
	citations := []CitationRef{
		{ChunkID: "c1", KnowledgeBaseID: "kb-company", KnowledgeBaseTenantID: 100},
	}
	report := checker.CheckTraceability(caller, citations)
	assert.Equal(t, 0, report.Traceable)
}
