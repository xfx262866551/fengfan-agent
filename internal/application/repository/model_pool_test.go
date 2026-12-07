package repository

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// 任务148/A74②（设计 §4.2 风险 R5）：Embedding 池必须「同款同维」。
//
// 为什么这是硬拦而不是提示：向量维度或型号不一致时，写入向量与查询向量不在
// 同一空间，召回率归零且不报错——表现为「检索不到东西」，是最难排查的故障。

func poolTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.Model{}, &types.ModelPool{}, &types.ModelPoolMember{},
	))
	return db
}

func seedModel(t *testing.T, db *gorm.DB, tenantID uint64, id, name, upstream string,
	modelType types.ModelType, dim int,
) *types.Model {
	t.Helper()
	m := &types.Model{
		ID: id, TenantID: tenantID, Name: name, Type: modelType,
		Source: types.ModelSourceRemote,
		Parameters: types.ModelParameters{
			Provider:      "openai",
			UpstreamModel: upstream,
			EmbeddingParameters: types.EmbeddingParameters{
				Dimension: dim,
			},
		},
	}
	require.NoError(t, db.Create(m).Error)
	return m
}

func seedPool(t *testing.T, db *gorm.DB, tenantID uint64, id string, modelType types.ModelType) *types.ModelPool {
	t.Helper()
	p := &types.ModelPool{
		ID: id, TenantID: tenantID, Name: "池-" + id, ModelType: modelType,
		Strategy:         types.ModelPoolStrategyPriorityWeighted,
		FailureThreshold: 2, CooldownSeconds: 60, Enabled: true,
	}
	require.NoError(t, db.Create(p).Error)
	return p
}

func TestEmbeddingPoolRejectsDifferentUpstreamModel(t *testing.T) {
	db := poolTestDB(t)
	repo := NewModelPoolRepository(db)
	ctx := context.Background()

	p := seedPool(t, db, 1, "pool-emb", types.ModelTypeEmbedding)
	seedModel(t, db, 1, "bge-1", "bge-m3-Key1", "BAAI/bge-m3", types.ModelTypeEmbedding, 1024)
	other := seedModel(t, db, 1, "gte-1", "gte-large", "Alibaba-NLP/gte-large", types.ModelTypeEmbedding, 1024)

	require.NoError(t, repo.AddMember(ctx, p, &types.ModelPoolMember{
		ID: "mem-1", PoolID: p.ID, ModelID: "bge-1", Priority: 10, Weight: 1, Enabled: true,
	}))

	err := repo.AddMember(ctx, p, &types.ModelPoolMember{
		ID: "mem-2", PoolID: p.ID, ModelID: other.ID, Priority: 10, Weight: 1, Enabled: true,
	})
	require.ErrorIs(t, err, ErrModelPoolEmbeddingModelMismatch,
		"不同型号的 Embedding 不得入同一池")
}

func TestEmbeddingPoolRejectsDifferentDimension(t *testing.T) {
	db := poolTestDB(t)
	repo := NewModelPoolRepository(db)
	ctx := context.Background()

	p := seedPool(t, db, 1, "pool-dim", types.ModelTypeEmbedding)
	seedModel(t, db, 1, "bge-1024", "bge-m3-A", "BAAI/bge-m3", types.ModelTypeEmbedding, 1024)
	seedModel(t, db, 1, "bge-768", "bge-m3-B", "BAAI/bge-m3", types.ModelTypeEmbedding, 768)

	require.NoError(t, repo.AddMember(ctx, p, &types.ModelPoolMember{
		ID: "mem-1", PoolID: p.ID, ModelID: "bge-1024", Priority: 10, Weight: 1, Enabled: true,
	}))

	err := repo.AddMember(ctx, p, &types.ModelPoolMember{
		ID: "mem-2", PoolID: p.ID, ModelID: "bge-768", Priority: 10, Weight: 1, Enabled: true,
	})
	require.ErrorIs(t, err, ErrModelPoolEmbeddingDimensionMismatch,
		"同型号不同维度也不得混池")
}

