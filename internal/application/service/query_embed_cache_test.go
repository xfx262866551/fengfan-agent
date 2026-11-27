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
