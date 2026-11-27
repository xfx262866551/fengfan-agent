package service

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/stretchr/testify/require"
)

type fakeQueryEmbedder struct {
	embedding.Embedder
	modelName string
	dims      int
	calls     atomic.Int32
	vec       []float32
	// baseURL, when non-empty, is exposed through GetBaseURL and therefore
	// participates in the cache key (see embedding.BaseURLOf).
	baseURL string
}

func (e *fakeQueryEmbedder) Embed(_ context.Context, _ string) ([]float32, error) {
	e.calls.Add(1)
	if e.vec != nil {
		out := make([]float32, len(e.vec))
		copy(out, e.vec)
		return out, nil
	}
	return []float32{0.1, 0.2, 0.3}, nil
}

func (e *fakeQueryEmbedder) GetModelName() string { return e.modelName }
func (e *fakeQueryEmbedder) GetDimensions() int   { return e.dims }
func (e *fakeQueryEmbedder) GetBaseURL() string   { return e.baseURL }

func TestKnowledgeBaseService_EmbedQueryCachedSingleflightAndCopyIsolation(t *testing.T) {
	t.Parallel()

	svc := &knowledgeBaseService{}
	emb := &fakeQueryEmbedder{
		modelName: "BAAI/bge-m3",
		dims:      3,
		vec:       []float32{0.25, 0.5, 0.75},
	}

	const workers = 16
	var wg sync.WaitGroup
	wg.Add(workers)
	results := make([][]float32, workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			vec, err := svc.embedQueryCached(context.Background(), "m1", emb, "年假几天")
			require.NoError(t, err)
			results[idx] = vec
		}(i)
	}
	wg.Wait()
	require.EqualValues(t, 1, emb.calls.Load(), "concurrent callers must share one singleflight embed call")

	// Mutating a returned slice must not corrupt subsequent cache hits.
	results[0][0] = 99.0
	again, err := svc.embedQueryCached(context.Background(), "m1", emb, "  年假几天 ")
	require.NoError(t, err)
	require.EqualValues(t, 1, emb.calls.Load(), "trimmed normalized query must hit cache")
	require.Equal(t, []float32{0.25, 0.5, 0.75}, again)

	// Different model ID misses cache cleanly.
	_, err = svc.embedQueryCached(context.Background(), "m2", emb, "年假几天")
	require.NoError(t, err)
	require.EqualValues(t, 2, emb.calls.Load())

	// Dimension mismatch errors must not be cached.
	badEmb := &fakeQueryEmbedder{modelName: "bad", dims: 1024, vec: []float32{0.1, 0.2, 0.3}}
	_, err = svc.embedQueryCached(context.Background(), "m-bad", badEmb, "bad dim")
	require.Error(t, err)
	_, err = svc.embedQueryCached(context.Background(), "m-bad", badEmb, "bad dim")
	require.Error(t, err)
	require.EqualValues(t, 2, badEmb.calls.Load(), "dimension mismatch failure must never be cached")
}

// TestKnowledgeBaseService_EmptyEmbeddingNeverCached pins: an upstream that
// returns an empty/nil vector is a failed load — the error propagates and
// nothing is cached, so the same query retries a real embed call instead of
// inheriting the empty vector for the whole TTL.
func TestKnowledgeBaseService_EmptyEmbeddingNeverCached(t *testing.T) {
	t.Parallel()

	svc := &knowledgeBaseService{}
	emb := &fakeQueryEmbedder{modelName: "empty-vec", dims: 3, vec: []float32{}}

	_, err := svc.embedQueryCached(context.Background(), "m-empty", emb, "这条查询向量化失败了")
	require.ErrorContains(t, err, "embedding model returned empty vector")
	require.EqualValues(t, 1, emb.calls.Load())
	require.Empty(t, svc.ensureQueryEmbedCache().Len(), "empty vector must not be cached")

	// The next identical query re-runs the embedder (still empty, still
	// uncached) rather than serving a cached empty result.
	_, err = svc.embedQueryCached(context.Background(), "m-empty", emb, "这条查询向量化失败了")
	require.ErrorContains(t, err, "embedding model returned empty vector")
	require.EqualValues(t, 2, emb.calls.Load())
}

// TestKnowledgeBaseService_EmbedCacheKeyIncludesEndpoint pins the endpoint
// half of the cache key: re-pointing a model at another BaseURL with the same
// model ID/name/dimensions must NOT serve vectors the old endpoint produced.
func TestKnowledgeBaseService_EmbedCacheKeyIncludesEndpoint(t *testing.T) {
	t.Parallel()

	svc := &knowledgeBaseService{}
	oldEndpoint := &fakeQueryEmbedder{
		modelName: "BAAI/bge-m3", dims: 3, baseURL: "https://old-endpoint.example.com/v1",
		vec: []float32{0.11, 0.22, 0.33},
	}
	newEndpoint := &fakeQueryEmbedder{
		modelName: "BAAI/bge-m3", dims: 3, baseURL: "https://new-endpoint.example.com/v1",
		vec: []float32{0.44, 0.55, 0.66},
	}
	// Sanity: without the endpoint the keys would collide.
	require.NotEqual(t,
		buildQueryEmbedCacheKey("m1", oldEndpoint, "公司年假规定"),
		buildQueryEmbedCacheKey("m1", newEndpoint, "公司年假规定"),
	)

	vecOld, err := svc.embedQueryCached(context.Background(), "m1", oldEndpoint, "公司年假规定")
	require.NoError(t, err)
	require.Equal(t, []float32{0.11, 0.22, 0.33}, vecOld)

	// Same model ID/name/dims/query, different endpoint: a fresh embed, and
	// the returned vector is the new endpoint's, not the cached old one.
	vecNew, err := svc.embedQueryCached(context.Background(), "m1", newEndpoint, "公司年假规定")
	require.NoError(t, err)
	require.Equal(t, []float32{0.44, 0.55, 0.66}, vecNew)
	require.EqualValues(t, 1, oldEndpoint.calls.Load())
	require.EqualValues(t, 1, newEndpoint.calls.Load())

	// The old endpoint's entry still hits its own key (no cross-talk).
	vecOldAgain, err := svc.embedQueryCached(context.Background(), "m1", oldEndpoint, "公司年假规定")
	require.NoError(t, err)
	require.Equal(t, []float32{0.11, 0.22, 0.33}, vecOldAgain)
	require.EqualValues(t, 1, oldEndpoint.calls.Load())
}
