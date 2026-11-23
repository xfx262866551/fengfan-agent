package metering

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
)

// Chat 包装一个**直连** chat.Chat，把每次调用上报到计量。
//
// 只在没有池的路径上使用：走池时池自己会在内部上报真实成员（任务148 铁律 2），
// 外面再包一层就会重复记账。调用方用 types.IsPoolRef(model.GetModelID()) 判断
// 是否需要包装——池的 GetModelID() 返回 "pool:<id>"。
//
// 与 Embedding/Rerank/VLM/ASR 不同，聊天的场景由调用方的 ctx 决定
// （chat_agent / doc_workflow / external_db），所以这里不设默认值，只在缺省时
// 兜底为 chat_rag。
type Chat struct {
	inner   chat.Chat
	emitter *Emitter
}

// WrapChat 给直连 chat 模型套上计量。emitter 为 nil 时原样返回。
func WrapChat(c chat.Chat, emitter *Emitter) chat.Chat {
	if c == nil || emitter == nil {
		return c
	}
	return &Chat{inner: c, emitter: emitter}
}

func (w *Chat) ctx(ctx context.Context) context.Context {
	if types.SceneFromContext(ctx) != "" {
		return ctx
	}
	return types.WithUsageScene(ctx, types.SceneChatRAG)
}

// GetModelName / GetModelID forward so callers that log or key on the model
// still see the real values (the emitter attributes to the same model id).
func (w *Chat) GetModelName() string { return w.inner.GetModelName() }
func (w *Chat) GetModelID() string   { return w.inner.GetModelID() }

func (w *Chat) Chat(
	ctx context.Context, messages []chat.Message, opts *chat.ChatOptions,
) (*types.ChatResponse, error) {
	started := time.Now()
	resp, err := w.inner.Chat(ctx, messages, opts)
	usage := types.TokenUsage{}
	if resp != nil {
		usage = resp.Usage
	}
	w.emitter.Emit(w.ctx(ctx), time.Since(started), usage, 0, err)
	return resp, err
}

// ChatStream 在流结束（channel 关闭）后上报一次。
//
// 供应商在最后一帧回 usage（Anthropic 风格是累计值），所以记最后一个非 nil 的
// Usage，而不是逐块累加——累加会重复计数。
func (w *Chat) ChatStream(
	ctx context.Context, messages []chat.Message, opts *chat.ChatOptions,
) (<-chan types.StreamResponse, error) {
	started := time.Now()
	stream, err := w.inner.ChatStream(ctx, messages, opts)
	if err != nil {
		w.emitter.Emit(w.ctx(ctx), time.Since(started), types.TokenUsage{}, 0, err)
		return nil, err
	}
	if stream == nil {
		return nil, nil
	}
	out := make(chan types.StreamResponse)
	// 用去取消的 ctx 上报：用户断开连接后账仍要记完。
	emitCtx := w.ctx(context.WithoutCancel(ctx))
	go func() {
		defer close(out)
		var last *types.TokenUsage
		for chunk := range stream {
			if chunk.Usage != nil {
				last = chunk.Usage
			}
			out <- chunk
		}
		usage := types.TokenUsage{}
		if last != nil {
			usage = *last
		}
		w.emitter.Emit(emitCtx, time.Since(started), usage, 0, nil)
	}()
	return out, nil
}
