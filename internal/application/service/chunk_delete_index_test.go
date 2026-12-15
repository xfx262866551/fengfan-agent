package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"
)

type chunkDeleteRegistry struct {
	interfaces.RetrieveEngineRegistry
	engine *chunkDeleteEngine
}

func (r chunkDeleteRegistry) GetRetrieveEngineService(
	types.RetrieverEngineType,
) (interfaces.RetrieveEngineService, error) {
	return r.engine, nil
}

type chunkDeleteEngine struct {
	imageEditEngine
	err          error
	beforeDelete func() error
}

func (e *chunkDeleteEngine) DeleteByChunkIDList(ctx context.Context, ids []string, dim int, kind string) error {
	if e.err != nil {
		return e.err
	}
	if e.beforeDelete != nil {
		if err := e.beforeDelete(); err != nil {
			return err
		}
	}
	if dim != 2 || kind != types.KnowledgeBaseTypeDocument {
		return errors.New("wrong index target")
	}
	return e.imageEditEngine.DeleteByChunkIDList(ctx, ids, dim, kind)
}

func newChunkDeleteFixture(t *testing.T) (*documentWriteFixture, *chunkDeleteEngine) {
	t.Helper()
	f := newDocumentWriteFixture(t)
	for _, kb := range f.kbs.values {
		kb.IndexingStrategy = types.DefaultIndexingStrategy()
		kb.Type = types.KnowledgeBaseTypeDocument
		kb.EmbeddingModelID = "embedding"
	}
	require.NoError(t, f.db.Create(&types.Chunk{
		ID: "second", TenantID: 7, KnowledgeBaseID: "kb", KnowledgeID: "doc", ChunkType: types.ChunkTypeImageOCR,
	}).Error)
	e := &chunkDeleteEngine{}
	e.indexed = map[string]string{"chunk": "a", "second": "b", "other-chunk": "c"}
	f.chunks.retrieveEngine = chunkDeleteRegistry{engine: e}
	f.chunks.modelService = imageEditModels{embedding: &imageEditEmbedding{}}
	f.ctx = context.WithValue(f.ctx, types.TenantInfoContextKey, &types.Tenant{
		ID: 7, RetrieverEngines: types.RetrieverEngines{Engines: []types.RetrieverEngineParams{{
			RetrieverType: types.VectorRetrieverType, RetrieverEngineType: types.SQLiteRetrieverEngineType,
		}}},
	})
	return f, e
}

func requireChunkIndexState(t *testing.T, f *documentWriteFixture, e *chunkDeleteEngine, want ...string) {
	t.Helper()
	var rows []string
	require.NoError(t, f.db.Model(&types.Chunk{}).Pluck("id", &rows).Error)
	require.ElementsMatch(t, want, rows)
	require.Len(t, e.indexed, len(want))
	for _, id := range want {
		require.Contains(t, e.indexed, id)
	}
}

func TestChunkDeleteIndexScope(t *testing.T) {
	t.Run("single", func(t *testing.T) {
		f, e := newChunkDeleteFixture(t)
		require.NoError(t, f.chunks.DeleteChunk(f.ctx, "chunk"))
		requireChunkIndexState(t, f, e, "second", "other-chunk")
	})
	t.Run("batch", func(t *testing.T) {
		f, e := newChunkDeleteFixture(t)
		require.Error(t, f.chunks.DeleteChunks(f.ctx, []string{"chunk", "other-chunk"}))
		require.Empty(t, e.ids)
		require.NoError(t, f.chunks.DeleteChunks(f.ctx, []string{"second", "chunk", "second"}))
		require.ElementsMatch(t, []string{"chunk", "second"}, e.ids)
		requireChunkIndexState(t, f, e, "other-chunk")
	})
	t.Run("document snapshot", func(t *testing.T) {
		f, e := newChunkDeleteFixture(t)
		e.beforeDelete = func() error {
			e.indexed["late"] = "late"
			return f.db.Create(&types.Chunk{ID: "late", TenantID: 7, KnowledgeID: "doc", KnowledgeBaseID: "kb"}).Error
		}
		require.NoError(t, f.chunks.DeleteChunksByKnowledgeID(f.ctx, "doc"))
		requireChunkIndexState(t, f, e, "late", "other-chunk")
	})
	t.Run("document list", func(t *testing.T) {
		f, e := newChunkDeleteFixture(t)
		ctx := (&access.KBAccess{
			KnowledgeBase: f.kbs.values["other"], Caller: types.CallerFromContext(f.ctx),
			EffectiveTenantID: 7, Permission: types.OrgRoleEditor,
		}).Context(f.ctx)
		require.NoError(t, f.chunks.DeleteByKnowledgeList(ctx, []string{"doc", "other-doc", "doc"}))
		require.ElementsMatch(t, []string{"chunk", "second", "other-chunk"}, e.ids)
		requireChunkIndexState(t, f, e)
	})
}

