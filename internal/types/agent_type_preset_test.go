package types_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestAgentTypePresetsConfigLoadsSkillsAndExplicitBooleans(t *testing.T) {
	configDir := filepath.Join("..", "..", "config")
	require.NoError(t, types.LoadAgentTypePresetsConfig(configDir))

	presets := types.ListAgentTypePresetsWithContext(context.Background())
	require.NotEmpty(t, presets)

	byID := make(map[string]types.AgentTypePresetEntry, len(presets))
	for _, p := range presets {
		byID[p.ID] = p
		if p.Config != nil && len(p.Config.AllowedTools) > 0 {
			check := tools.CheckAllowedTools(nil, p.Config.AllowedTools)
			require.Empty(t, check.Rejected, "preset %s has rejected tools: %v", p.ID, check.Rejected)
		}
	}

	jobIDs := []string{
		"job-legal",
		"job-hr",
		"job-finance",
		"job-admin",
		"job-marketing",
		"job-support",
	}
	for _, id := range jobIDs {
		p, ok := byID[id]
		require.True(t, ok, "missing job preset %s", id)
		require.NotNil(t, p.Config, "preset %s config must not be nil", id)
		require.Equal(t, "all", p.Config.SkillsSelectionMode, "preset %s must preserve skills_selection_mode=all", id)
	}

	legal := byID["job-legal"]
	raw, err := json.Marshal(legal.Config)
	require.NoError(t, err)
	jsonStr := string(raw)
	require.Contains(t, jsonStr, `"faq_priority_enabled":false`, "job-legal must preserve explicit false")
	require.Contains(t, jsonStr, `"retain_retrieval_history":false`, "job-legal must preserve explicit false")
	require.Contains(t, jsonStr, `"skills_selection_mode":"all"`)
}
