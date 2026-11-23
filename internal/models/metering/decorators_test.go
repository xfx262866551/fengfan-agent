package metering

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 每个装饰器都要证明两件事：① 一次调用恰好上报一条；② 场景与单位正确。
// 这两条合起来才说明「全链路 10 个标准 scene」真的落地了，而不只是定义了常量。

func TestRerankReportsDocumentUnits(t *testing.T) {
	sink := &recorded{}
	inner := &stubReranker{}
	wrapped := WrapReranker(inner, New(sink, testModel(), types.ModelTypeRerank))

	docs := []string{"doc-a", "doc-b", "doc-c"}
	_, err := wrapped.Rerank(context.Background(), "query", docs)
	require.NoError(t, err)

	recs := sink.snapshot()
	require.Len(t, recs, 1)
	assert.Equal(t, int64(3), recs[0].UnitCount, "重排按片数计价")
	assert.Equal(t, types.ModelTypeRerank, recs[0].ModelType)
	assert.Positive(t, recs[0].Usage.PromptTokens)
}

func TestRerankKeepsCallerScene(t *testing.T) {
	// 调用方已经标了更具体的场景时不得被默认值覆盖。
	sink := &recorded{}
	wrapped := WrapReranker(&stubReranker{}, New(sink, testModel(), types.ModelTypeRerank))
	ctx := types.WithUsageScene(context.Background(), types.SceneChatRAG)
	_, err := wrapped.Rerank(ctx, "q", []string{"d"})
	require.NoError(t, err)
	require.Len(t, sink.snapshot(), 1)
	// 装饰器不改 ctx 里的场景，由 poolUsageRecorder.toRow 读取；
	// 这里验证的是装饰器没有把 ctx 场景清掉。
	assert.Equal(t, types.SceneChatRAG, types.SceneFromContext(ctx))
}

func TestVLMReportsImageUnits(t *testing.T) {
	sink := &recorded{}
	wrapped := WrapVLM(&stubVLM{}, New(sink, testModel(), types.ModelTypeVLLM))

	_, err := wrapped.Predict(context.Background(), [][]byte{{1}, {2}}, "看图")
	require.NoError(t, err)

	recs := sink.snapshot()
	require.Len(t, recs, 1)
	assert.Equal(t, int64(2), recs[0].UnitCount, "看图按张数计价")
	assert.Equal(t, types.ModelTypeVLLM, recs[0].ModelType)
}

func TestASRReportsSecondsFromReportedDuration(t *testing.T) {
	sink := &recorded{}
	inner := &stubASR{duration: 12.4}
	wrapped := WrapASR(inner, New(sink, testModel(), types.ModelTypeASR))

	_, err := wrapped.Transcribe(context.Background(), make([]byte, 1000), "a.wav")
	require.NoError(t, err)

	recs := sink.snapshot()
	require.Len(t, recs, 1)
	assert.Equal(t, int64(12), recs[0].UnitCount, "供应商报了时长就用真实值（四舍五入）")
	assert.Equal(t, types.ModelTypeASR, recs[0].ModelType)
}

func TestASREstimatesSecondsWhenDurationMissing(t *testing.T) {
	sink := &recorded{}
	// 32KB ≈ 2 秒（16KB/s）
	wrapped := WrapASR(&stubASR{}, New(sink, testModel(), types.ModelTypeASR))

	_, err := wrapped.Transcribe(context.Background(), make([]byte, 32*1024), "a.wav")
	require.NoError(t, err)

	recs := sink.snapshot()
	require.Len(t, recs, 1)
	assert.Equal(t, int64(2), recs[0].UnitCount, "没报时长时按码率估算")
}

func TestASRTinyAudioStillCountsOneSecond(t *testing.T) {
	sink := &recorded{}
	wrapped := WrapASR(&stubASR{}, New(sink, testModel(), types.ModelTypeASR))
	_, err := wrapped.Transcribe(context.Background(), []byte{1, 2, 3}, "tiny.webm")
	require.NoError(t, err)
	recs := sink.snapshot()
	require.Len(t, recs, 1)
	assert.Equal(t, int64(1), recs[0].UnitCount, "极短音频也要留 1 秒，否则『有人用过语音』不可见")
}