func TestChunkDeleteIndexRetry(t *testing.T) {
	for _, scope := range []string{"single", "batch", "document", "documents"} {
		t.Run(scope, func(t *testing.T) {
			f, e := newChunkDeleteFixture(t)
			remove := func() error {
				switch scope {
				case "single":
					return f.chunks.DeleteChunk(f.ctx, "chunk")
				case "batch":
					return f.chunks.DeleteChunks(f.ctx, []string{"chunk", "second"})
				case "document":
					return f.chunks.DeleteChunksByKnowledgeID(f.ctx, "doc")
				default:
					return f.chunks.DeleteByKnowledgeList(f.ctx, []string{"doc"})
				}
			}
			e.err = errors.New("index unavailable")
			require.ErrorIs(t, remove(), e.err)
			requireChunkIndexState(t, f, e, "chunk", "second", "other-chunk")
			e.err = nil
			require.NoError(t, remove())
			if scope == "single" {
				requireChunkIndexState(t, f, e, "second", "other-chunk")
			} else {
				requireChunkIndexState(t, f, e, "other-chunk")
			}
		})
	}
}

func TestChunkDeleteIndexRetryAfterRowFailure(t *testing.T) {
	f, e := newChunkDeleteFixture(t)
	require.NoError(t, f.db.Exec(`CREATE TRIGGER fail_delete BEFORE UPDATE OF deleted_at ON chunks
		BEGIN SELECT RAISE(ABORT, 'row failure'); END`).Error)
	require.ErrorContains(t, f.chunks.DeleteChunk(f.ctx, "chunk"), "row failure")
	require.NoError(t, f.db.Exec("DROP TRIGGER fail_delete").Error)
	require.NoError(t, f.chunks.DeleteChunk(f.ctx, "chunk"))
	require.Equal(t, []string{"chunk", "chunk"}, e.ids)
	requireChunkIndexState(t, f, e, "second", "other-chunk")
}

type chunkDeleteModels struct {
	interfaces.ModelService
}

func (chunkDeleteModels) GetEmbeddingModel(_ context.Context, id string) (embedding.Embedder, error) {
	if id != "original" {
		return nil, errors.New("unexpected model")
	}
	return &imageEditEmbedding{}, nil
}

func TestChunkDeleteIndexOriginalModel(t *testing.T) {
	f, e := newChunkDeleteFixture(t)
	f.chunks.modelService = chunkDeleteModels{}
	require.ErrorContains(t, f.chunks.DeleteChunk(f.ctx, "chunk"), "unexpected model")
	requireChunkIndexState(t, f, e, "chunk", "second", "other-chunk")
	require.NoError(t, f.db.Model(&types.Knowledge{}).Where("id = ?", "doc").
		Update("embedding_model_id", "original").Error)
	f.kbs.values["kb"].IndexingStrategy = types.IndexingStrategy{WikiEnabled: true}
	require.NoError(t, f.chunks.DeleteChunk(f.ctx, "chunk"))
	require.NoError(t, f.chunks.DeleteChunksByKnowledgeID(f.ctx, "doc"))
	requireChunkIndexState(t, f, e, "other-chunk")
}

func (e *chunkDeleteEngine) DeleteByKnowledgeIDList(
	_ context.Context, ids []string, dim int, _ string,
) error {
	if len(ids) != 1 || ids[0] != "doc" || dim != 2 {
		return errors.New("unexpected document index target")
	}
	if e.err != nil {
		return e.err
	}
	delete(e.indexed, "chunk")
	delete(e.indexed, "second")
	return nil
}

func TestChunkDeleteIndexAsyncDocumentRetry(t *testing.T) {
	f, e := newChunkDeleteFixture(t)
	f.svc.modelService = f.chunks.modelService
	f.svc.retrieveEngine = f.chunks.retrieveEngine
	require.NoError(t, f.db.Model(&types.Knowledge{}).Where("id = ?", "doc").
		Update("embedding_model_id", "embedding").Error)
	task := deleteDocumentTask(t, types.KnowledgeListDeletePayload{
		TenantID: 7, KnowledgeBaseID: "kb", KnowledgeIDs: []string{"doc"},
	})
	tenant, ok := types.TenantInfoFromContext(f.ctx)
	require.True(t, ok)
	ctx := context.WithValue(context.Background(), types.TenantInfoContextKey, tenant)
	e.err = errors.New("document index unavailable")
	err := f.svc.ProcessKnowledgeListDelete(ctx, task)
	require.ErrorIs(t, err, e.err)
	require.NotErrorIs(t, err, asynq.SkipRetry)
	doc, err := f.repo.GetKnowledgeByID(ctx, 7, "doc")
	require.NoError(t, err)
	require.Equal(t, types.ParseStatusDeleting, doc.ParseStatus)
	require.Len(t, e.indexed, 3)
	rows, err := f.chunkRepo.ListAllChunksByKnowledgeID(ctx, 7, "doc")
	require.NoError(t, err)
	require.Empty(t, rows)
	e.err = nil
	require.NoError(t, f.svc.ProcessKnowledgeListDelete(ctx, task))
	requireChunkIndexState(t, f, e, "other-chunk")
	require.NoError(t, f.svc.ProcessKnowledgeListDelete(ctx, task))
	requireChunkIndexState(t, f, e, "other-chunk")
}

func TestChunkDeleteIndexRejectsWrongTenant(t *testing.T) {
	f, e := newChunkDeleteFixture(t)
	ctx := context.WithValue(f.ctx, types.TenantInfoContextKey, &types.Tenant{ID: 42})
	require.ErrorContains(t, f.chunks.DeleteChunk(ctx, "chunk"), "index tenant")
	requireChunkIndexState(t, f, e, "chunk", "second", "other-chunk")
}