// 同款同维的多把 Key 必须能入池——这正是「多 Key 并行扩并发」的用法。
func TestEmbeddingPoolAcceptsSameModelSameDimension(t *testing.T) {
	db := poolTestDB(t)
	repo := NewModelPoolRepository(db)
	ctx := context.Background()

	p := seedPool(t, db, 1, "pool-ok", types.ModelTypeEmbedding)
	seedModel(t, db, 1, "key-1", "bge-m3-硅基-Key1", "BAAI/bge-m3", types.ModelTypeEmbedding, 1024)
	seedModel(t, db, 1, "key-2", "bge-m3-硅基-Key2", "BAAI/bge-m3", types.ModelTypeEmbedding, 1024)

	require.NoError(t, repo.AddMember(ctx, p, &types.ModelPoolMember{
		ID: "mem-1", PoolID: p.ID, ModelID: "key-1", Priority: 10, Weight: 1, Enabled: true,
	}))
	require.NoError(t, repo.AddMember(ctx, p, &types.ModelPoolMember{
		ID: "mem-2", PoolID: p.ID, ModelID: "key-2", Priority: 10, Weight: 1, Enabled: true,
	}),
		"同款同维的两把 Key 必须能共存，用于分摊并发")

	members, err := repo.Members(ctx, p.ID)
	require.NoError(t, err)
	require.Len(t, members, 2)
}

// 同上游模型、不同渠道名的 Chat 渠道可以任意并存（不受 Embedding 限制）。
func TestChatPoolAcceptsSameUpstreamDifferentChannels(t *testing.T) {
	db := poolTestDB(t)
	repo := NewModelPoolRepository(db)
	ctx := context.Background()

	p := seedPool(t, db, 1, "pool-chat", types.ModelTypeKnowledgeQA)
	seedModel(t, db, 1, "c1", "deepseek-chat-火山", "deepseek-chat", types.ModelTypeKnowledgeQA, 0)
	seedModel(t, db, 1, "c2", "deepseek-chat-百炼", "deepseek-chat", types.ModelTypeKnowledgeQA, 0)
	seedModel(t, db, 1, "c3", "glm-4-备用", "glm-4", types.ModelTypeKnowledgeQA, 0)

	for _, id := range []string{"c1", "c2", "c3"} {
		require.NoError(t, repo.AddMember(ctx, p, &types.ModelPoolMember{
			ID: "mem-" + id, PoolID: p.ID, ModelID: id, Priority: 10, Weight: 1, Enabled: true,
		}))
	}
	members, err := repo.Members(ctx, p.ID)
	require.NoError(t, err)
	require.Len(t, members, 3)
}

// 类型不一致的成员必须被拒（跨类型混池会让选路拿到错误接口）。
func TestPoolRejectsMemberOfAnotherType(t *testing.T) {
	db := poolTestDB(t)
	repo := NewModelPoolRepository(db)
	ctx := context.Background()

	p := seedPool(t, db, 1, "pool-qa", types.ModelTypeKnowledgeQA)
	seedModel(t, db, 1, "emb", "bge-m3", "BAAI/bge-m3", types.ModelTypeEmbedding, 1024)

	err := repo.AddMember(ctx, p, &types.ModelPoolMember{
		ID: "mem-x", PoolID: p.ID, ModelID: "emb", Priority: 10, Weight: 1, Enabled: true,
	})
	require.ErrorIs(t, err, ErrModelPoolTypeMismatch)
}

func TestPoolRejectsMissingModel(t *testing.T) {
	db := poolTestDB(t)
	repo := NewModelPoolRepository(db)
	ctx := context.Background()
	p := seedPool(t, db, 1, "pool-missing", types.ModelTypeKnowledgeQA)

	err := repo.AddMember(ctx, p, &types.ModelPoolMember{
		ID: "mem-x", PoolID: p.ID, ModelID: "no-such-model", Priority: 10, Weight: 1, Enabled: true,
	})
	require.ErrorIs(t, err, ErrModelPoolMemberNotFound)
}

