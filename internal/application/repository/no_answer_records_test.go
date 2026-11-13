package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newNoAnswerRepo(t *testing.T) interfaces.NoAnswerRecordRepository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.NoAnswerRecord{}))
	return NewNoAnswerRecordRepository(db)
}

// 正例：登记 → 按租户/时间窗查询
func TestNoAnswerCreateAndList(t *testing.T) {
	r := newNoAnswerRepo(t)
	now := time.Now()
	require.NoError(t, r.Create(context.Background(), &types.NoAnswerRecord{
		TenantID: 100, UserID: "user-1", Question: "公司的报销标准是什么",
		Reason: types.NoAnswerReasonNoResults, CreatedAt: now,
	}))
	rows, err := r.ListByTenant(context.Background(), 100, now.Add(-time.Hour), 50)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "公司的报销标准是什么", rows[0].Question)
	assert.Equal(t, types.NoAnswerReasonNoResults, rows[0].Reason)
}

// 按原因聚合（知识缺口报告的数据源）
func TestNoAnswerCountByReason(t *testing.T) {
	r := newNoAnswerRepo(t)
	now := time.Now()
	for i, reason := range []string{types.NoAnswerReasonNoResults, types.NoAnswerReasonNoResults, types.NoAnswerReasonGated} {
		require.NoError(t, r.Create(context.Background(), &types.NoAnswerRecord{
			TenantID: 100, UserID: "user-1", Question: "问题" + string(rune('A'+i)),
			Reason: reason, CreatedAt: now,
		}))
	}
	counts, err := r.CountByReason(context.Background(), 100, now.Add(-time.Hour))
	require.NoError(t, err)
	assert.Equal(t, int64(2), counts[types.NoAnswerReasonNoResults])
	assert.Equal(t, int64(1), counts[types.NoAnswerReasonGated])
}

// 负例：缺必填字段
func TestNoAnswerCreateValidation(t *testing.T) {
	r := newNoAnswerRepo(t)
	require.Error(t, r.Create(context.Background(), &types.NoAnswerRecord{TenantID: 100}))
	require.Error(t, r.Create(context.Background(), nil))
}

// 隔离：租户之间不互见
func TestNoAnswerTenantIsolation(t *testing.T) {
	r := newNoAnswerRepo(t)
	now := time.Now()
	require.NoError(t, r.Create(context.Background(), &types.NoAnswerRecord{
		TenantID: 100, UserID: "u", Question: "q", Reason: types.NoAnswerReasonNoResults, CreatedAt: now,
	}))
	rows, err := r.ListByTenant(context.Background(), 200, now.Add(-time.Hour), 50)
	require.NoError(t, err)
	assert.Empty(t, rows)
}
