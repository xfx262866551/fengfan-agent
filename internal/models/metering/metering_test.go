package metering

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务149/A75：全链路埋点的关键断言。
//
// 这一组测试回答三个问题：
//  1. 每类模型是否真的往 sink 上报了一次（漏接 = 报表缺一整类消耗）；
//  2. 上报的 model_id / provider / upstream 是否是**真实成员**而不是池标识；
//  3. scene 与 non-token 单位是否按设计写入（否则分场景统计全是 chat_rag）。

type recorded struct {
	mu   sync.Mutex
	recs []pool.UsageRecord
}

func (r *recorded) RecordUsage(_ context.Context, rec pool.UsageRecord) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.recs = append(r.recs, rec)
}

func (r *recorded) snapshot() []pool.UsageRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]pool.UsageRecord, len(r.recs))
	copy(out, r.recs)
	return out
}

func testModel() *types.Model {
	return &types.Model{
		ID:   "model-real-1",
		Name: "火山 DS 渠道",
		Parameters: types.ModelParameters{
			Provider:      "volcengine",
			UpstreamModel: "deepseek-chat",
		},
	}
}

func TestNewReturnsNilWithoutSinkOrModel(t *testing.T) {
	assert.Nil(t, New(nil, testModel(), types.ModelTypeEmbedding))
	assert.Nil(t, New(&recorded{}, nil, types.ModelTypeEmbedding))
	// nil emitter 的 Emit 必须安全（调用方不必判空）。
	var e *Emitter
	require.NotPanics(t, func() { e.Emit(context.Background(), time.Second, types.TokenUsage{}, 0, nil) })
}

func TestEmitterUsesRealMemberIdentity(t *testing.T) {
	sink := &recorded{}
	e := New(sink, testModel(), types.ModelTypeKnowledgeQA)
	e.Emit(context.Background(), 12*time.Millisecond, types.TokenUsage{PromptTokens: 3}, 0, nil)

	recs := sink.snapshot()
	require.Len(t, recs, 1)
	// 真实 models.id，绝不是 pool:<id>
	assert.Equal(t, "model-real-1", recs[0].MemberID)
	assert.Equal(t, "volcengine", recs[0].Provider)
	// 真实上游型号，不是渠道名
	assert.Equal(t, "deepseek-chat", recs[0].UpstreamModel)
	assert.Equal(t, types.ModelTypeKnowledgeQA, recs[0].ModelType)
	assert.Equal(t, 12*time.Millisecond, recs[0].Duration)
}

func TestEmitterRecordsFailuresToo(t *testing.T) {
	sink := &recorded{}
	e := New(sink, testModel(), types.ModelTypeEmbedding)
	e.Emit(context.Background(), time.Second, types.TokenUsage{}, 0, assert.AnError)

	recs := sink.snapshot()
	require.Len(t, recs, 1)
	assert.Error(t, recs[0].Err, "失败的调用也必须留一行，否则一直 429 的渠道在报表上隐身")
}

// TestApproveTokensIsProportional 只验证估算「与长度成比例」且非零——
// 供应商不回 usage 时报表仍需要一个成比例的量。
func TestApproxTokensIsProportional(t *testing.T) {
	short := approxTokens([]string{"短"})
	long := approxTokens([]string{"这是一段明显更长的中文内容用于验证估算与长度成正比"})
	assert.Greater(t, long.PromptTokens, short.PromptTokens)
	assert.Equal(t, long.PromptTokens, long.TotalTokens)
	// 空文本不产生 token，避免空批次编造消耗。
	assert.Zero(t, approxTokens(nil).PromptTokens)
}