func TestGetDefaultPoolIgnoresDisabledAndDeleted(t *testing.T) {
	db := poolTestDB(t)
	repo := NewModelPoolRepository(db)
	ctx := context.Background()

	// 非默认池
	seedPool(t, db, 1, "pool-a", types.ModelTypeKnowledgeQA)
	// 默认池（启用）
	def := seedPool(t, db, 1, "pool-b", types.ModelTypeKnowledgeQA)
	def.IsDefault = true
	require.NoError(t, db.Save(def).Error)
	// 另一个默认池但已停用——不得被选中
	off := seedPool(t, db, 1, "pool-c", types.ModelTypeKnowledgeQA)
	off.IsDefault = true
	off.Enabled = false
	require.NoError(t, db.Save(off).Error)

	got, err := repo.GetDefault(ctx, 1, types.ModelTypeKnowledgeQA)
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, "pool-b", got.ID)

	// 跨租户不可见
	other, err := repo.GetDefault(ctx, 2, types.ModelTypeKnowledgeQA)
	require.NoError(t, err)
	require.Nil(t, other)
}

func TestPoolDeleteSoftDeletesMembers(t *testing.T) {
	db := poolTestDB(t)
	repo := NewModelPoolRepository(db)
	ctx := context.Background()

	p := seedPool(t, db, 1, "pool-del", types.ModelTypeKnowledgeQA)
	seedModel(t, db, 1, "m1", "ds-1", "deepseek-chat", types.ModelTypeKnowledgeQA, 0)
	require.NoError(t, repo.AddMember(ctx, p, &types.ModelPoolMember{
		ID: "mem-1", PoolID: p.ID, ModelID: "m1", Priority: 10, Weight: 1, Enabled: true,
	}))

	require.NoError(t, repo.Delete(ctx, 1, p.ID))

	_, err := repo.Get(ctx, 1, p.ID)
	require.Error(t, err, "删除后不可读")

	members, err := repo.Members(ctx, p.ID)
	require.NoError(t, err)
	require.Empty(t, members, "成员必须连带软删，避免孤儿成员继续被选路")
}

func TestPoolMembersOrderedByPriorityThenWeight(t *testing.T) {
	db := poolTestDB(t)
	repo := NewModelPoolRepository(db)
	ctx := context.Background()

	p := seedPool(t, db, 1, "pool-order", types.ModelTypeKnowledgeQA)
	for i, spec := range []struct {
		id       string
		priority int
		weight   int
	}{
		{"backup", 1, 1},
		{"primary-light", 10, 1},
		{"primary-heavy", 10, 5},
	} {
		seedModel(t, db, 1, spec.id, spec.id, "deepseek-chat", types.ModelTypeKnowledgeQA, 0)
		require.NoError(t, repo.AddMember(ctx, p, &types.ModelPoolMember{
			ID: "mem-" + spec.id, PoolID: p.ID, ModelID: spec.id,
			Priority: spec.priority, Weight: spec.weight, Enabled: true,
		}))
		_ = i
	}

	members, err := repo.Members(ctx, p.ID)
	require.NoError(t, err)
	require.Len(t, members, 3)
	require.Equal(t, "primary-heavy", members[0].ModelID, "priority 降序、同组 weight 降序")
	require.Equal(t, "primary-light", members[1].ModelID)
	require.Equal(t, "backup", members[2].ModelID)
}

