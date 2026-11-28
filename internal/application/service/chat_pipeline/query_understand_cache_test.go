package chatpipeline

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

type recordingRewriteChat struct {
	calls     atomic.Int32
	modelID   string
	lastOpts  *chat.ChatOptions
	response  string
	responses []string
	// chatHook, when set, runs inside Chat: the singleflight test uses it to
	// park the leader inside the loader and observe concurrent entry.
	chatHook func()
}

func (c *recordingRewriteChat) GetModelName() string { return "test-rewrite-model" }
func (c *recordingRewriteChat) GetModelID() string   { return c.modelID }
func (c *recordingRewriteChat) Chat(
	_ context.Context, _ []chat.Message, opts *chat.ChatOptions,
) (*types.ChatResponse, error) {
	idx := int(c.calls.Add(1)) - 1
	c.lastOpts = opts
	if c.chatHook != nil {
		c.chatHook()
	}
	content := c.response
	if len(c.responses) > 0 {
		if idx >= len(c.responses) {
			idx = len(c.responses) - 1
		}
		content = c.responses[idx]
	}
	return &types.ChatResponse{Content: content, FinishReason: "stop"}, nil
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

func TestBuildRewriteCacheKey_IsolatesTenantsAndTemplates(t *testing.T) {
	t.Parallel()

	base := buildRewriteCacheKey(1, "model-1", "zh-CN", "fp-1", "default template", "出差住宿报销标准", "2026-11-28")
	require.NotEmpty(t, base)

	// 跨租户：同 model/query/模板，租户不同绝不撞键。
	require.NotEqual(t, base, buildRewriteCacheKey(2, "model-1", "zh-CN", "fp-1",
		"default template", "出差住宿报销标准", "2026-11-28"))

	// 自定义 RewritePromptUser：模板不同绝不撞键（A 模板"改写成英文"不能
	// 命中 B 模板"改写成日语"的缓存条目）。
	require.NotEqual(t, base, buildRewriteCacheKey(1, "model-1", "zh-CN", "fp-1",
		"Rewrite the query in English", "出差住宿报销标准", "2026-11-28"))

	// 当前日期：相对日期问句在午夜前后不得跨天复用同一条改写。
	require.NotEqual(t, base, buildRewriteCacheKey(1, "model-1", "zh-CN", "fp-1",
		"default template", "出差住宿报销标准", "2026-11-29"))

	// 空模型或空 query 保持禁缓存语义。
	require.Empty(t, buildRewriteCacheKey(1, "", "zh-CN", "fp-1", "t", "q", "2026-11-28"))
	require.Empty(t, buildRewriteCacheKey(1, "model-1", "zh-CN", "fp-1", "t", "   ", "2026-11-28"))
}

// TestPluginQueryUnderstand_CacheIsolatesTenantAndTemplate pins the P0 fix at
// the plugin level: on ONE shared PluginQueryUnderstand instance (shared cache),
// two tenants with the same query, or one agent overriding RewritePromptUser,
// must each miss the cache instead of reusing another's entry.
func TestPluginQueryUnderstand_CacheIsolatesTenantAndTemplate(t *testing.T) {
	t.Parallel()

	model := &recordingRewriteChat{
		modelID: "chat-model-1",
		responses: []string{
			`{"rewrite_query":"tenant-one-rewrite","intent":"kb_search"}`,
			`{"rewrite_query":"tenant-two-rewrite","intent":"kb_search"}`,
			`{"rewrite_query":"custom-template-rewrite","intent":"kb_search"}`,
		},
	}
	plugin := &PluginQueryUnderstand{
		modelService:  &rewriteModelSvc{model: model},
		memoryService: &backgroundMemorySvc{},
		config: &config.Config{
			Conversation: &config.ConversationConfig{
				RewritePromptSystem: "Rewrite rules system prompt",
				RewritePromptUser:   "Default rewrite template. Query: {{query}}",
				IntentSystemPrompts: map[string]string{},
			},
		},
	}

	newCM := func(tenant uint64, customTemplate string) *types.ChatManage {
		return &types.ChatManage{
			PipelineRequest: types.PipelineRequest{
				TenantID:          tenant,
				SessionID:         "sess-tenant-" + customTemplate,
				ChatModelID:       "chat-model-1",
				Query:             "出差住宿怎么报销",
				EnableRewrite:     true,
				Language:          "zh-CN",
				RewritePromptUser: customTemplate,
			},
		}
	}

	// 1. 租户 1 首次请求：写入共享缓存。
	cmTenant1 := newCM(1, "")
	require.Nil(t, plugin.OnEvent(context.Background(), types.QUERY_UNDERSTAND, cmTenant1, func() *PluginError { return nil }))
	require.EqualValues(t, 1, model.calls.Load())
	require.Equal(t, "tenant-one-rewrite", cmTenant1.RewriteQuery)

	// 2. 同一共享缓存实例下，租户 2 同问句：绝不得命中租户 1 的条目。
	cmTenant2 := newCM(2, "")
	require.Nil(t, plugin.OnEvent(context.Background(), types.QUERY_UNDERSTAND, cmTenant2, func() *PluginError { return nil }))
	require.EqualValues(t, 2, model.calls.Load(), "different tenant must not reuse tenant 1's cache entry on shared plugin")
	require.Equal(t, "tenant-two-rewrite", cmTenant2.RewriteQuery)

	// 3. 同租户但自定义 RewritePromptUser（在同一共享缓存实例上）：绝不得命中默认模板条目。
	cmCustom := newCM(1, "Custom rewrite rules for this agent")
	require.Nil(t, plugin.OnEvent(context.Background(), types.QUERY_UNDERSTAND, cmCustom, func() *PluginError { return nil }))
	require.EqualValues(t, 3, model.calls.Load(), "custom RewritePromptUser must not reuse default template's cache entry")
	require.Equal(t, "custom-template-rewrite", cmCustom.RewriteQuery)

	// 4. 同租户同模板的第二个会话在同一个共享缓存实例上必须命中（calls 仍为 3）。
	cmSame := newCM(1, "Custom rewrite rules for this agent")
	cmSame.SessionID = "sess-other"
	require.Nil(t, plugin.OnEvent(context.Background(), types.QUERY_UNDERSTAND, cmSame, func() *PluginError { return nil }))
	require.EqualValues(t, 3, model.calls.Load(), "same tenant and template across sessions must hit shared cache")
	require.Equal(t, "custom-template-rewrite", cmSame.RewriteQuery)
}

// TestPluginQueryUnderstand_RewriteCacheSingleflight pins the singleflight
// contract: concurrent zero-history requests for the same key share one LLM
// call instead of stampeding the model.
func TestPluginQueryUnderstand_RewriteCacheSingleflight(t *testing.T) {
	t.Parallel()

	model := &recordingRewriteChat{
		modelID:  "chat-model-1",
		response: `{"rewrite_query":"single-flight rewrite","intent":"kb_search"}`,
	}
	entered := make(chan struct{})
	release := make(chan struct{})
	// 记录并发进入 loader 的峰值：单飞要求同时最多 1 个。
	var concurrent, peak atomic.Int32
	model.chatHook = func() {
		cur := concurrent.Add(1)
		for {
			old := peak.Load()
			if cur <= old || peak.CompareAndSwap(old, cur) {
				break
			}
		}
		close(entered)
		<-release
		concurrent.Add(-1)
	}
	plugin := &PluginQueryUnderstand{
		modelService:  &rewriteModelSvc{model: model},
		memoryService: &backgroundMemorySvc{},
		config: &config.Config{
			Conversation: &config.ConversationConfig{
				RewritePromptSystem: "Rewrite rules system prompt",
				RewritePromptUser:   "Default rewrite template. Query: {{query}}",
				IntentSystemPrompts: map[string]string{},
			},
		},
	}

	const workers = 8
	var wg sync.WaitGroup
	var badRewrites atomic.Int32
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cm := &types.ChatManage{
				PipelineRequest: types.PipelineRequest{
					TenantID:      7,
					SessionID:     "sess-concurrent",
					ChatModelID:   "chat-model-1",
					Query:         "出差住宿怎么报销",
					EnableRewrite: true,
					Language:      "zh-CN",
				},
			}
			if err := plugin.OnEvent(context.Background(), types.QUERY_UNDERSTAND, cm, func() *PluginError { return nil }); err != nil {
				badRewrites.Add(1)
				return
			}
			if cm.RewriteQuery != "single-flight rewrite" {
				badRewrites.Add(1)
			}
		}()
	}

	// 等领跑者进入 loader，放行前其余请求都应已挂起在单飞等待上。
	<-entered
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()

	require.EqualValues(t, 1, model.calls.Load(), "same-key concurrent requests must deduplicate into one LLM call")
	require.EqualValues(t, 1, peak.Load(), "only one goroutine may execute the loader at a time")
	require.EqualValues(t, 0, badRewrites.Load())
}