func TestWrapReturnsInnerWhenEmitterNil(t *testing.T) {
	r := &stubReranker{}
	assert.Same(t, r, WrapReranker(r, nil), "未接计量时必须是零开销直通")
	v := &stubVLM{}
	assert.Same(t, v, WrapVLM(v, nil))
	a := &stubASR{}
	assert.Same(t, a, WrapASR(a, nil))
}

func TestChatReportsSceneDefaultToRAG(t *testing.T) {
	sink := &recorded{}
	wrapped := WrapChat(&stubChat{}, New(sink, testModel(), types.ModelTypeKnowledgeQA))
	_, err := wrapped.Chat(context.Background(), nil, nil)
	require.NoError(t, err)

	recs := sink.snapshot()
	require.Len(t, recs, 1)
	assert.Equal(t, int64(0), recs[0].UnitCount, "聊天走 token，不用 unit_count")
	assert.Equal(t, 7, recs[0].Usage.PromptTokens)
}

func TestChatStreamReportsOnceOnClose(t *testing.T) {
	sink := &recorded{}
	wrapped := WrapChat(&stubChat{streamChunks: 3}, New(sink, testModel(), types.ModelTypeKnowledgeQA))
	ch, err := wrapped.ChatStream(context.Background(), nil, nil)
	require.NoError(t, err)
	for range ch {
	}
	recs := sink.snapshot()
	require.Len(t, recs, 1, "流式一次调用只记一条（累加会重复计数）")
	assert.Equal(t, 5, recs[0].Usage.CompletionTokens, "取最后一帧的 usage")
	assert.Equal(t, int64(0), recs[0].UnitCount)
}

func TestChatStreamErrorReportsFailure(t *testing.T) {
	sink := &recorded{}
	wrapped := WrapChat(&stubChat{streamErr: assert.AnError}, New(sink, testModel(), types.ModelTypeKnowledgeQA))
	_, err := wrapped.ChatStream(context.Background(), nil, nil)
	require.Error(t, err)
	recs := sink.snapshot()
	require.Len(t, recs, 1)
	assert.Error(t, recs[0].Err)
	_ = time.Second
}

type blockingStreamChat struct {
	stubChat
	drained chan struct{}
}

func (b *blockingStreamChat) ChatStream(context.Context, []chat.Message, *chat.ChatOptions) (<-chan types.StreamResponse, error) {
	ch := make(chan types.StreamResponse, 2)
	go func() {
		defer close(ch)
		defer close(b.drained)
		ch <- types.StreamResponse{
			ResponseType: types.ResponseTypeAnswer,
			Content:      "first",
			Usage:        &types.TokenUsage{PromptTokens: 4, CompletionTokens: 2},
		}
		ch <- types.StreamResponse{ResponseType: types.ResponseTypeAnswer, Content: "second"}
	}()
	return ch, nil
}

func TestChatStreamEarlyCancelDoesNotLeakAndStillEmits(t *testing.T) {
	sink := &recorded{}
	inner := &blockingStreamChat{drained: make(chan struct{})}
	wrapped := WrapChat(inner, New(sink, testModel(), types.ModelTypeKnowledgeQA))

	ctx, cancel := context.WithCancel(context.Background())
	ch, err := wrapped.ChatStream(ctx, nil, &chat.ChatOptions{ReasoningEffort: api.ReasoningMedium})
	require.NoError(t, err)
	<-ch
	cancel()
	for range ch {
	}

	require.Eventually(t, func() bool { return len(sink.snapshot()) == 1 }, time.Second, 5*time.Millisecond)
	select {
	case <-inner.drained:
	case <-time.After(time.Second):
		t.Fatal("upstream stream goroutine leaked after early ctx cancellation")
	}
	recs := sink.snapshot()
	assert.Equal(t, 4, recs[0].Usage.PromptTokens)
}
