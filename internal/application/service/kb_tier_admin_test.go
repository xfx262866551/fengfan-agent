package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newTierAdminHarness(t *testing.T) (*KBTierAdminService, *stubAuditService) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.EnterprisePlatformSettings{}, &types.EnterpriseKBColumns{},
		&types.KBAccessRequest{}, &types.AuditLog{},
	))
	// 单行设置表种子（对齐迁移的 INSERT seed）
	require.NoError(t, db.Exec(`INSERT INTO enterprise_platform_settings (id) VALUES (1)`).Error)
	audit := &stubAuditService{}
	requests := repository.NewKBAccessRequestRepository(db)
	return NewKBTierAdminService(db, requests, audit), audit
}

func adminCaller(tenant uint64, userID string) AdminCaller {
	return AdminCaller{TenantID: tenant, UserID: userID, IsAdmin: true}
}

// A1 配置面：库主租户管理员设置层级与分级，落审计
func TestSetKBTierByOwnerAdmin(t *testing.T) {
	svc, audit := newTierAdminHarness(t)
	ctx := context.Background()
	require.NoError(t, svc.db.Create(&types.EnterpriseKBColumns{
		ID: "kb-1", TenantID: 100, CreatorID: "creator-1",
	}).Error)
	err := svc.SetKBTier(ctx, adminCaller(100, "admin-1"), "kb-1",
		types.KBHierarchyEnterprise, types.DataLevelSensitive, nil, false)
	require.NoError(t, err)
	var kb types.EnterpriseKBColumns
	require.NoError(t, svc.db.Where("id = ?", "kb-1").First(&kb).Error)
	assert.Equal(t, string(types.KBHierarchyEnterprise), kb.Hierarchy)
	assert.Equal(t, string(types.DataLevelSensitive), kb.DataLevel)
	// 审计落账
	assert.Len(t, audit.entries, 1)
	assert.Equal(t, types.AuditAction("kb_tier_updated"), audit.entries[0].Action)
}

// 隔离负对照：其他租户的管理员改不了我的库（A1 隔离面）
func TestSetKBTierForeignAdminForbidden(t *testing.T) {
	svc, audit := newTierAdminHarness(t)
	ctx := context.Background()
	require.NoError(t, svc.db.Create(&types.EnterpriseKBColumns{
		ID: "kb-1", TenantID: 100, CreatorID: "creator-1",
	}).Error)
	err := svc.SetKBTier(ctx, adminCaller(200, "admin-2"), "kb-1",
		types.KBHierarchyEnterprise, types.DataLevelNormal, nil, false)
	assert.ErrorIs(t, err, ErrForbidden)
	assert.Empty(t, audit.entries)
}

// 非法层级/分级 → ErrInvalidTier
func TestSetKBTierInvalidValues(t *testing.T) {
	svc, _ := newTierAdminHarness(t)
	ctx := context.Background()
	require.NoError(t, svc.db.Create(&types.EnterpriseKBColumns{
		ID: "kb-1", TenantID: 100, CreatorID: "creator-1",
	}).Error)
	err := svc.SetKBTier(ctx, adminCaller(100, "admin-1"), "kb-1", "mega", types.DataLevelNormal, nil, false)
	assert.ErrorIs(t, err, ErrInvalidTier)
}

