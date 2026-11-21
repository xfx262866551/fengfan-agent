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

// 负对照：自定义智能体的空 model_id 是用户显式缺口，仍须报错，不能放宽。
func TestUsesWorkspaceModelFallbackRejectsCustomAgents(t *testing.T) {
	assert.False(t, UsesWorkspaceModelFallback(&CustomAgent{ID: "agent-1"}))
	assert.False(t, UsesWorkspaceModelFallback(&CustomAgent{ID: "agent-1", IsBuiltin: false}))
	assert.False(t, UsesWorkspaceModelFallback(nil))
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
