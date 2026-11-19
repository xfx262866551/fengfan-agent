package repository

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newFeedbackRepo(t *testing.T) *messageFeedbackRepository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.MessageFeedback{}))
	return &messageFeedbackRepository{db: db}
}

// 任务27：点踩能成为黄金集候选，且只在**本租户**范围内被消费。
func TestFeedbackListAndMarkScopedByTenant(t *testing.T) {
	r := newFeedbackRepo(t)
	ctx := context.Background()

	mine := &types.MessageFeedback{
		TenantID: 100, UserID: "u1", Question: "报销流程是什么", Rating: types.FeedbackRatingDown,
	}
	theirs := &types.MessageFeedback{
		TenantID: 200, UserID: "u2", Question: "别家的问题", Rating: types.FeedbackRatingDown,
	}
	require.NoError(t, r.Create(ctx, mine))
	require.NoError(t, r.Create(ctx, theirs))

	rows, err := r.ListDisliked(ctx, 100, 10)
	require.NoError(t, err)
	require.Len(t, rows, 1, "只能看到本租户的候选")
	assert.Equal(t, "报销流程是什么", rows[0].Question)

	// 用「本租户的 id + 别家的 id」一起标记：别家的必须不被改动。
	require.NoError(t, r.MarkUsedInGolden(ctx, 100, []string{mine.ID, theirs.ID}))

	var mineRow types.MessageFeedback
	require.NoError(t, r.db.Where("id = ?", mine.ID).First(&mineRow).Error)
	assert.True(t, mineRow.UsedInGolden, "本租户候选应被标记")

	var theirsRow types.MessageFeedback
	require.NoError(t, r.db.Where("id = ?", theirs.ID).First(&theirsRow).Error)
	assert.False(t, theirsRow.UsedInGolden, "跨租户 id 不得被标记")

	// 缺失 tenant 时不做任何写入（fail-closed）
	require.NoError(t, r.MarkUsedInGolden(ctx, 0, []string{theirs.ID}))
	var theirsRow2 types.MessageFeedback
	require.NoError(t, r.db.Where("id = ?", theirs.ID).First(&theirsRow2).Error)
	assert.False(t, theirsRow2.UsedInGolden)
}

// 点赞与空问题不进候选；已导出的不再重复返回。
func TestFeedbackCandidatesFilters(t *testing.T) {
	r := newFeedbackRepo(t)
	ctx := context.Background()
	require.NoError(t, r.Create(ctx, &types.MessageFeedback{
		TenantID: 100, UserID: "u", Question: "有用", Rating: types.FeedbackRatingUp,
	}))
	require.NoError(t, r.Create(ctx, &types.MessageFeedback{
		TenantID: 100, UserID: "u", Question: "", Rating: types.FeedbackRatingDown,
	}))
	exported := &types.MessageFeedback{
		TenantID: 100, UserID: "u", Question: "已导出", Rating: types.FeedbackRatingDown,
	}
	require.NoError(t, r.Create(ctx, exported))
	require.NoError(t, r.MarkUsedInGolden(ctx, 100, []string{exported.ID}))

	rows, err := r.ListDisliked(ctx, 100, 10)
	require.NoError(t, err)
	assert.Empty(t, rows, "点赞/空问题/已导出都不应出现")
}

// Create 必须生成 id（空字符串主键会撞唯一约束）。
func TestFeedbackCreateGeneratesID(t *testing.T) {
	r := newFeedbackRepo(t)
	fb := &types.MessageFeedback{TenantID: 1, UserID: "u", Question: "q", Rating: types.FeedbackRatingDown}
	require.NoError(t, r.Create(context.Background(), fb))
	assert.NotEmpty(t, fb.ID)
}
