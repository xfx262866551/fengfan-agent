package pool

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/asr"
	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/models/imageprep"
	"github.com/Tencent/WeKnora/internal/models/rerank"
	"github.com/Tencent/WeKnora/internal/models/vlm"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/panjf2000/ants/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeEmb struct {
	id    string
	name  string
	dim   int
	err   error
	calls atomic.Int32
}

func (f *fakeEmb) Embed(context.Context, string) ([]float32, error) {
	f.calls.Add(1)
	if f.err != nil {
		return nil, f.err
	}
	return []float32{1, 2}, nil
}
func (f *fakeEmb) BatchEmbed(_ context.Context, texts []string) ([][]float32, error) {
	f.calls.Add(1)
	if f.err != nil {
		return nil, f.err
	}
	out := make([][]float32, len(texts))
	for i := range texts {
		out[i] = []float32{float32(i + 1)}
	}
	return out, nil
}
func (f *fakeEmb) BatchEmbedWithPool(ctx context.Context, model embedding.Embedder, texts []string) ([][]float32, error) {
	return model.BatchEmbed(ctx, texts)
}
func (f *fakeEmb) GetModelName() string { return f.name }
func (f *fakeEmb) GetDimensions() int   { return f.dim }
func (f *fakeEmb) GetModelID() string   { return f.id }

func TestFailoverEmbedderFailoverAndBatchPool(t *testing.T) {
	members := []Member{
		{ID: "emb-1", Name: "硅基-bge", Provider: "siliconflow", UpstreamModel: "BAAI/bge-m3", Priority: 10, Weight: 1},
		{ID: "emb-2", Name: "火山-bge", Provider: "volcengine", UpstreamModel: "BAAI/bge-m3", Priority: 1, Weight: 1},
	}
	sched := NewScheduler(Config{PoolID: "pool-emb", PoolName: "向量池", Members: members, FailureThreshold: 1, CooldownSeconds: 60})
	rec := &capturingRecorder{}
	p1 := &fakeEmb{id: "emb-1", name: "硅基-bge", dim: 1024, err: &api.HTTPError{StatusCode: 429, Body: "limit"}}
	p2 := &fakeEmb{id: "emb-2", name: "火山-bge", dim: 1024}

	antsPool, err := ants.NewPool(4)
	require.NoError(t, err)
	defer antsPool.Release()
	t.Setenv("BATCH_EMBED_SIZE", "2")

	fe, err := NewFailoverEmbedder(sched, []embedding.Embedder{p1, p2}, rec, embedding.NewBatchEmbedder(antsPool))
	require.NoError(t, err)
	require.Equal(t, "pool:pool-emb", fe.GetModelID())
	require.Equal(t, 1024, fe.GetDimensions())

	vecs, err := fe.BatchEmbedWithPool(context.Background(), fe, []string{"a", "b", "c"})
	require.NoError(t, err)
	require.Len(t, vecs, 3)

	recs := rec.all()
	// 2 sub-batches; sub-batch 1 tries emb-1 (429) -> emb-2; sub-batch 2 sees emb-1 cooling -> emb-2.
	require.GreaterOrEqual(t, len(recs), 3)
	for _, r := range recs {
		assert.NotContains(t, r.MemberID, "pool:")
		assert.Equal(t, types.ModelTypeEmbedding, r.ModelType)
		assert.Equal(t, "pool-emb", r.PoolID)
	}
}

type fakeRerank struct {
	id       string
	maxRunes int
	err      error
}

func (f *fakeRerank) Rerank(_ context.Context, _ string, docs []string) ([]rerank.RankResult, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := make([]rerank.RankResult, len(docs))
	for i := range docs {
		out[i] = rerank.RankResult{Index: i, RelevanceScore: 0.9}
	}
	return out, nil
}
func (f *fakeRerank) MaxPassageRunes(string) int { return f.maxRunes }
func (f *fakeRerank) GetModelName() string       { return f.id }
func (f *fakeRerank) GetModelID() string         { return f.id }

