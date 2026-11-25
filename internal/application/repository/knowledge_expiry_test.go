package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newExpiryRepo(t *testing.T) *knowledgeExpiryRepository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Knowledge{}))
	return &knowledgeExpiryRepository{db: db}
}

// 任务156 ⑦：扫描只挑出「已过期」与「提醒窗口内到期」的文档。
func TestExpiryRepoListsDueDocuments(t *testing.T) {
	r := newExpiryRepo(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)

	past := now.Add(-24 * time.Hour)
	soon := now.Add(3 * 24 * time.Hour)
	far := now.Add(60 * 24 * time.Hour)

	require.NoError(t, r.db.Create(&types.Knowledge{
		ID: "past", TenantID: 1, KnowledgeBaseID: "kb", Type: "file", Title: "past",
		ExpiresAt: &past,
	}).Error)
	require.NoError(t, r.db.Create(&types.Knowledge{
		ID: "soon", TenantID: 1, KnowledgeBaseID: "kb", Type: "file", Title: "soon",
		ExpiresAt: &soon,
	}).Error)
	require.NoError(t, r.db.Create(&types.Knowledge{
		ID: "far", TenantID: 1, KnowledgeBaseID: "kb", Type: "file", Title: "far",
		ExpiresAt: &far,
	}).Error)
	require.NoError(t, r.db.Create(&types.Knowledge{
		ID: "never", TenantID: 1, KnowledgeBaseID: "kb", Type: "file", Title: "never",
	}).Error)

	rows, err := r.ListDueExpiry(ctx, nil, now, types.KnowledgeExpiryWarningWindow, true, 100)
	require.NoError(t, err)
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	assert.ElementsMatch(t, []string{"past", "soon"}, ids, "只应包含已过期与 7 天内到期")
}

// 防坑 #10（回归）：已经提醒过的文档，下一轮不得重复提醒。
//
// 曾经的谓词 expiry_notified_at < expires_at 对**未过期**文档永远为真
// （通知时间必然早于到期时间），导致「7 天内到期」那类每轮重发。
func TestExpiryRepoDoesNotRepeatNotifiedRows(t *testing.T) {
	r := newExpiryRepo(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	soon := now.Add(3 * 24 * time.Hour)
	notifiedAt := now

	require.NoError(t, r.db.Create(&types.Knowledge{
		ID: "notified-soon", TenantID: 1, KnowledgeBaseID: "kb", Type: "file", Title: "t",
		ExpiresAt: &soon, ExpiryNotifiedAt: &notifiedAt,
	}).Error)

	rows, err := r.ListDueExpiry(ctx, nil, now, types.KnowledgeExpiryWarningWindow, false, 100)
	require.NoError(t, err)
	assert.Empty(t, rows, "未过期且已提醒过的文档不得重复进入扫描结果")

	// includeReminded=true 时仍能看到它（人工巡检用）。
	all, err := r.ListDueExpiry(ctx, nil, now, types.KnowledgeExpiryWarningWindow, true, 100)
	require.NoError(t, err)
	assert.Len(t, all, 1)
}

// 续期后重新提醒：写入路径清空标记后，同一文档应再次进入扫描结果。
func TestExpiryRepoRearmsAfterDeadlineChange(t *testing.T) {
	r := newExpiryRepo(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	soon := now.Add(2 * 24 * time.Hour)

	doc := &types.Knowledge{
		ID: "renewed", TenantID: 1, KnowledgeBaseID: "kb", Type: "file", Title: "t",
		ExpiresAt: &soon,
	}
	require.NoError(t, r.db.Create(doc).Error)
	require.NoError(t, r.MarkExpiryNotified(ctx, "renewed", now))

	rows, err := r.ListDueExpiry(ctx, nil, now, types.KnowledgeExpiryWarningWindow, false, 100)
	require.NoError(t, err)
	assert.Empty(t, rows, "已提醒过")

	// 模拟 UpdateKnowledge 改了 expires_at：服务层会清空 expiry_notified_at。
	later := now.Add(5 * 24 * time.Hour)
	require.NoError(t, r.db.Model(&types.Knowledge{}).Where("id = ?", "renewed").
		Updates(map[string]interface{}{"expires_at": later, "expiry_notified_at": nil}).Error)

	rows, err = r.ListDueExpiry(ctx, nil, now, types.KnowledgeExpiryWarningWindow, false, 100)
	require.NoError(t, err)
	assert.Len(t, rows, 1, "续期后应重新进入提醒范围")
}

// 任务156 审计 P1-3：按 tenantIDs 过滤，禁止跨公司串台。
func TestExpiryRepoFiltersByTenantIDs(t *testing.T) {
	r := newExpiryRepo(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	expired := now.Add(-12 * time.Hour)

	require.NoError(t, r.db.Create(&types.Knowledge{
		ID: "doc-a1", TenantID: 1, KnowledgeBaseID: "kb-a", Type: "file", Title: "A1", ExpiresAt: &expired,
	}).Error)
	require.NoError(t, r.db.Create(&types.Knowledge{
		ID: "doc-a2", TenantID: 11, KnowledgeBaseID: "kb-a2", Type: "file", Title: "A2", ExpiresAt: &expired,
	}).Error)
	require.NoError(t, r.db.Create(&types.Knowledge{
		ID: "doc-b1", TenantID: 2, KnowledgeBaseID: "kb-b", Type: "file", Title: "B1", ExpiresAt: &expired,
	}).Error)

	rows, err := r.ListDueExpiry(ctx, []uint64{1, 11}, now, types.KnowledgeExpiryWarningWindow, false, 100)
	require.NoError(t, err)
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	assert.ElementsMatch(t, []string{"doc-a1", "doc-a2"}, ids)
}

// 任务156 审计 P2-3：临期提醒之后真正过期时，允许再发一次「已过期」升级提醒，随后不再刷屏。
func TestExpiryRepoEscalatesUpcomingToExpiredOnce(t *testing.T) {
	r := newExpiryRepo(t)
	ctx := context.Background()
	base := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	deadline := base.Add(2 * 24 * time.Hour)

	require.NoError(t, r.db.Create(&types.Knowledge{
		ID: "doc-esc", TenantID: 1, KnowledgeBaseID: "kb", Type: "file", Title: "升级测试", ExpiresAt: &deadline,
	}).Error)

	// 1. 临期提醒后、尚未过期前，不重复提醒
	require.NoError(t, r.MarkExpiryNotified(ctx, "doc-esc", base))
	rows, err := r.ListDueExpiry(ctx, nil, base.Add(24*time.Hour), types.KnowledgeExpiryWarningWindow, false, 100)
	require.NoError(t, err)
	assert.Empty(t, rows, "临期阶段不得重复提醒")

	// 2. 跨过到期时间，允许补发一次「已过期」升级提醒
	afterExpiry := base.Add(3 * 24 * time.Hour)
	rows, err = r.ListDueExpiry(ctx, nil, afterExpiry, types.KnowledgeExpiryWarningWindow, false, 100)
	require.NoError(t, err)
	require.Len(t, rows, 1, "已过期且上次通知早于到期时间时应触发一次升级提醒")
	assert.Equal(t, "doc-esc", rows[0].ID)

	// 3. 写回过期阶段标记后，下一轮不再重复提醒
	require.NoError(t, r.MarkExpiryNotified(ctx, "doc-esc", afterExpiry))
	rows, err = r.ListDueExpiry(ctx, nil, base.Add(4*24*time.Hour), types.KnowledgeExpiryWarningWindow, false, 100)
	require.NoError(t, err)
	assert.Empty(t, rows, "已过期提醒完成后不得继续刷屏")
}
