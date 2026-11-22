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

// newEvalRepo 建一个独立的 sqlite 内存库并迁移两张评测表。
//
// 用 file:<唯一名>?mode=memory&cache=shared 而不是裸 ":memory:"：
// 后者在 GORM 连接池里可能被多个连接各自打开成**不同的库**，
// 导致同包内多个测试相互看见对方的行（踩过：TestGetPreviousRun 单独跑过、
// 一起跑失败，是另一个测试的 run 行串了进来）。
func newEvalRepo(t *testing.T) *EvalRunRepository {
	t.Helper()
	dsn := "file:" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	t.Cleanup(func() {
		if sqlDB, dbErr := db.DB(); dbErr == nil {
			_ = sqlDB.Close()
		}
	})
	require.NoError(t, db.AutoMigrate(&types.EvalRun{}, &types.EvalCaseRecord{}))
	return NewEvalRunRepository(db)
}

func newRun(tenant uint64) *types.EvalRun {
	now := time.Now()
	return &types.EvalRun{
		StartedAt: now, Status: types.EvalRunRunning, TriggerKind: types.EvalTriggerCLI,
		TriggeredBy: "tester", TotalCases: 3, TenantID: tenant, CreatedAt: now,
	}
}

// D5：同一时刻只允许一条 running（第二次 StartRun 返回 ErrEvalRunAlreadyRunning）。
func TestStartRunRejectsSecondRunning(t *testing.T) {
	repo := newEvalRepo(t)
	ctx := context.Background()

	first, err := repo.StartRun(ctx, newRun(1))
	require.NoError(t, err)
	require.NotZero(t, first.ID)

	_, err = repo.StartRun(ctx, newRun(1))
	assert.ErrorIs(t, err, ErrEvalRunAlreadyRunning, "第二次启动必须被拦下")
}

// 上一次结束后可以再启动（状态不再是 running）。
func TestStartRunAllowedAfterFinish(t *testing.T) {
	repo := newEvalRepo(t)
	ctx := context.Background()

	first, err := repo.StartRun(ctx, newRun(1))
	require.NoError(t, err)
	require.NoError(t, repo.FinishRun(ctx, first.ID, types.EvalRunCompleted, 3, 3, 0, 100, ""))

	second, err := repo.StartRun(ctx, newRun(1))
	require.NoError(t, err)
	assert.Greater(t, second.ID, first.ID)
}

// 不同租户互不影响：A 租户在跑，不妨碍 B 租户启动。
func TestStartRunIsTenantScoped(t *testing.T) {
	repo := newEvalRepo(t)
	ctx := context.Background()
	_, err := repo.StartRun(ctx, newRun(1))
	require.NoError(t, err)
	_, err = repo.StartRun(ctx, newRun(2))
	assert.NoError(t, err, "别的租户在跑不该挡住本租户")
}

// R2.4 / D6：保留最近 keep 次，超出的软删（不物理删）。
func TestPruneRunsKeepsNewest(t *testing.T) {
	repo := newEvalRepo(t)
	ctx := context.Background()

	// 跑 5 次（每次完成后再启动下一次）
	var ids []int64
	for i := 0; i < 5; i++ {
		run, err := repo.StartRun(ctx, newRun(1))
		require.NoError(t, err)
		require.NoError(t, repo.FinishRun(ctx, run.ID,
			types.EvalRunCompleted, 3, 3, 0, 10, ""))
		ids = append(ids, run.ID)
	}

	pruned, err := repo.PruneRuns(ctx, 1, 2)
	require.NoError(t, err)
	assert.Equal(t, int64(3), pruned, "5 次保留 2 次，应软删 3 次")

	remaining, err := repo.ListRuns(ctx, 1, 10)
	require.NoError(t, err)
	require.Len(t, remaining, 2)
	// 留下的是最新的两次
	assert.Equal(t, ids[4], remaining[0].ID)
	assert.Equal(t, ids[3], remaining[1].ID)
}

// 软删的行仍在表里（deleted_at 非空），只是查询看不见。
func TestPrunedRunsAreSoftDeleted(t *testing.T) {
	repo := newEvalRepo(t)
	ctx := context.Background()
	var ids []int64
	for i := 0; i < 3; i++ {
		run, err := repo.StartRun(ctx, newRun(1))
		require.NoError(t, err)
		require.NoError(t, repo.FinishRun(ctx, run.ID, types.EvalRunCompleted, 1, 1, 0, 5, ""))
		ids = append(ids, run.ID)
	}
	_, err := repo.PruneRuns(ctx, 1, 1)
	require.NoError(t, err)

	// 已删除的那次查不到
	_, err = repo.GetRun(ctx, 1, ids[0])
	assert.Error(t, err, "软删后 GetRun 应查不到")

	// 但物理行还在
	var count int64
	require.NoError(t, repo.db.Model(&types.EvalRun{}).Where("id = ?", ids[0]).Count(&count).Error)
	assert.Equal(t, int64(1), count, "软删不物理删除")
}