func TestPoolSingleDefaultAtomicityAndUpdateMember(t *testing.T) {
	db := poolTestDB(t)
	repo := NewModelPoolRepository(db)
	ctx := context.Background()

	p1 := &types.ModelPool{
		TenantID: 1, Name: "pool-1", ModelType: types.ModelTypeKnowledgeQA,
		IsDefault: true, Strategy: types.ModelPoolStrategyPriorityWeighted,
		FailureThreshold: 2, CooldownSeconds: 60, Enabled: true,
	}
	require.NoError(t, repo.Create(ctx, p1))
	p2 := &types.ModelPool{
		TenantID: 1, Name: "pool-2", ModelType: types.ModelTypeKnowledgeQA,
		IsDefault: true, Strategy: types.ModelPoolStrategyPriorityWeighted,
		FailureThreshold: 2, CooldownSeconds: 60, Enabled: true,
	}
	require.NoError(t, repo.Create(ctx, p2))

	reloaded1, err := repo.Get(ctx, 1, p1.ID)
	require.NoError(t, err)
	require.False(t, reloaded1.IsDefault, "setting new default on Create must clear prior default")

	reloaded1.IsDefault = true
	require.NoError(t, repo.Update(ctx, reloaded1))
	reloaded2, err := repo.Get(ctx, 1, p2.ID)
	require.NoError(t, err)
	require.False(t, reloaded2.IsDefault, "setting default on Update must clear prior default")

	seedModel(t, db, 1, "m1", "ds-1", "deepseek-chat", types.ModelTypeKnowledgeQA, 0)
	mem := &types.ModelPoolMember{
		ID: "mem-1", PoolID: p1.ID, ModelID: "m1", Priority: 10, Weight: 1, Enabled: true,
	}
	require.NoError(t, repo.AddMember(ctx, p1, mem))

	mem.Priority = 20
	mem.Weight = 5
	mem.Enabled = false
	require.NoError(t, repo.UpdateMember(ctx, p1.ID, mem))

	gotMem, err := repo.GetMember(ctx, p1.ID, mem.ID)
	require.NoError(t, err)
	require.Equal(t, 20, gotMem.Priority)
	require.Equal(t, 5, gotMem.Weight)
	require.False(t, gotMem.Enabled)

	err = repo.UpdateMember(ctx, p1.ID, &types.ModelPoolMember{ID: "missing-mem"})
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
}

func TestPoolDeleteRejectsCrossTenantAndPreservesSoftDelete(t *testing.T) {
	db := poolTestDB(t)
	repo := NewModelPoolRepository(db)
	ctx := context.Background()

	poolA := seedPool(t, db, 1, "pool-tenant-a", types.ModelTypeKnowledgeQA)
	seedModel(t, db, 1, "m-a1", "ds-a1", "deepseek-chat", types.ModelTypeKnowledgeQA, 0)
	seedModel(t, db, 1, "m-a2", "ds-a2", "deepseek-chat", types.ModelTypeKnowledgeQA, 0)
	require.NoError(t, repo.AddMember(ctx, poolA, &types.ModelPoolMember{
		ID: "mem-a1", PoolID: poolA.ID, ModelID: "m-a1", Priority: 10, Weight: 1, Enabled: true,
	}))
	require.NoError(t, repo.AddMember(ctx, poolA, &types.ModelPoolMember{
		ID: "mem-a2", PoolID: poolA.ID, ModelID: "m-a2", Priority: 5, Weight: 1, Enabled: true,
	}))

	// P0-11: Tenant 2 attempting to delete Tenant 1's pool must fail with not-found
	// and leave Tenant 1's pool AND its members completely intact!
	err := repo.Delete(ctx, 2, poolA.ID)
	require.ErrorIs(t, err, ErrModelPoolNotFound,
		"cross-tenant Delete must fail with ErrModelPoolNotFound")
	require.ErrorIs(t, err, gorm.ErrRecordNotFound,
		"cross-tenant Delete must unwrap to gorm.ErrRecordNotFound")

	intactPool, err := repo.Get(ctx, 1, poolA.ID)
	require.NoError(t, err, "tenant 1 pool must remain intact after cross-tenant Delete attempt")
	require.Equal(t, poolA.ID, intactPool.ID)

	intactMembers, err := repo.Members(ctx, poolA.ID)
	require.NoError(t, err)
	require.Len(t, intactMembers, 2, "tenant 1 pool members must NOT be wiped by cross-tenant Delete")

	// Owner tenant deletes pool -> soft-deletes ModelPool (row retained with deleted_at IS NOT NULL).
	require.NoError(t, repo.Delete(ctx, 1, poolA.ID))

	var softDeletedCount int64
	require.NoError(t, db.Raw(
		"SELECT COUNT(*) FROM model_pools WHERE id = ? AND deleted_at IS NOT NULL", poolA.ID,
	).Scan(&softDeletedCount).Error)
	require.Equal(t, int64(1), softDeletedCount,
		"ModelPool.Delete must perform GORM soft-delete rather than physical row deletion")

	// Second delete of an already soft-deleted pool must also return not-found.
	require.ErrorIs(t, repo.Delete(ctx, 1, poolA.ID), gorm.ErrRecordNotFound)
}
