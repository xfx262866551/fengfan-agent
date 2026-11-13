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

// newTierGateDB 建内存库并种数据：协议开关 + 两个库（部门库/敏感库）。
func newTierGateDB(t *testing.T, signed bool) *gorm.DB {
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
	require.NoError(t, db.Create(&types.EnterpriseKBColumns{
		ID: "kb-pers", TenantID: 100, CreatorID: "creator-1",
		Hierarchy: "personal", DataLevel: "normal",
	}).Error)
	return db
}

func buildGates(db *gorm.DB, shareGranted func(kbID string, tenantID uint64) bool) access.EnterpriseGates {
	return access.EnterpriseGates{
		Meta: tierMetaLookup{db: db},
		ShareReadable: func(ctx context.Context, kbID string, kbTenantID uint64, required types.OrgMemberRole) (bool, error) {
			if shareGranted == nil {
				return true, nil
			}
			return shareGranted(kbID, kbTenantID), nil
		},
		Agreement: tierAgreementGate{db: db},
	}
}

// tierMetaLookup 适配 db 元数据查询到 access.KBMetaLookup 端口。
type tierMetaLookup struct{ db *gorm.DB }

func (l tierMetaLookup) GetKBTierMeta(
	ctx context.Context, kbID string,
) (access.KBMeta, bool, error) {
	var kb types.EnterpriseKBColumns
	err := l.db.WithContext(ctx).Where("id = ?", kbID).First(&kb).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return access.KBMeta{}, false, nil
		}
		return access.KBMeta{}, false, err
	}
	return access.KBMeta{
		ID: kb.ID, Hierarchy: types.KBHierarchy(kb.Hierarchy),
		DataLevel: types.DataLevel(kb.DataLevel), CreatorID: kb.CreatorID,
		Name: kb.Name, TenantID: kb.TenantID,
	}, true, nil
}

// tierAgreementGate 适配 db 协议开关查询到 access 端口。
type tierAgreementGate struct{ db *gorm.DB }

func (g tierAgreementGate) EnterpriseAgreementSigned() bool {
	var settings types.EnterprisePlatformSettings
	err := g.db.Where("id = ?", 1).First(&settings).Error
	if err != nil {
		return false
	}
	return settings.EnterpriseAgreementSigned
}

// A2/A4 集成：门开 → 部门库可读；跨租户库拦下（共享判定只放行租户 100）
func TestGatesDepartmentReadableForeignBlocked(t *testing.T) {
	db := newTierGateDB(t, false)
	gates := buildGates(db, func(kbID string, tenantID uint64) bool {
		return tenantID == 100
	})
	caller := types.WithCaller(context.Background(),
		types.Caller{TenantID: 100, UserID: "u-1", Role: types.TenantRoleAdmin})

	ok, err := gates.CheckReadableForKB(caller, "kb-dept", 100, types.OrgRoleViewer)
	require.NoError(t, err)
	assert.True(t, ok)

	ok, err = gates.CheckReadableForKB(caller, "kb-dept", 200, types.OrgRoleViewer)
	require.NoError(t, err)
	assert.False(t, ok) // 跨租户 → 共享判定拦
}

// A5 集成：敏感库未签协议 → 拦；签了 → 放
func TestGatesSensitiveToggle(t *testing.T) {
	db := newTierGateDB(t, false)
	gates := buildGates(db, nil)
	caller := types.WithCaller(context.Background(),
		types.Caller{TenantID: 100, UserID: "admin", Role: types.TenantRoleAdmin})

	ok, err := gates.CheckReadableForKB(caller, "kb-sens", 100, types.OrgRoleViewer)
	require.NoError(t, err)
	assert.False(t, ok)

	// 翻开关
	require.NoError(t, db.Exec(
		`UPDATE enterprise_platform_settings SET enterprise_agreement_signed = true WHERE id = 1`).Error)
	ok, err = gates.CheckReadableForKB(caller, "kb-sens", 100, types.OrgRoleViewer)
	require.NoError(t, err)
	assert.True(t, ok)
}

// D1 修订三④ 集成：个人库仅创建者可读
func TestGatesPersonalCreatorOnly(t *testing.T) {
	db := newTierGateDB(t, true)
	gates := buildGates(db, nil)
	creator := types.WithCaller(context.Background(),
		types.Caller{TenantID: 100, UserID: "creator-1", Role: types.TenantRoleAdmin})
	other := types.WithCaller(context.Background(),
		types.Caller{TenantID: 100, UserID: "someone", Role: types.TenantRoleAdmin})

	ok, err := gates.CheckReadableForKB(creator, "kb-pers", 100, types.OrgRoleViewer)
	require.NoError(t, err)
	assert.True(t, ok)

	ok, err = gates.CheckReadableForKB(other, "kb-pers", 100, types.OrgRoleViewer)
	require.NoError(t, err)
	assert.False(t, ok)
}

// 向后兼容：门未设 → authorizeKBAccessWithTiers 不跑层级判定
func TestNilGateSkipsTierChecks(t *testing.T) {
	svc := &knowledgeBaseService{}
	assert.Nil(t, svc.enterpriseTierGate)
	// nil 门时 authorizeKBAccessWithTiers 只执行上游授权（kbShareService 为 nil 时不崩）
	err := svc.authorizeKBAccessWithTiers(context.Background(), nil)
	require.NoError(t, err)
}
