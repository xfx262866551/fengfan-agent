package types

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// 任务83/A64⑦：内置智能体是产品开箱即用的入口。公司配好模型后，
// 它们没有自己的 model_id 也必须能跑，因此享受工作区默认模型兜底。
func TestUsesWorkspaceModelFallbackCoversEveryBuiltinAgent(t *testing.T) {
	for _, id := range []string{
		BuiltinQuickAnswerID,
		BuiltinSmartReasoningID,
		BuiltinDeepResearcherID,
		BuiltinDataAnalystID,
		BuiltinKnowledgeGraphExpertID,
		BuiltinDocumentAssistantID,
		BuiltinWikiResearcherID,
		BuiltinWikiFixerID,
		BuiltinWeKnoraAssistantID,
	} {
		agent := &CustomAgent{ID: id, IsBuiltin: true}
		assert.True(t, UsesWorkspaceModelFallback(agent),
			"built-in agent %s must inherit workspace model defaults", id)
	}
}

// 任务171/A67「去模型化」：自定义智能体同样享受工作区默认模型兜底。
// 模型自任务147 起已收归公司统一配置并带容灾池，要求每个自建智能体手选
// 对话/重排/VLM/ASR 模型既选不动也不会选；空 model_id 的语义从「用户显式
// 缺口」变成「跟随公司默认」。
//
// 保留的负对照只有 nil：没有智能体就无从谈模型。
func TestUsesWorkspaceModelFallbackCoversCustomAgents(t *testing.T) {
	assert.True(t, UsesWorkspaceModelFallback(&CustomAgent{ID: "agent-1"}),
		"custom agent must inherit workspace model defaults (任务171/A67)")
	assert.True(t, UsesWorkspaceModelFallback(&CustomAgent{ID: "agent-1", IsBuiltin: false}))
	assert.False(t, UsesWorkspaceModelFallback(nil))
}

// 任务171/A67：显式钉了模型 ID 的自定义智能体不走「空值兜底」语义——
// 那条路由仍由 resolveChatModelID 的显式模型校验负责（模型不可用即报错），
// 与本函数无关。这里确认的是「有智能体就有资格回退」，与 IsBuiltin 脱钩。
func TestUsesWorkspaceModelFallbackIsIndependentOfBuiltinFlag(t *testing.T) {
	assert.True(t, UsesWorkspaceModelFallback(&CustomAgent{ID: "a", IsBuiltin: true}))
	assert.True(t, UsesWorkspaceModelFallback(&CustomAgent{ID: "a", IsBuiltin: false}))
}

// 任务171/A67：可见性白名单与归一。
func TestAgentVisibilityWhitelistAndNormalization(t *testing.T) {
	assert.True(t, IsValidAgentVisibility(AgentVisibilityPrivate))
	assert.True(t, IsValidAgentVisibility(AgentVisibilityDepartment))
	assert.False(t, IsValidAgentVisibility(""))
	assert.False(t, IsValidAgentVisibility("PUBLIC"))
	assert.False(t, IsValidAgentVisibility("private "))

	assert.Equal(t, DefaultAgentVisibility, NormalizeAgentVisibility(""))
	assert.Equal(t, DefaultAgentVisibility, NormalizeAgentVisibility("   "))
	assert.Equal(t, AgentVisibilityPrivate, NormalizeAgentVisibility("private"))
	assert.Equal(t, AgentVisibilityDepartment, NormalizeAgentVisibility("department"))
	// 非法值原样返回，让调用方能 400 而不是静默改成别的可见性。
	assert.Equal(t, "team", NormalizeAgentVisibility("team"))
	assert.Equal(t, DefaultAgentVisibility, AgentVisibilityDepartment)
}

