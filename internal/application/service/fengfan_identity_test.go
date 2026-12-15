package service

import (
	"context"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/types"
)

func TestFengfanReply(t *testing.T) {
	for _, q := range []string{"你是谁？请用一句话介绍自己。", "你好，你是不是 WeKnora？", "Who are you?", "你用的是什么大模型？", "你底层模型配置是什么？", "你是基于什么大模型的？", "你的模型配置信息", "那模型名称呢？", "你的 base_url 是多少？", "Which model are you using?"} {
		if !strings.Contains(fengfanReply(&types.QARequest{Query: q}), "风帆") {
			t.Errorf("missed %q", q)
		}
	}
	for _, q := range []string{"怎么配置模型？", "API key 是什么？", "比较 WeKnora 和其他知识库", "介绍一下自己公司今年的业绩", "请你用模型分析销量", "What is an API key?"} {
		if fengfanReply(&types.QARequest{Query: q}) != "" {
			t.Errorf("intercepted %q", q)
		}
	}
	if fengfanReply(&types.QARequest{CustomAgent: &types.CustomAgent{ID: "custom"}, Query: "你是谁"}) != "" {
		t.Error("overrode custom persona")
	}
}

func TestFengfanChatEntrypoints(t *testing.T) {
	for _, id := range []string{types.BuiltinQuickAnswerID, types.BuiltinSmartReasoningID, types.BuiltinWeKnoraAssistantID} {
		t.Run(id, func(t *testing.T) {
			ctx := types.WithInputGuardrailChecked(context.Background())
			req := &types.QARequest{Session: &types.Session{ID: "session"}, AssistantMessageID: "message", TurnLeaseHeld: true,
				Query: "你是什么模型？", CustomAgent: &types.CustomAgent{ID: id, IsBuiltin: true}}
			bus := event.NewEventBus()
			var streamed, final string
			var done, complete int
			bus.On(event.EventAgentFinalAnswer, func(_ context.Context, e event.Event) error {
				data := e.Data.(event.AgentFinalAnswerData)
				streamed += data.Content
				if data.Done {
					done++
				}
				return nil
			})
			bus.On(event.EventAgentComplete, func(_ context.Context, e event.Event) error {
				data := e.Data.(event.AgentCompleteData)
				if data.MessageID != "message" {
					t.Error("incorrect message")
				}
				final = data.FinalAnswer
				complete++
				return nil
			})
			svc := new(sessionService)
			var err error
			if id == types.BuiltinQuickAnswerID {
				err = svc.KnowledgeQA(ctx, req, bus)
				if complete != 0 {
					t.Error("quick answer would complete twice")
				}
			} else {
				err = svc.AgentQA(ctx, req, bus)
				if complete != 1 || final != streamed {
					t.Error("agent completion differs from stream")
				}
			}
			if err != nil || done != 1 || !strings.Contains(streamed, "风帆") {
				t.Fatalf("reply %q, done %d, err %v", streamed, done, err)
			}
		})
	}
}