// TestPluginQueryUnderstand_UnparseableRewriteIsNotCached pins: a model reply
// the parser cannot recover is a failed load — never cached, never applied.
func TestPluginQueryUnderstand_UnparseableRewriteIsNotCached(t *testing.T) {
	t.Parallel()

	responses := []string{"", "   ", "not json at all"}
	for _, bad := range responses {
		model := &recordingRewriteChat{modelID: "chat-model-1", response: bad}
		plugin := &PluginQueryUnderstand{
			modelService:  &rewriteModelSvc{model: model},
			memoryService: &backgroundMemorySvc{},
			config: &config.Config{
				Conversation: &config.ConversationConfig{
					RewritePromptSystem: "Rewrite rules system prompt",
					RewritePromptUser:   "Default rewrite template. Query: {{query}}",
					IntentSystemPrompts: map[string]string{},
				},
			},
		}
		cm := &types.ChatManage{
			PipelineRequest: types.PipelineRequest{
				TenantID:      9,
				SessionID:     "sess-unparseable",
				ChatModelID:   "chat-model-1",
				Query:         "出差住宿怎么报销",
				EnableRewrite: true,
				Language:      "zh-CN",
			},
		}
		require.Nil(t, plugin.OnEvent(context.Background(), types.QUERY_UNDERSTAND, cm, func() *PluginError { return nil }))
		require.Equal(t, "出差住宿怎么报销", cm.RewriteQuery, "unparseable reply must keep the original query")
		require.Empty(t, plugin.ensureRewriteCache().Len(), "unparseable reply must not be cached")

		// 同键再请求：重新真实调用，而不是命中坏条目。
		cm2 := &types.ChatManage{
			PipelineRequest: types.PipelineRequest{
				TenantID:      9,
				SessionID:     "sess-unparseable-2",
				ChatModelID:   "chat-model-1",
				Query:         "出差住宿怎么报销",
				EnableRewrite: true,
				Language:      "zh-CN",
			},
		}
		require.Nil(t, plugin.OnEvent(context.Background(), types.QUERY_UNDERSTAND, cm2, func() *PluginError { return nil }))
		require.EqualValues(t, 2, model.calls.Load())
	}
}