// A36⑤：库级上限只存不判——设置后落库、可回显、可恢复不限，审计记有效值。
func TestSetKBTierStoresStorageQuota(t *testing.T) {
	svc, audit := newTierAdminHarness(t)
	ctx := context.Background()
	require.NoError(t, svc.db.Create(&types.EnterpriseKBColumns{
		ID: "kb-1", TenantID: 100, CreatorID: "creator-1", Name: "kb",
	}).Error)

	quota := int64(5 * 1024 * 1024 * 1024)
	require.NoError(t, svc.SetKBTier(ctx, adminCaller(100, "admin-1"), "kb-1",
		types.KBHierarchyDepartment, types.DataLevelNormal, &quota, false))

	var kb types.EnterpriseKBColumns
	require.NoError(t, svc.db.Where("id = ?", "kb-1").First(&kb).Error)
	require.NotNil(t, kb.StorageQuota)
	assert.Equal(t, quota, *kb.StorageQuota)

	// GET /knowledge-bases/:id marshals types.KnowledgeBase; the same column
	// must be visible there for "保存回显".
	var main types.KnowledgeBase
	require.NoError(t, svc.db.Unscoped().Select("id", "storage_quota").
		Where("id = ?", "kb-1").First(&main).Error)
	require.NotNil(t, main.StorageQuota)
	assert.Equal(t, quota, *main.StorageQuota)

	// Omitted storage_quota keeps the current value.
	require.NoError(t, svc.SetKBTier(ctx, adminCaller(100, "admin-1"), "kb-1",
		types.KBHierarchyEnterprise, types.DataLevelNormal, nil, false))
	require.NoError(t, svc.db.Where("id = ?", "kb-1").First(&kb).Error)
	require.NotNil(t, kb.StorageQuota)
	assert.Equal(t, quota, *kb.StorageQuota)

	// clear_storage_quota restores NULL = unlimited.
	require.NoError(t, svc.SetKBTier(ctx, adminCaller(100, "admin-1"), "kb-1",
		types.KBHierarchyEnterprise, types.DataLevelNormal, nil, true))
	require.NoError(t, svc.db.Where("id = ?", "kb-1").First(&kb).Error)
	assert.Nil(t, kb.StorageQuota)

	// Three updates, each audited with the effective value.
	require.Len(t, audit.entries, 3)
	var lastDetails map[string]string
	require.NoError(t, json.Unmarshal([]byte(audit.entries[2].Details), &lastDetails))
	assert.Equal(t, "unlimited", lastDetails["storage_quota"])
	require.NoError(t, json.Unmarshal([]byte(audit.entries[0].Details), &lastDetails))
	assert.Equal(t, "5368709120", lastDetails["storage_quota"])
}

func TestSetKBTierRejectsInvalidStorageQuota(t *testing.T) {
	svc, audit := newTierAdminHarness(t)
	ctx := context.Background()
	require.NoError(t, svc.db.Create(&types.EnterpriseKBColumns{
		ID: "kb-1", TenantID: 100, CreatorID: "creator-1", Name: "kb",
	}).Error)

	negative := int64(-1)
	err := svc.SetKBTier(ctx, adminCaller(100, "admin-1"), "kb-1",
		types.KBHierarchyDepartment, types.DataLevelNormal, &negative, false)
	assert.ErrorIs(t, err, ErrInvalidStorageQuota)

	positive := int64(1024)
	err = svc.SetKBTier(ctx, adminCaller(100, "admin-1"), "kb-1",
		types.KBHierarchyDepartment, types.DataLevelNormal, &positive, true)
	assert.ErrorIs(t, err, ErrInvalidStorageQuota)
	assert.Empty(t, audit.entries)

	var kb types.EnterpriseKBColumns
	require.NoError(t, svc.db.Where("id = ?", "kb-1").First(&kb).Error)
	assert.Nil(t, kb.StorageQuota)
}

// A5：协议开关默认未签 → 管理员签妥 → 读回为 true，落审计
func TestAgreementToggle(t *testing.T) {
	svc, audit := newTierAdminHarness(t)
	ctx := context.Background()
	signed, err := svc.AgreementSigned(ctx)
	require.NoError(t, err)
	assert.False(t, signed)
	signed, err = svc.SetAgreement(ctx, adminCaller(100, "admin-1"), true)
	require.NoError(t, err)
	assert.True(t, signed)
	signed, err = svc.AgreementSigned(ctx)
	require.NoError(t, err)
	assert.True(t, signed)
	assert.Len(t, audit.entries, 1)
}

