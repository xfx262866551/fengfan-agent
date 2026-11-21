package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func newUserQuotaHarness(t *testing.T) (UserStorageQuotaService, *gorm.DB, *types.KnowledgeBase) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.EnterpriseKBColumns{}, &types.UserStorageQuota{}, &types.Knowledge{},
	))
	for _, kb := range []*types.EnterpriseKBColumns{
		{ID: "kb-personal", TenantID: 7, CreatorID: "u1", Name: "personal", Hierarchy: "personal", DataLevel: "normal"},
		{ID: "kb-dept", TenantID: 7, CreatorID: "u1", Name: "dept", Hierarchy: "department", DataLevel: "normal"},
	} {
		require.NoError(t, db.Create(kb).Error)
	}
	svc := NewUserStorageQuotaService(db, repository.NewEnterpriseTierMetaRepository(db))
	return svc, db, &types.KnowledgeBase{ID: "kb-personal", TenantID: 7, CreatorID: "u1"}
}

// 任务129/A36：库级 storage_quota 在阶段 2 由 knowledgeService 的
// checkKnowledgeBaseStorageQuota 正向拦截（阶段 1b 时只存不判，本用例
// 是当年那条反向断言的升级版）。这里落在真实 sqlite 上，验证「已用字节
// 从文档表汇总」的口径：超额拒绝、未超额放行、替换先抵扣、软删释放。
func TestKBStorageQuotaIsEnforcedOnUpload(t *testing.T) {
	svc, db, personal := newUserQuotaHarness(t)
	ctx := context.Background()
	knowledgeSvc := &knowledgeService{repo: repository.NewKnowledgeRepository(db)}
	quota := int64(100)
	require.NoError(t, db.Model(&types.EnterpriseKBColumns{}).
		Where("id = ?", "kb-personal").Update("storage_quota", quota).Error)
	require.NoError(t, db.Create(&types.Knowledge{
		ID: "kn-used", TenantID: 7, KnowledgeBaseID: "kb-personal",
		Title: "used", FileSize: 90,
	}).Error)
	personal.StorageQuota = &quota

	require.Error(t, knowledgeSvc.checkKnowledgeBaseStorageQuota(ctx, personal, 20, 0),
		"used 90 + incoming 20 > quota 100 must be rejected")
	require.NoError(t, knowledgeSvc.checkKnowledgeBaseStorageQuota(ctx, personal, 10, 0),
		"used 90 + incoming 10 == quota 100 still fits")
	require.NoError(t, knowledgeSvc.checkKnowledgeBaseStorageQuota(ctx, personal, 20, 20),
		"replacing a 20-byte document frees its bytes first")

	// 软删掉的文档不再计入已用，库内又有空间。
	require.NoError(t, db.Where("id = ?", "kn-used").Delete(&types.Knowledge{}).Error)
	require.NoError(t, knowledgeSvc.checkKnowledgeBaseStorageQuota(ctx, personal, 100, 0))

	// 库级额度不进个人台账：个人门只看 user_storage_quotas。
	require.NoError(t, svc.CheckUpload(ctx, personal))
}

// A36②：个人额度耗尽只拦个人库；部门库不受影响。
func TestUserQuotaCheckUploadOnlyBlocksPersonal(t *testing.T) {
	svc, _, personal := newUserQuotaHarness(t)
	ctx := context.Background()

	require.NoError(t, svc.CheckUpload(ctx, personal))
	_, updated, err := svc.SetQuota(ctx, "u1", 7, 100)
	require.NoError(t, err)
	require.Equal(t, int64(0), updated.UsedBytes)
	require.NoError(t, svc.AdjustUsedForKB(ctx, personal, 100))
	require.Error(t, svc.CheckUpload(ctx, personal), "used >= quota must reject new uploads")

	dept := &types.KnowledgeBase{ID: "kb-dept", TenantID: 7, CreatorID: "u1"}
	require.NoError(t, svc.CheckUpload(ctx, dept), "department KB must not consume the personal quota")
}

