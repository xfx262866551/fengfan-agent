package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务171/A67 去模型化：自定义智能体的空 model_id 不再是「未配置」——它意味着
// 跟随公司默认模型与容灾池。此前这里断言「即使请求级模型合法，也要为空的
// agent model_id 报错」；现在空值是合法状态，请求级覆盖正常生效。
func TestResolveChatModelIDCustomAgentEmptyModelUsesOverrideOrFallback(t *testing.T) {
	svc := &sessionService{
		modelService: &stubModelService{
			modelsByID: map[string]*types.Model{
				"builtin-chat": {ID: "builtin-chat", Type: types.ModelTypeKnowledgeQA},
			},
			availableModels: []*types.Model{
				{ID: "system-chat", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
			},
		},
	}
	req := &types.QARequest{
		Session: &types.Session{},
		CustomAgent: &types.CustomAgent{
			ID: "agent-1",
		},
		SummaryModelID: "builtin-chat",
	}

	modelID, _, err := svc.resolveChatModelID(context.Background(), req, nil, nil)

	require.NoError(t, err)
	assert.Equal(t, "builtin-chat", modelID,
		"an empty agent model_id is a legitimate 'follow the default' state, not a config gap")
}

// 任务171/A67：自定义智能体不传请求级模型时，走公司默认对话模型兜底链，
// 与内置智能体同一口径。
func TestResolveChatModelIDCustomAgentFallsBackToWorkspaceDefault(t *testing.T) {
	svc := &sessionService{
		modelService: &stubModelService{
			availableModels: []*types.Model{
				{ID: "chat-first", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
				{
					ID: "chat-default", Type: types.ModelTypeKnowledgeQA,
					Status: types.ModelStatusActive, DefaultFor: []string{"KnowledgeQA"},
				},
			},
		},
	}
	req := &types.QARequest{
		Session:     &types.Session{},
		CustomAgent: &types.CustomAgent{ID: "agent-1", IsBuiltin: false},
	}

	modelID, _, err := svc.resolveChatModelID(context.Background(), req, nil, nil)

	require.NoError(t, err)
	assert.Equal(t, "chat-default", modelID)
}

func TestResolveChatModelIDRejectsUnavailableConfiguredAgentModel(t *testing.T) {
	svc := &sessionService{
		modelService: &stubModelService{modelsByID: map[string]*types.Model{}},
	}
	req := &types.QARequest{
		Session: &types.Session{},
		CustomAgent: &types.CustomAgent{
			ID: "agent-1",
			Config: types.CustomAgentConfig{
				ModelID: "deleted-model",
			},
		},
	}

	modelID, _, err := svc.resolveChatModelID(context.Background(), req, nil, nil)

	require.Error(t, err)
	assert.Empty(t, modelID)
	assert.Contains(t, err.Error(), "unavailable")
}

func TestResolveChatModelIDUsesValidConfiguredAgentModel(t *testing.T) {
	svc := &sessionService{
		modelService: &stubModelService{
			modelsByID: map[string]*types.Model{
				"agent-chat": {
					ID:   "agent-chat",
					Type: types.ModelTypeKnowledgeQA,
				},
			},
		},
	}
	req := &types.QARequest{
		Session: &types.Session{},
		CustomAgent: &types.CustomAgent{
			ID: "agent-1",
			Config: types.CustomAgentConfig{
				ModelID: "agent-chat",
			},
		},
	}

	modelID, _, err := svc.resolveChatModelID(context.Background(), req, nil, nil)

	require.NoError(t, err)
	assert.Equal(t, "agent-chat", modelID)
}

func TestResolveChatModelIDRejectsNonChatSummaryModelOverride(t *testing.T) {
	svc := &sessionService{
		modelService: &stubModelService{
			modelsByID: map[string]*types.Model{
				"agent-chat": {
					ID:   "agent-chat",
					Type: types.ModelTypeKnowledgeQA,
				},
				"rerank-only": {
					ID:   "rerank-only",
					Type: types.ModelTypeRerank,
				},
			},
		},
	}
	req := &types.QARequest{
		Session: &types.Session{},
		CustomAgent: &types.CustomAgent{
			ID: "agent-1",
			Config: types.CustomAgentConfig{
				ModelID: "agent-chat",
			},
		},
		SummaryModelID: "rerank-only",
	}

	modelID, _, err := svc.resolveChatModelID(context.Background(), req, nil, nil)

	require.NoError(t, err)
	assert.Equal(t, "agent-chat", modelID)
}

func TestResolveChatModelIDUsesValidSummaryModelOverride(t *testing.T) {
	svc := &sessionService{
		modelService: &stubModelService{
			modelsByID: map[string]*types.Model{
				"agent-chat": {
					ID:   "agent-chat",
					Type: types.ModelTypeKnowledgeQA,
				},
				"override-chat": {
					ID:   "override-chat",
					Type: types.ModelTypeKnowledgeQA,
				},
			},
		},
	}
	req := &types.QARequest{
		Session: &types.Session{},
		CustomAgent: &types.CustomAgent{
			ID: "agent-1",
			Config: types.CustomAgentConfig{
				ModelID: "agent-chat",
			},
		},
		SummaryModelID: "override-chat",
	}

	modelID, _, err := svc.resolveChatModelID(context.Background(), req, nil, nil)

	require.NoError(t, err)
	assert.Equal(t, "override-chat", modelID)
}

func TestResolveChatModelIDWikiFixerFallsBackToKnowledgeBaseModel(t *testing.T) {
	svc := &sessionService{
		modelService: &stubModelService{
			modelsByID: map[string]*types.Model{
				"wiki-chat": {
					ID:   "wiki-chat",
					Type: types.ModelTypeKnowledgeQA,
				},
			},
		},
		knowledgeBaseService: &fakeAgentKnowledgeBaseService{
			kb: &types.KnowledgeBase{
				ID:             "wiki-kb",
				TenantID:       1,
				SummaryModelID: "wiki-chat",
			},
		},
	}
	req := &types.QARequest{
		Session: &types.Session{},
		CustomAgent: &types.CustomAgent{
			ID:        types.BuiltinWikiFixerID,
			IsBuiltin: true,
		},
	}

	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))
	modelID, _, err := svc.resolveChatModelID(ctx, req, []string{"wiki-kb"}, nil)

	require.NoError(t, err)
	assert.Equal(t, "wiki-chat", modelID)
}