// 任务171/A67：IsPrivateHiddenFrom 的三条件与 Builtin/CreatedBy 例外。
func TestCustomAgentIsPrivateHiddenFrom(t *testing.T) {
	const other = "user-other"

	private := &CustomAgent{ID: "a", Visibility: AgentVisibilityPrivate, CreatedBy: "user-me"}
	assert.False(t, private.IsPrivateHiddenFrom("user-me"), "creator always sees their own private agent")
	assert.True(t, private.IsPrivateHiddenFrom(other), "another member must not see a private agent")
	assert.True(t, private.IsPrivateHiddenFrom(""), "an anonymous caller must not see a private agent")

	dept := &CustomAgent{ID: "b", Visibility: AgentVisibilityDepartment, CreatedBy: "user-me"}
	assert.False(t, dept.IsPrivateHiddenFrom(other), "department agents stay workspace-visible")

	builtin := &CustomAgent{ID: BuiltinQuickAnswerID, IsBuiltin: true, Visibility: AgentVisibilityPrivate}
	assert.False(t, builtin.IsPrivateHiddenFrom(other), "built-ins ignore visibility")

	// CreatedBy == "" 是 X-API-Key/系统路径的租户级资产：藏起来会让所有人都够不到。
	tenantOwned := &CustomAgent{ID: "c", Visibility: AgentVisibilityPrivate, CreatedBy: ""}
	assert.False(t, tenantOwned.IsPrivateHiddenFrom(other))

	assert.False(t, (*CustomAgent)(nil).IsPrivateHiddenFrom(other))
}

// 任务171/A67：模型覆盖字段的清空与探测必须覆盖全部五类模型 ID
// （含 question_suggestions.follow_ups.model_id）。
func TestAgentModelOverridesClearAndDetect(t *testing.T) {
	cfg := CustomAgentConfig{
		ModelID:                "m1",
		RerankModelID:          "m2",
		VLMModelID:             "m3",
		ASRModelID:             "m4",
		QueryUnderstandModelID: "m5",
		QuestionSuggestions: &QuestionSuggestionConfig{
			FollowUps: FollowUpSuggestionConfig{ModelID: "m6"},
		},
	}
	assert.True(t, cfg.HasAgentModelOverrides())

	cfg.ClearAgentModelOverrides()
	assert.False(t, cfg.HasAgentModelOverrides())
	assert.Empty(t, cfg.ModelID)
	assert.Empty(t, cfg.RerankModelID)
	assert.Empty(t, cfg.VLMModelID)
	assert.Empty(t, cfg.ASRModelID)
	assert.Empty(t, cfg.QueryUnderstandModelID)
	require := assert.New(t)
	require.NotNil(cfg.QuestionSuggestions)
	require.Empty(cfg.QuestionSuggestions.FollowUps.ModelID)

	var empty CustomAgentConfig
	assert.False(t, empty.HasAgentModelOverrides())
	empty.ClearAgentModelOverrides() // 不得 panic
	assert.False(t, empty.HasAgentModelOverrides())
}

// 任务171/A67：EnsureDefaults 归一可见性——空值落到默认（department），
// 合法值保持不变，与内置/自定义、新建/存量无关。
func TestEnsureDefaultsNormalizesVisibility(t *testing.T) {
	empty := &CustomAgent{ID: "a"}
	empty.EnsureDefaults()
	assert.Equal(t, DefaultAgentVisibility, empty.Visibility)

	kept := &CustomAgent{ID: "b", Visibility: AgentVisibilityPrivate}
	kept.EnsureDefaults()
	assert.Equal(t, AgentVisibilityPrivate, kept.Visibility)

	builtin := &CustomAgent{ID: BuiltinQuickAnswerID, IsBuiltin: true, Visibility: ""}
	builtin.EnsureDefaults()
	assert.Equal(t, DefaultAgentVisibility, builtin.Visibility)
}

// 任务120/A67：EnsureDefaults 对内置智能推理（builtin-smart-reasoning）空 SkillsSelectionMode 兜底 "all"，
// 但显式设为 "none" 或自定义智能体不得被改写。
func TestBuiltinSmartReasoningDefaultsToAllSkills(t *testing.T) {
	builtin := &CustomAgent{ID: BuiltinSmartReasoningID, IsBuiltin: true}
	builtin.EnsureDefaults()
	assert.Equal(t, "all", builtin.Config.SkillsSelectionMode)

	explicitNone := &CustomAgent{
		ID:        BuiltinSmartReasoningID,
		IsBuiltin: true,
		Config:    CustomAgentConfig{SkillsSelectionMode: "none"},
	}
	explicitNone.EnsureDefaults()
	assert.Equal(t, "none", explicitNone.Config.SkillsSelectionMode)

	custom := &CustomAgent{ID: "custom-1", IsBuiltin: false}
	custom.EnsureDefaults()
	assert.Equal(t, "", custom.Config.SkillsSelectionMode)
}
