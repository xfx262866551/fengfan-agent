package chatpipeline

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

type recordingRewriteChat struct {
	calls    atomic.Int32
	modelID  string
	lastOpts *chat.ChatOptions
	response string
}

func (c *recordingRewriteChat) GetModelName() string { return "test-rewrite-model" }
func (c *recordingRewriteChat) GetModelID() string   { return c.modelID }
func (c *recordingRewriteChat) Chat(
	_ context.Context, _ []chat.Message, opts *chat.ChatOptions,
) (*types.ChatResponse, error) {
	c.calls.Add(1)
	c.lastOpts = opts
	return &types.ChatResponse{Content: c.response, FinishReason: "stop"}, nil
}
func (c *recordingRewriteChat) ChatStream(
	context.Context, []chat.Message, *chat.ChatOptions,
) (<-chan types.StreamResponse, error) {
	return nil, nil
}

type rewriteModelSvc struct {
	interfaces.ModelService
	model chat.Chat
}

func (s *rewriteModelSvc) GetChatModel(context.Context, string) (chat.Chat, error) {
	return s.model, nil
}

type backgroundMemorySvc struct {
	stubMemoryService
	bg string
}

func (s *backgroundMemorySvc) RetrievalContextFor(context.Context) interfaces.RetrievalContext {
	return interfaces.RetrievalContext{Background: s.bg}
}

func TestPluginQueryUnderstand_ZeroHistoryCacheAndPrefixKey(t *testing.T) {
	t.Parallel()

	model := &recordingRewriteChat{
		modelID:  "chat-model-1",
		response: `{"rewrite_query":"差旅住宿报销标准是什么","intent":"kb_search","image_description":""}`,
	}
	memSvc := &backgroundMemorySvc{}
	plugin := &PluginQueryUnderstand{
		modelService:  &rewriteModelSvc{model: model},
		memoryService: memSvc,
		config: &config.Config{
			Conversation: &config.ConversationConfig{
				RewritePromptSystem: "Rewrite rules system prompt",
				RewritePromptUser:   "History:\n{{conversation}}\nQuery:\n{{query}}",
				IntentSystemPrompts: map[string]string{
					"follow_up": "Answer follow-up directly from history.",
					"summarize": "Summarize dialogue faithfully.",
				},
			},
		},
	}

	newCM := func(query string, history []*types.History) *types.ChatManage {
		return &types.ChatManage{
			PipelineRequest: types.PipelineRequest{
				TenantID:      1,
				SessionID:     "sess-1",
				ChatModelID:   "chat-model-1",
				Query:         query,
				EnableRewrite: true,
				Language:      "zh-CN",
			},
			PipelineState: types.PipelineState{
				History:       history,
				HistoryLoaded: true,
			},
		}
	}

	// 1st zero-history call invokes LLM with MaxCompletionTokens=512 and PromptCacheKey set.
	cm1 := newCM("出差住酒店怎么报销", nil)
	require.Nil(t, plugin.OnEvent(context.Background(), types.QUERY_UNDERSTAND, cm1, func() *PluginError { return nil }))
	require.EqualValues(t, 1, model.calls.Load())
	require.Equal(t, "差旅住宿报销标准是什么", cm1.RewriteQuery)
	require.Equal(t, types.IntentKBSearch, cm1.Intent)
	require.NotNil(t, model.lastOpts)
	require.Equal(t, 512, model.lastOpts.MaxCompletionTokens)
	require.NotEmpty(t, model.lastOpts.PromptCacheKey)

	// 2nd identical zero-history call across a different session hits cache (0 LLM calls).
	cm2 := newCM(" 出差住酒店怎么报销 ", nil)
	cm2.SessionID = "sess-2"
	require.Nil(t, plugin.OnEvent(context.Background(), types.QUERY_UNDERSTAND, cm2, func() *PluginError { return nil }))
	require.EqualValues(t, 1, model.calls.Load(), "second zero-history identical query must hit rewrite cache")
	require.Equal(t, "差旅住宿报销标准是什么", cm2.RewriteQuery)

	// Non-empty history bypasses zero-history rewrite cache.
	cmHist := newCM("出差住酒店怎么报销", []*types.History{{Query: "prev", Answer: "ans"}})
	require.Nil(t, plugin.OnEvent(context.Background(), types.QUERY_UNDERSTAND, cmHist, func() *PluginError { return nil }))
	require.EqualValues(t, 2, model.calls.Load())

	// Non-empty memory background also bypasses zero-history rewrite cache.
	memSvc.bg = "User works in Shenzhen HQ"
	cmMem := newCM("出差住酒店怎么报销", nil)
	require.Nil(t, plugin.OnEvent(context.Background(), types.QUERY_UNDERSTAND, cmMem, func() *PluginError { return nil }))
	require.EqualValues(t, 3, model.calls.Load())
}

func TestRAGSystemPromptStaysConstantAcrossIntentsAndDynamicMemories(t *testing.T) {
	t.Parallel()

	p := &PluginQueryUnderstand{
		config: &config.Config{
			Conversation: &config.ConversationConfig{
				IntentSystemPrompts: map[string]string{
					"follow_up": "Follow-up guidance for this turn only.",
					"summarize": "Summarize guidance for this turn only.",
				},
			},
		},
	}

	cmSearch := &types.ChatManage{
		PipelineRequest: types.PipelineRequest{
			Query:         "年假规定",
			Language:      "zh-CN",
			SummaryConfig: types.SummaryConfig{Prompt: "Unified system instructions"},
		},
		PipelineState: types.PipelineState{
			Intent:       types.IntentKBSearch,
			UserContent:  "年假规定",
			MemoryPrompt: types.WrapMemoryForPrompt("- 员工A在研发部", ""),
		},
	}
	cmFollow := cmSearch.Clone()
	cmFollow.Intent = types.IntentFollowUp
	cmFollow.UserContent = "第二条再展开说说"
	cmFollow.MemoryPrompt = types.WrapMemoryForPrompt("- 员工B在市场部", "")
	require.True(t, applyIntentTurnGuidance(cmFollow, p.config.Conversation.IntentSystemPrompts))

	cmSum := cmSearch.Clone()
	cmSum.Intent = types.IntentSummarize
	cmSum.UserContent = "总结刚才对话"
	cmSum.MemoryPrompt = ""
	require.True(t, applyIntentTurnGuidance(cmSum, p.config.Conversation.IntentSystemPrompts))

	msgsSearch := prepareMessagesWithHistory(cmSearch)
	msgsFollow := prepareMessagesWithHistory(cmFollow)
	msgsSum := prepareMessagesWithHistory(cmSum)

	require.Equal(t, msgsSearch[0].Content, msgsFollow[0].Content, "follow_up must keep messages[0] 100%% byte-identical")
	require.Equal(t, msgsSearch[0].Content, msgsSum[0].Content, "summarize must keep messages[0] 100%% byte-identical")
	require.NotContains(t, msgsSearch[0].Content, "<user_memory>")
	require.Contains(t, msgsSearch[1].Content, "员工A在研发部")
	require.Contains(t, msgsFollow[1].Content, "<turn_guidance>")
	require.Contains(t, msgsFollow[1].Content, "Follow-up guidance")
	require.Contains(t, msgsFollow[1].Content, "员工B在市场部")
	require.Contains(t, msgsSum[1].Content, "Summarize guidance")
}