func TestFailoverRerankerSwitchesAndReportsUnits(t *testing.T) {
	members := twoMembers()
	sched := NewScheduler(Config{PoolID: "pool-rr", PoolName: "重排池", Members: members, FailureThreshold: 1, CooldownSeconds: 60})
	rec := &capturingRecorder{}
	fr, err := NewFailoverReranker(sched, []rerank.Reranker{
		&fakeRerank{id: "m-primary", maxRunes: 1000, err: errors.New("503 unavailable")},
		&fakeRerank{id: "m-backup", maxRunes: 512},
	}, rec)
	require.NoError(t, err)
	assert.Equal(t, 512, fr.MaxPassageRunes("q"), "短板限长取最小正值")

	res, err := fr.Rerank(context.Background(), "query", []string{"d1", "d2", "d3"})
	require.NoError(t, err)
	require.Len(t, res, 3)

	recs := rec.all()
	require.Len(t, recs, 2)
	assert.Equal(t, "m-primary", recs[0].MemberID)
	assert.Error(t, recs[0].Err)
	assert.Equal(t, "m-backup", recs[1].MemberID)
	assert.Equal(t, "m-primary", recs[1].FailoverFrom)
	assert.Equal(t, int64(3), recs[1].UnitCount)
	assert.Equal(t, types.ModelTypeRerank, recs[1].ModelType)
}

type fakeVLM struct {
	id  string
	err error
}

func (f *fakeVLM) Predict(ctx context.Context, img [][]byte, p string) (string, error) {
	return f.PredictWithOptions(ctx, img, p, nil)
}
func (f *fakeVLM) PredictWithOptions(context.Context, [][]byte, string, *vlm.PredictOptions) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	return "caption-" + f.id, nil
}
func (f *fakeVLM) GetModelName() string { return f.id }
func (f *fakeVLM) GetModelID() string   { return f.id }

func TestFailoverVLMSwitchesAndStopsOnFatal(t *testing.T) {
	sched := NewScheduler(Config{PoolID: "pool-vlm", PoolName: "看图池", Members: twoMembers(), FailureThreshold: 1})
	rec := &capturingRecorder{}
	fv, err := NewFailoverVLM(sched, []vlm.VLM{
		&fakeVLM{id: "m-primary", err: &api.HTTPError{StatusCode: 401, Body: "bad key"}},
		&fakeVLM{id: "m-backup"},
	}, rec)
	require.NoError(t, err)

	out, err := fv.Predict(context.Background(), [][]byte{{1}, {2}}, "describe")
	require.NoError(t, err)
	assert.Equal(t, "caption-m-backup", out)

	recs := rec.all()
	require.Len(t, recs, 2)
	assert.Equal(t, int64(2), recs[1].UnitCount)
	assert.Equal(t, types.ModelTypeVLLM, recs[1].ModelType)

	// 400 fatal stops immediately
	schedFatal := NewScheduler(Config{PoolID: "pool-vlm-f", Members: twoMembers()})
	var mu sync.Mutex
	_ = mu
	fvFatal, err := NewFailoverVLM(schedFatal, []vlm.VLM{
		&fakeVLM{id: "m-primary", err: &api.HTTPError{StatusCode: 400, Body: "bad image"}},
		&fakeVLM{id: "m-backup"},
	}, nil)
	require.NoError(t, err)
	_, err = fvFatal.Predict(context.Background(), [][]byte{{1}}, "x")
	require.ErrorIs(t, err, ErrFatal)
}

type fakeASR struct {
	id  string
	dur float64
	err error
}

func (f *fakeASR) Transcribe(context.Context, []byte, string) (*asr.TranscriptionResult, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &asr.TranscriptionResult{Text: "hello", Duration: f.dur}, nil
}
func (f *fakeASR) GetModelName() string { return f.id }
func (f *fakeASR) GetModelID() string   { return f.id }

func TestFailoverASRSwitchesAndReportsDurationSeconds(t *testing.T) {
	sched := NewScheduler(Config{PoolID: "pool-asr", PoolName: "语音池", Members: twoMembers(), FailureThreshold: 1})
	rec := &capturingRecorder{}
	fa, err := NewFailoverASR(sched, []asr.ASR{
		&fakeASR{id: "m-primary", err: &api.HTTPError{StatusCode: 502, Body: "bad gw"}},
		&fakeASR{id: "m-backup", dur: 7.6},
	}, rec)
	require.NoError(t, err)

	res, err := fa.Transcribe(context.Background(), make([]byte, 1024), "a.wav")
	require.NoError(t, err)
	assert.Equal(t, "hello", res.Text)

	recs := rec.all()
	require.Len(t, recs, 2)
	assert.Equal(t, int64(8), recs[1].UnitCount)
	assert.Equal(t, types.ModelTypeASR, recs[1].ModelType)
	assert.Equal(t, "m-primary", recs[1].FailoverFrom)
	_ = imageprep.Limits{}
	_ = time.Second
}
