package metering

import (
	"context"

	"github.com/Tencent/WeKnora/internal/models/asr"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/models/rerank"
	"github.com/Tencent/WeKnora/internal/models/vlm"
	"github.com/Tencent/WeKnora/internal/types"
)

// 测试替身：只实现被装饰器覆盖的方法，其余行为留空。

type stubReranker struct{}

func (stubReranker) Rerank(
	context.Context, string, []string,
) ([]rerank.RankResult, error) {
	return nil, nil
}
func (stubReranker) GetModelName() string { return "stub-rerank" }
func (stubReranker) GetModelID() string   { return "model-real-1" }

type stubVLM struct{}

func (stubVLM) Predict(context.Context, [][]byte, string) (string, error) { return "", nil }
func (stubVLM) PredictWithOptions(
	context.Context, [][]byte, string, *vlm.PredictOptions,
) (string, error) {
	return "ok", nil
}
func (stubVLM) GetModelName() string { return "stub-vlm" }
func (stubVLM) GetModelID() string   { return "model-real-1" }

type stubASR struct{ duration float64 }

func (s *stubASR) Transcribe(
	context.Context, []byte, string,
) (*asr.TranscriptionResult, error) {
	return &asr.TranscriptionResult{Duration: s.duration}, nil
}
func (s *stubASR) GetModelName() string { return "stub-asr" }
func (s *stubASR) GetModelID() string   { return "model-real-1" }

type stubChat struct {
	streamChunks int
	streamErr    error
}

func (stubChat) Chat(
	context.Context, []chat.Message, *chat.ChatOptions,
) (*types.ChatResponse, error) {
	// 7 输入 token 便于断言透传。
	return &types.ChatResponse{Usage: types.TokenUsage{PromptTokens: 7}}, nil
}

func (s stubChat) ChatStream(
	context.Context, []chat.Message, *chat.ChatOptions,
) (<-chan types.StreamResponse, error) {
	if s.streamErr != nil {
		return nil, s.streamErr
	}
	ch := make(chan types.StreamResponse, s.streamChunks)
	for i := 0; i < s.streamChunks; i++ {
		ch <- types.StreamResponse{
			Done:  i == s.streamChunks-1,
			Usage: &types.TokenUsage{CompletionTokens: 5},
		}
	}
	close(ch)
	return ch, nil
}

func (stubChat) GetModelName() string { return "stub-chat" }
func (stubChat) GetModelID() string   { return "model-real-1" }
