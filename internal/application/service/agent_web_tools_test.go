package service

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// web_fetch follows the runtime switch alone (it falls back to the local page
// reader); web_search additionally needs a resolvable provider.
func TestAgentWebToolsFollowRuntimeSwitch(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		enabled               bool
		svc                   *agentService
		wantSearch, wantFetch bool
	}{
		{name: "off", enabled: false, svc: &agentService{}},
		{name: "on without provider", enabled: true, svc: &agentService{}, wantFetch: true},
		{
			name: "on with provider", enabled: true,
			svc:        &agentService{webSearchService: &agentWebSearchResolver{}},
			wantSearch: true, wantFetch: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			registry := tools.NewToolRegistry()
			config := &types.AgentConfig{
				AllowedTools: []string{tools.ToolWebSearch, tools.ToolWebFetch}, WebSearchEnabled: tc.enabled,
			}
			require.NoError(t, tc.svc.registerTools(t.Context(), registry, config, nil, nil, "web-session"))
			_, err := registry.GetTool(tools.ToolWebSearch)
			assert.Equal(t, tc.wantSearch, err == nil, tools.ToolWebSearch)
			_, err = registry.GetTool(tools.ToolWebFetch)
			assert.Equal(t, tc.wantFetch, err == nil, tools.ToolWebFetch)
			assert.NotContains(t, registry.ListTools(), tools.ToolSearchKnowledge)
			assert.NotContains(t, registry.ListTools(), tools.ToolReadDocument)
		})
	}
}
