package service

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// countingReminderStore 记录被查询的次数：组织架构开启时该次数必须为 0。
type countingReminderStore struct {
	listCalls atomic.Int32
	marked    atomic.Int32
}

func (s *countingReminderStore) ListPendingForReminder(
	context.Context, time.Time, time.Duration, time.Duration,
) ([]*types.KBAccessRequest, error) {
	s.listCalls.Add(1)
	return nil, nil
}

func (s *countingReminderStore) MarkReminder(context.Context, string, string, time.Time) error {
	s.marked.Add(1)
	return nil
}

// noopReminderNotifier 不为本测试发送任何通知。
type noopReminderNotifier struct{}

func (noopReminderNotifier) NotifyKBAccssReminder(
	context.Context, *types.KBAccessRequest, string,
) error {
	return nil
}

// 任务165/A56：组织架构开启后，kb_access_requests 已按 PRD 8-47 停用；
// KBAccssReminderRunner 必须完全跳过旧表扫描（仓储查询次数 0），
// 否则每 30 分钟只是一次 deliver=false 的空转。
//
// 负对照：不注入 checker（等同老部署）时扫描照常发生，行为零变化。
func TestKBAccessReminderSkipsDeprecatedTableWhenOrgStructureEnabled(t *testing.T) {
	orgEnabled := true
	store := &countingReminderStore{}
	runner := NewKBAccssReminderRunner(store, noopReminderNotifier{}).
		WithOrgStructureChecker(func(context.Context) bool { return orgEnabled })

	reminded, escalated := runner.Sweep(context.Background())
	assert.Zero(t, reminded)
	assert.Zero(t, escalated)
	assert.Zero(t, store.listCalls.Load(),
		"组织架构开启时不得查询已废弃的 kb_access_requests 表")
	assert.Zero(t, store.marked.Load())

	// 幂等：再来一轮依旧 0 次查询。
	runner.Sweep(context.Background())
	assert.Zero(t, store.listCalls.Load())

	// 负对照 1：组织架构关闭 → 正常扫描（老部署行为不变）。
	orgEnabled = false
	runner.Sweep(context.Background())
	assert.EqualValues(t, 1, store.listCalls.Load(),
		"组织架构关闭时必须按原行为扫描")

	// 负对照 2：未注入 checker 的 runner 完全兼容原行为。
	legacy := NewKBAccssReminderRunner(store, noopReminderNotifier{})
	legacy.Sweep(context.Background())
	assert.EqualValues(t, 2, store.listCalls.Load(),
		"未注入 checker 时不得改变既有扫描行为")
}

// 任务165/A56/A58：借调/分享授权到期从「用户查『我的授权』才被动翻转」
// 升级为每日主动结算，并向被授权人写一条 kb_grant 站内通知。
//
// 断言三件事：①过期行 active → expired、未过期行保持 active；
// ②通知恰好 1 条；③第二轮幂等（expired=0、通知不增加）。
func TestEnterpriseRetentionSettlesExpiredBorrowGrantsAndNotifiesOnce(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&types.KBBorrowGrant{}, &types.Notification{}))

	expiredAt := time.Now().UTC().Add(-time.Hour)
	futureAt := time.Now().UTC().Add(72 * time.Hour)
	grantee := "user-grantee"
	require.NoError(t, db.Create(&types.KBBorrowGrant{
		ID: "g-expired", KBID: "kb-1", GrantKind: types.KBGrantKindBorrow,
		Status: types.KBGrantStatusActive, AccessLevel: types.KBGrantAccessRead,
		GranteeUserID: &grantee, ExpiresAt: &expiredAt, GrantedBy: "dept-admin",
	}).Error)
	require.NoError(t, db.Create(&types.KBBorrowGrant{
		ID: "g-live", KBID: "kb-2", GrantKind: types.KBGrantKindBorrow,
		Status: types.KBGrantStatusActive, AccessLevel: types.KBGrantAccessRead,
		GranteeUserID: &grantee, ExpiresAt: &futureAt, GrantedBy: "dept-admin",
	}).Error)

	borrow := NewKBBorrowService(db, nil, nil, nil, nil, nil)
	settler, ok := borrow.(interface {
		SettleExpiredGrants(ctx context.Context) (int, error)
	})
	require.True(t, ok, "kbBorrowService 必须提供 SettleExpiredGrants")

	runner := NewEnterpriseRetentionRunner(NewSessionHistoryService(db), nil, nil)
	runner.SetGrantExpirySettler(settler)

	// 第一轮：过期行翻转 + 一条通知。
	runner.runOnce()

	var expiredRow types.KBBorrowGrant
	require.NoError(t, db.First(&expiredRow, "id = ?", "g-expired").Error)
	assert.Equal(t, types.KBGrantStatusExpired, expiredRow.Status, "过期行必须翻为 expired")

	var liveRow types.KBBorrowGrant
	require.NoError(t, db.First(&liveRow, "id = ?", "g-live").Error)
	assert.Equal(t, types.KBGrantStatusActive, liveRow.Status, "未过期行必须保持 active")

	var notices []types.Notification
	require.NoError(t, db.Find(&notices).Error)
	require.Len(t, notices, 1, "过期授权只发一条到期通知")
	assert.Equal(t, "kb_grant", notices[0].Kind)
	assert.Equal(t, grantee, notices[0].UserID)
	assert.Equal(t, "g-expired", notices[0].SourceID)

	// 第二轮：幂等——ExpireDue 已无 active 过期行，不再结算、不再通知。
	settled, err := settler.SettleExpiredGrants(context.Background())
	require.NoError(t, err)
	assert.Zero(t, settled, "第二轮必须没有任何可结算授权")

	runner.runOnce()
	require.NoError(t, db.Find(&notices).Error)
	assert.Len(t, notices, 1, "幂等：第二轮不得重复发通知")
}

// settleFromRunner 确认 runner 在 settler 为 nil 时不 panic（未装配部署路径）。
func TestEnterpriseRetentionWithoutGrantSettlerIsNoop(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	runner := NewEnterpriseRetentionRunner(NewSessionHistoryService(db), nil, nil)
	runner.runOnce() // 不装配 settler：不得 panic
}

// 编译期确认 *kbBorrowService.SettleExpiredGrants 满足包内窄接口。
var _ grantExpirySettler = (*kbBorrowService)(nil)

// 顺带确认接口断言类型与 container 里使用的一致。
var _ = func(b interfaces.KBBorrowService) bool {
	_, ok := b.(interface {
		SettleExpiredGrants(ctx context.Context) (int, error)
	})
	return ok
}

var _ = repository.NewKBAccessGrantRepository