// A5 负对照：非管理员不能翻协议开关
func TestNonAdminCannotToggleAgreement(t *testing.T) {
	svc, _ := newTierAdminHarness(t)
	ctx := context.Background()
	_, err := svc.SetAgreement(ctx, AdminCaller{TenantID: 100, UserID: "user-1", IsAdmin: false}, true)
	assert.ErrorIs(t, err, ErrForbidden)
}

// A3 全流程：申请 → 去重 → 库主管理员批准 → grant 生效 → 拒绝路径独立
func TestAccessRequestFlow(t *testing.T) {
	svc, audit := newTierAdminHarness(t)
	ctx := context.Background()
	require.NoError(t, svc.db.Create(&types.EnterpriseKBColumns{
		ID: "kb-1", TenantID: 100, CreatorID: "creator-1",
	}).Error)
	requester := AdminCaller{TenantID: 200, UserID: "user-1"}
	req, err := svc.CreateAccessRequest(ctx, requester, "kb-1", "跨部门协作")
	require.NoError(t, err)
	require.NotNil(t, req)
	assert.Equal(t, "pending", req.Status)
	// 重复申请被应用层查重拦截
	_, err = svc.CreateAccessRequest(ctx, requester, "kb-1", "再来一次")
	assert.ErrorIs(t, err, ErrRequestAlreadyExists)
	// 申请人所在租户的管理员无权批（不是库主租户）
	_, err = svc.Approve(ctx, adminCaller(200, "admin-200"), req.ID, "", nil)
	assert.ErrorIs(t, err, ErrForbidden)
	// 库主租户管理员批准
	approved, err := svc.Approve(ctx, adminCaller(100, "admin-100"), req.ID, "同意", nil)
	require.NoError(t, err)
	assert.Equal(t, string(types.KBAccessRequestApproved), approved.Status)
	grant, err := svc.HasApprovedGrant(ctx, "user-1", "kb-1")
	require.NoError(t, err)
	assert.True(t, grant)
	// 拒绝路径独立可走
	req2, err := svc.CreateAccessRequest(ctx, AdminCaller{TenantID: 300, UserID: "user-2"}, "kb-1", "")
	require.NoError(t, err)
	rejected, err := svc.Reject(ctx, adminCaller(100, "admin-100"), req2.ID, "范围不符")
	require.NoError(t, err)
	assert.Equal(t, string(types.KBAccessRequestRejected), rejected.Status)
	grant2, err := svc.HasApprovedGrant(ctx, "user-2", "kb-1")
	require.NoError(t, err)
	assert.False(t, grant2)
	// 审计：申请批准/拒绝两条落账（层级更新与开关的审计在各自用例验证）
	actions := map[string]int{}
	for _, e := range audit.entries {
		actions[string(e.Action)]++
	}
	assert.Equal(t, 1, actions["kb_access_request_approved"])
	assert.Equal(t, 1, actions["kb_access_request_rejected"])
}

// 待审队列按库主租户隔离
func TestListPendingForOwnerTenant(t *testing.T) {
	svc, _ := newTierAdminHarness(t)
	ctx := context.Background()
	require.NoError(t, svc.db.Create(&types.EnterpriseKBColumns{
		ID: "kb-1", TenantID: 100, CreatorID: "creator-1",
	}).Error)
	_, err := svc.CreateAccessRequest(ctx, AdminCaller{TenantID: 200, UserID: "user-1"}, "kb-1", "")
	require.NoError(t, err)
	rows, err := svc.ListPendingForOwnerTenant(ctx, adminCaller(100, "admin-100"))
	require.NoError(t, err)
	assert.Len(t, rows, 1)
	// 其他租户管理员看到的是自己租户的队列（空）——天然隔离
	foreign, err := svc.ListPendingForOwnerTenant(ctx, adminCaller(200, "admin-200"))
	require.NoError(t, err)
	assert.Empty(t, foreign)
}

// 时钟注入存在（完工验收可复现时间）
func TestClockInjection(t *testing.T) {
	svc, _ := newTierAdminHarness(t)
	fixed := time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC)
	svc.WithClock(func() time.Time { return fixed })
	assert.NotNil(t, svc.now)
}