// TestParseRewriteOutput_TruncatedReplySalvage pins the chatManage-free parser
// used by the singleflight loader, including truncated-reply salvage.
func TestParseRewriteOutput_TruncatedReplySalvage(t *testing.T) {
	t.Parallel()

	good, ok := parseRewriteOutput(`{"rewrite_query":"改写后的问句","intent":"kb_search"}`)
	require.True(t, ok)
	require.Equal(t, "改写后的问句", good.RewriteQuery)
	require.Equal(t, types.IntentKBSearch, good.Intent)

	// 截断回复：rewrite 字段被切断则整体丢弃，不产生半截改写。
	cut, ok := parseRewriteOutput(`{"rewrite_query":"改写一半没写完`)
	require.False(t, ok)
	require.Empty(t, cut.RewriteQuery)

	_, ok = parseRewriteOutput("")
	require.False(t, ok)
}

func TestPluginQueryUnderstand_ModelErrorPropagatesThroughCache(t *testing.T) {
	t.Parallel()

	model := &failingRewriteChat{err: errors.New("upstream 500")}
	plugin := &PluginQueryUnderstand{
		modelService:  &rewriteModelSvc{model: model},
		memoryService: &backgroundMemorySvc{},
		config: &config.Config{
			Conversation: &config.ConversationConfig{
				RewritePromptSystem: "Rewrite rules system prompt",
				RewritePromptUser:   "Default rewrite template. Query: {{query}}",
				IntentSystemPrompts: map[string]string{},
			},
		},
	}
	cm := &types.ChatManage{
		PipelineRequest: types.PipelineRequest{
			TenantID:      3,
			SessionID:     "sess-error",
			ChatModelID:   "chat-model-1",
			Query:         "出差住宿怎么报销",
			EnableRewrite: true,
			Language:      "zh-CN",
		},
	}
	require.Nil(t, plugin.OnEvent(context.Background(), types.QUERY_UNDERSTAND, cm, func() *PluginError { return nil }))
	require.Equal(t, "出差住宿怎么报销", cm.RewriteQuery)
	require.Empty(t, plugin.ensureRewriteCache().Len(), "failed loads must not be cached")
	require.EqualValues(t, 1, model.calls.Load())
}

// failingRewriteChat reports a model-side error on every call.
type failingRewriteChat struct {
	err   error
	calls atomic.Int32
}

func (c *failingRewriteChat) GetModelName() string { return "failing-rewrite-model" }
func (c *failingRewriteChat) GetModelID() string   { return "chat-model-1" }
func (c *failingRewriteChat) Chat(
	_ context.Context, _ []chat.Message, _ *chat.ChatOptions,
) (*types.ChatResponse, error) {
	c.calls.Add(1)
	return nil, c.err
}
func (c *failingRewriteChat) ChatStream(
	context.Context, []chat.Message, *chat.ChatOptions,
) (<-chan types.StreamResponse, error) {
	return nil, nil
}