// A36③④：降额只改 quota_bytes；used_bytes 与已有内容都保留，且立即影响新上传。
func TestSetUserQuotaLoweringKeepsUsedAndContent(t *testing.T) {
	svc, db, personal := newUserQuotaHarness(t)
	ctx := context.Background()
	require.NoError(t, db.Create(&types.Knowledge{
		ID: "kn-keep", TenantID: 7, KnowledgeBaseID: "kb-personal", Title: "keep",
	}).Error)
	require.NoError(t, svc.AdjustUsedForKB(ctx, personal, 500))

	before, after, err := svc.SetQuota(ctx, "u1", 7, 100)
	require.NoError(t, err)
	assert.Equal(t, types.DefaultUserStorageQuotaBytes, before)
	assert.Equal(t, int64(100), after.QuotaBytes)
	assert.Equal(t, int64(500), after.UsedBytes, "lowering quota must not rewrite used_bytes")

	var contentCount int64
	require.NoError(t, db.Model(&types.Knowledge{}).Where("id = ?", "kn-keep").Count(&contentCount).Error)
	assert.Equal(t, int64(1), contentCount, "lowering quota must never delete content")
	require.Error(t, svc.CheckUpload(ctx, personal), "over-quota user must be blocked on the next upload")

	// 再调高立即恢复上传能力（已用仍为 500）。
	_, raised, err := svc.SetQuota(ctx, "u1", 7, 1000)
	require.NoError(t, err)
	assert.Equal(t, int64(500), raised.UsedBytes)
	require.NoError(t, svc.CheckUpload(ctx, personal))
}

// A36：后台查不到台账时返回默认 3 GiB，而不是 0。
func TestUserQuotaGetSynthesizesDefault(t *testing.T) {
	svc, _, _ := newUserQuotaHarness(t)

	quota, err := svc.Get(context.Background(), "never-uploaded")
	require.NoError(t, err)
	assert.Equal(t, types.DefaultUserStorageQuotaBytes, quota.QuotaBytes)
	assert.Equal(t, int64(0), quota.UsedBytes)
}

// 删除/替换的负增量夹到 0；后台任务用 kbID 也能记账。
func TestUserQuotaAdjustClampsAndWorksWithoutKBObject(t *testing.T) {
	svc, _, personal := newUserQuotaHarness(t)
	ctx := context.Background()

	require.NoError(t, svc.AdjustUsedForKB(ctx, personal, 300))
	require.NoError(t, svc.AdjustUsedForKB(ctx, personal, -1000))
	quota, err := svc.Get(ctx, "u1")
	require.NoError(t, err)
	assert.Equal(t, int64(0), quota.UsedBytes)

	require.NoError(t, svc.AdjustUsedForKBID(ctx, "kb-personal", 42))
	quota, err = svc.Get(ctx, "u1")
	require.NoError(t, err)
	assert.Equal(t, int64(42), quota.UsedBytes)
}

// quota_bytes=0 必须真的落成 0（不是被 GORM 的 default 标签替换回 3 GiB），
// 用于“冻结某人的上传”。
func TestUserQuotaZeroIsPersistedAndBlocksUploads(t *testing.T) {
	svc, _, personal := newUserQuotaHarness(t)
	ctx := context.Background()

	_, updated, err := svc.SetQuota(ctx, "u1", 7, 0)
	require.NoError(t, err)
	assert.Equal(t, int64(0), updated.QuotaBytes)

	quota, err := svc.Get(ctx, "u1")
	require.NoError(t, err)
	assert.Equal(t, int64(0), quota.QuotaBytes)
	require.Error(t, svc.CheckUpload(ctx, personal))
}

func TestUserQuotaRejectsNegativeAndEmptyUser(t *testing.T) {
	svc, _, _ := newUserQuotaHarness(t)
	ctx := context.Background()

	_, _, err := svc.SetQuota(ctx, "u1", 7, -1)
	require.Error(t, err)
	_, _, err = svc.SetQuota(ctx, "  ", 7, 100)
	require.Error(t, err)
	_, err = svc.Get(ctx, "")
	require.Error(t, err)
}