func TestResolveChatModelIDWikiFixerFallsBackToAvailableModel(t *testing.T) {
	svc := &sessionService{
		modelService: &stubModelService{
			availableModels: []*types.Model{
				{
					ID:     "system-chat",
					Type:   types.ModelTypeKnowledgeQA,
					Status: types.ModelStatusActive,
				},
			},
		},
	}
	req := &types.QARequest{
		Session: &types.Session{},
		CustomAgent: &types.CustomAgent{
			ID:        types.BuiltinWikiFixerID,
			IsBuiltin: true,
		},
	}

	modelID, _, err := svc.resolveChatModelID(context.Background(), req, nil, nil)

	require.NoError(t, err)
	assert.Equal(t, "system-chat", modelID)
}

// 任务171/A67 去模型化前，只有内置智能体享受空 model_id 兜底，复用内置 ID 但
// IsBuiltin=false 的存库记录拿不到。现在自定义智能体同样享受——「仅限内置」
// 这条边界本身被任务 171 有意移除，这里改成正反两方向都断言兜底生效，
// 唯一的负对照是没有智能体（nil）。
func TestResolveChatModelIDFallbackCoversBuiltinsAndCustomAgents(t *testing.T) {
	svc := &sessionService{
		modelService: &stubModelService{
			availableModels: []*types.Model{
				{ID: "system-chat", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
			},
		},
	}
	assistant := &types.QARequest{
		Session:     &types.Session{},
		CustomAgent: &types.CustomAgent{ID: types.BuiltinWeKnoraAssistantID, IsBuiltin: true},
	}
	modelID, _, err := svc.resolveChatModelID(context.Background(), assistant, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, "system-chat", modelID)

	stored := &types.QARequest{
		Session:     &types.Session{},
		CustomAgent: &types.CustomAgent{ID: types.BuiltinWeKnoraAssistantID},
	}
	modelID, _, err = svc.resolveChatModelID(context.Background(), stored, nil, nil)
	require.NoError(t, err, "a stored record reusing a builtin ID is a custom agent and now gets the fallback too")
	assert.Equal(t, "system-chat", modelID)

	custom := &types.QARequest{
		Session:     &types.Session{},
		CustomAgent: &types.CustomAgent{ID: "agent-1"},
	}
	modelID, _, err = svc.resolveChatModelID(context.Background(), custom, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, "system-chat", modelID)

	// 唯一负对照：没有智能体就无从谈模型。
	_, _, err = svc.resolveChatModelID(context.Background(), &types.QARequest{Session: &types.Session{}}, nil, nil)
	require.NoError(t, err, "a plain quick-answer request has no agent and needs no agent model")
}

// A shared agent executes in its owner's workspace; the override would pick
// any of the owner's models there, so the configured model is used instead.
func TestResolveChatModelIDIgnoresOverrideForSharedAgents(t *testing.T) {
	svc := &sessionService{
		modelService: &stubModelService{
			modelsByID: map[string]*types.Model{
				"agent-chat":        {ID: "agent-chat", Type: types.ModelTypeKnowledgeQA},
				"owner-other-model": {ID: "owner-other-model", Type: types.ModelTypeKnowledgeQA},
			},
		},
	}
	req := &types.QARequest{
		Session: &types.Session{},
		CustomAgent: &types.CustomAgent{
			ID:     "agent-1",
			Config: types.CustomAgentConfig{ModelID: "agent-chat"},
		},
		SummaryModelID:      "owner-other-model",
		SharedAgentReadOnly: true,
	}

	modelID, _, err := svc.resolveChatModelID(context.Background(), req, nil, nil)

	require.NoError(t, err)
	assert.Equal(t, "agent-chat", modelID)
}

// 任务83/A64⑦：内置智能体是开箱即用入口。部门成员选「智能推理」时，
// config 里没有 model_id，必须按 DefaultFor → is_default → 第一个可用
// 兜底，而不是直接报错。
func TestResolveChatModelIDBuiltinAgentFallsBackToWorkspaceDefault(t *testing.T) {
	svc := &sessionService{
		modelService: &stubModelService{
			availableModels: []*types.Model{
				{ID: "chat-first", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
				{
					ID: "chat-default", Type: types.ModelTypeKnowledgeQA,
					Status: types.ModelStatusActive, DefaultFor: []string{"KnowledgeQA"},
				},
			},
		},
	}
	req := &types.QARequest{
		Session:     &types.Session{},
		CustomAgent: &types.CustomAgent{ID: types.BuiltinSmartReasoningID, IsBuiltin: true},
	}

	modelID, _, err := svc.resolveChatModelID(context.Background(), req, nil, nil)

	require.NoError(t, err)
	assert.Equal(t, "chat-default", modelID)
}

// 兜底链也拿不到模型（例如公司把模型全删了）时，报「请联系管理员配置模型」，
// 而不是空模型继续跑或空指针。
func TestResolveChatModelIDBuiltinAgentWithoutModelsReportsAdminHint(t *testing.T) {
	svc := &sessionService{modelService: &stubModelService{}}
	req := &types.QARequest{
		Session:     &types.Session{},
		CustomAgent: &types.CustomAgent{ID: types.BuiltinSmartReasoningID, IsBuiltin: true},
	}

	modelID, _, err := svc.resolveChatModelID(context.Background(), req, nil, nil)

	require.Error(t, err)
	assert.Empty(t, modelID)
	assert.Contains(t, err.Error(), "请联系管理员配置模型")
}

// Quick-answer mode follows the same rule as agent mode: the request switch
// only opts a turn in and cannot enable search the agent turns off.
func TestResolveWebSearchEnabled(t *testing.T) {
	agent := func(enabled bool) *types.CustomAgent {
		return &types.CustomAgent{Config: types.CustomAgentConfig{WebSearchEnabled: enabled}}
	}
	assert.False(t, resolveWebSearchEnabled(&types.QARequest{CustomAgent: agent(false), WebSearchEnabled: true}))
	assert.False(t, resolveWebSearchEnabled(&types.QARequest{CustomAgent: agent(true), WebSearchEnabled: false}))
	assert.True(t, resolveWebSearchEnabled(&types.QARequest{CustomAgent: agent(true), WebSearchEnabled: true}))
	assert.True(t, resolveWebSearchEnabled(&types.QARequest{WebSearchEnabled: true}), "no agent keeps the switch")
}
