package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/access"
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
