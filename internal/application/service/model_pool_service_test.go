package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func poolTestDBForService(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.ModelPool{}, &types.ModelPoolMember{}))
	return db
}

// 任务148 真机返工：池管理面与发送路径必须看到同一份冷却状态。
//
// 真机实测抓到过两个缺陷，本文件把它们钉住：
//  1. `NewModelPoolHandler` 与 `NewModelService` 各自 `NewMemoryHealth()`，
//     切备已经发生（桩计数 +1），但 `/health` 仍显示全绿、fails=0；
//  2. 默认池配好后请求仍走单模型——因为 `selectChatModelID` 总会返回一个
//     具体模型 ID，空 ref 分支永远进不去。

// TestChatResolverUsesInjectedHealthStore 验证注入的 health 就是实际使用的实例。
func TestChatResolverUsesInjectedHealthStore(t *testing.T) {
	shared := pool.NewMemoryHealth()
	resolver := newChatPoolResolver(nil, nil, nil, nil, shared, nil)

	require.Same(t, shared, resolver.healthStore(),
		"resolver 必须直接持有注入的 health，而不是自己新建一个")

	// 通过 resolver 记录失败，外部持有的实例必须能看到——这正是
	// 「管理面板和发送路径共享状态」的最小证明。
	resolver.healthStore().RecordFailure(
		context.Background(), "member-1", pool.OutcomeRateLimited, "429", 1, 60_000_000_000)
	snap := shared.Snapshot(context.Background(), []string{"member-1"})
	assert.True(t, snap["member-1"].Cooling, "共享实例必须看到 resolver 写入的冷却")
	assert.Equal(t, 1, snap["member-1"].ConsecutiveFailures)
}

func TestChatResolverFallsBackWhenHealthIsNil(t *testing.T) {
	resolver := newChatPoolResolver(nil, nil, nil, nil, nil, nil)
	require.NotNil(t, resolver.healthStore(),
		"未注入时必须自建一个，不能 panic")
}

// TestPreferDefaultPoolDefaultsToOn 验证「默认池默认生效」。
//
// 为什么默认必须是 true：`selectChatModelID` 先按 KB/系统默认挑出一个具体
// 模型 ID，如果单模型引用一律优先于池，默认池就永远走不到（配了不生效）。
func TestPreferDefaultPoolDefaultsToOn(t *testing.T) {
	ctx := context.Background()
	assert.True(t, preferDefaultPool(ctx), "默认必须让默认池接管")

	pinned := types.WithDirectModelPinning(ctx)
	assert.False(t, preferDefaultPool(pinned),
		"排障时钉住单渠道必须能绕过池")
}

// TestPoolForResolvesPoolRefAndDefault 覆盖三条解析分支。
func TestPoolForResolvesPoolRefAndDefault(t *testing.T) {
	db := poolTestDBForService(t)
	repo := repository.NewModelPoolRepository(db)
	resolver := newChatPoolResolver(repo, nil, nil, nil, pool.NewMemoryHealth(), nil)
	ctx := context.Background()

	// 建一个默认池
	def := &types.ModelPool{
		TenantID: 1, Name: "默认对话池", ModelType: types.ModelTypeKnowledgeQA,
		IsDefault: true, Strategy: types.ModelPoolStrategyPriorityWeighted,
		FailureThreshold: 2, CooldownSeconds: 60, Enabled: true,
	}
	require.NoError(t, repo.Create(ctx, def))

	t.Run("行级引用 pool:<id> 精确命中", func(t *testing.T) {
		p, err := resolver.poolFor(ctx, 1, types.PoolRefPrefix+def.ID)
		require.NoError(t, err)
		require.NotNil(t, p)
		assert.Equal(t, def.ID, p.ID)
	})

	t.Run("单模型引用在默认允许时被默认池接管", func(t *testing.T) {
		p, err := resolver.poolFor(ctx, 1, "some-model-id")
		require.NoError(t, err)
		require.NotNil(t, p, "默认池必须接管单模型引用，否则配了不生效")
		assert.Equal(t, def.ID, p.ID)
	})

	t.Run("显式钉住时退回单模型", func(t *testing.T) {
		p, err := resolver.poolFor(types.WithDirectModelPinning(ctx), 1, "some-model-id")
		require.NoError(t, err)
		assert.Nil(t, p, "钉住模式必须返回 nil，让调用方走原单模型路径")
	})

	t.Run("不存在的池引用报错而不是静默降级", func(t *testing.T) {
		_, err := resolver.poolFor(ctx, 1, types.PoolRefPrefix+"no-such-pool")
		require.ErrorIs(t, err, ErrModelPoolNotFound)
	})

	t.Run("显式指定错类型池引用拒绝绑定", func(t *testing.T) {
		_, err := resolver.poolForType(ctx, 1, types.ModelTypeEmbedding, types.PoolRefPrefix+def.ID)
		require.ErrorIs(t, err, ErrModelPoolNotFound)
	})

	t.Run("非对话默认池各自独立解析不串台", func(t *testing.T) {
		for _, mt := range []types.ModelType{
			types.ModelTypeEmbedding, types.ModelTypeRerank, types.ModelTypeVLLM, types.ModelTypeASR,
		} {
			mp := &types.ModelPool{
				TenantID: 1, Name: "池-" + string(mt), ModelType: mt,
				IsDefault: true, Strategy: types.ModelPoolStrategyPriorityWeighted,
				FailureThreshold: 2, CooldownSeconds: 60, Enabled: true,
			}
			require.NoError(t, repo.Create(ctx, mp))
			resolved, err := resolver.poolForType(ctx, 1, mt, "concrete-id")
			require.NoError(t, err)
			require.NotNil(t, resolved)
			assert.Equal(t, mp.ID, resolved.ID)
		}
	})

	t.Run("Embedding 默认池仅对同家族同维度模型接管", func(t *testing.T) {
		modelRepo := &stubImageModelRepo{byID: map[string]*types.Model{
			"emb-same": {
				ID: "emb-same", Type: types.ModelTypeEmbedding,
				Parameters: types.ModelParameters{
					UpstreamModel:       "bge-m3",
					EmbeddingParameters: types.EmbeddingParameters{Dimension: 1024},
				},
			},
			"emb-diff-dim": {
				ID: "emb-diff-dim", Type: types.ModelTypeEmbedding,
				Parameters: types.ModelParameters{
					UpstreamModel:       "text-embedding-3-small",
					EmbeddingParameters: types.EmbeddingParameters{Dimension: 1536},
				},
			},
		}}
		r := newChatPoolResolver(repo, modelRepo, nil, nil, pool.NewMemoryHealth(), nil)
		poolModels := []*types.Model{{
			ID: "emb-pool-m1", Type: types.ModelTypeEmbedding,
			Parameters: types.ModelParameters{
				UpstreamModel:       "bge-m3",
				EmbeddingParameters: types.EmbeddingParameters{Dimension: 1024},
			},
		}}
		assert.True(t, r.embedderCompatibleWithPool(ctx, 1, 0, "emb-pool-m1", poolModels))
		assert.True(t, r.embedderCompatibleWithPool(ctx, 1, 0, "emb-same", poolModels))
		assert.False(t, r.embedderCompatibleWithPool(ctx, 1, 0, "emb-diff-dim", poolModels))
	})
}