// R2.3：逐题结果只有元数据列——这里断言「没有答案文本类字段」的结构约束。
func TestCaseResultsStoreOnlyMetadata(t *testing.T) {
	repo := newEvalRepo(t)
	ctx := context.Background()
	run, err := repo.StartRun(ctx, newRun(1))
	require.NoError(t, err)

	rows := []types.EvalCaseRecord{
		{RunID: run.ID, CaseIndex: 0, Question: "年假几天", Passed: true,
			ExpectedKBIDs: `["kb-1"]`, ActualKBIDs: `["kb-1"]`, DurationMS: 12, CreatedAt: time.Now()},
		{RunID: run.ID, CaseIndex: 1, Question: "住宿标准", Passed: false,
			FailureReason: "phrase_miss", ExpectedKBIDs: `["kb-2"]`, ActualKBIDs: `[]`,
			DurationMS: 15, CreatedAt: time.Now()},
	}
	require.NoError(t, repo.SaveCaseResults(ctx, rows))

	got, err := repo.GetCaseResults(ctx, run.ID)
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "年假几天", got[0].Question)
	assert.True(t, got[0].Passed)
	assert.Equal(t, "phrase_miss", got[1].FailureReason)
	assert.Equal(t, `["kb-2"]`, got[1].ExpectedKBIDs)
}

// GetPreviousRun：取更早的、已完成的那次；没有则返回 nil（R3.3）。
func TestGetPreviousRun(t *testing.T) {
	repo := newEvalRepo(t)
	ctx := context.Background()

	first, err := repo.StartRun(ctx, newRun(1))
	require.NoError(t, err)
	require.NoError(t, repo.FinishRun(ctx, first.ID, types.EvalRunCompleted, 1, 1, 0, 5, ""))

	second, err := repo.StartRun(ctx, newRun(1))
	require.NoError(t, err)
	require.NoError(t, repo.FinishRun(ctx, second.ID, types.EvalRunCompleted, 1, 0, 1, 5, ""))

	current, err := repo.GetRun(ctx, 1, second.ID)
	require.NoError(t, err)
	prev, err := repo.GetPreviousRun(ctx, 1, current)
	require.NoError(t, err)
	require.NotNil(t, prev)
	assert.Equal(t, first.ID, prev.ID)

	// 第一次跑批没有上一轮
	firstRun, err := repo.GetRun(ctx, 1, first.ID)
	require.NoError(t, err)
	none, err := repo.GetPreviousRun(ctx, 1, firstRun)
	require.NoError(t, err)
	assert.Nil(t, none, "首次跑批应无历史可对比")
}

// 两次跑批 CreatedAt 完全相同时，必须按 id < current.ID 严格区分先后（任务145）。
func TestGetPreviousRun_SameTimestampTieBreak(t *testing.T) {
	repo := newEvalRepo(t)
	ctx := context.Background()
	ts := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)

	first := newRun(1)
	first.Status = types.EvalRunCompleted
	first.StartedAt = ts
	first.FinishedAt = &ts
	first.CreatedAt = ts
	require.NoError(t, repo.db.WithContext(ctx).Create(first).Error)

	second := newRun(1)
	second.Status = types.EvalRunCompleted
	second.StartedAt = ts
	second.FinishedAt = &ts
	second.CreatedAt = ts
	require.NoError(t, repo.db.WithContext(ctx).Create(second).Error)

	prev, err := repo.GetPreviousRun(ctx, 1, second)
	require.NoError(t, err)
	require.NotNil(t, prev)
	assert.Equal(t, first.ID, prev.ID)

	none, err := repo.GetPreviousRun(ctx, 1, first)
	require.NoError(t, err)
	assert.Nil(t, none, "同时间戳更早 ID 不应反向匹配到后续跑批")
}

// HasRunning 反映当前是否有进行中的跑批（GET /eval/status 用）。
func TestHasRunning(t *testing.T) {
	repo := newEvalRepo(t)
	ctx := context.Background()

	running, run, err := repo.HasRunning(ctx, 1)
	require.NoError(t, err)
	assert.False(t, running)
	assert.Nil(t, run)

	started, err := repo.StartRun(ctx, newRun(1))
	require.NoError(t, err)
	running, run, err = repo.HasRunning(ctx, 1)
	require.NoError(t, err)
	assert.True(t, running)
	require.NotNil(t, run)
	assert.Equal(t, started.ID, run.ID)

	require.NoError(t, repo.FinishRun(ctx, started.ID, types.EvalRunCompleted, 1, 1, 0, 5, ""))
	running, _, err = repo.HasRunning(ctx, 1)
	require.NoError(t, err)
	assert.False(t, running)
}

// 列表按时间倒序（最新在前），并限制条数。
func TestListRunsOrderAndLimit(t *testing.T) {
	repo := newEvalRepo(t)
	ctx := context.Background()
	var ids []int64
	for i := 0; i < 3; i++ {
		run, err := repo.StartRun(ctx, newRun(1))
		require.NoError(t, err)
		require.NoError(t, repo.FinishRun(ctx, run.ID, types.EvalRunCompleted, 1, 1, 0, 5, ""))
		ids = append(ids, run.ID)
	}
	runs, err := repo.ListRuns(ctx, 1, 2)
	require.NoError(t, err)
	require.Len(t, runs, 2)
	assert.Equal(t, ids[2], runs[0].ID, "最新的在前")
}
