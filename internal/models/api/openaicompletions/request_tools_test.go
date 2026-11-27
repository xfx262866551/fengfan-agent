package openaicompletions

import (
	"encoding/json"
	"testing"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/stretchr/testify/require"
)

// toolChoiceNoneOpts carries one tool with tool_choice:"none": the caller is
// telling the model to finish the turn without calling anything.
var toolChoiceNoneOpts = &api.Options{
	Tools: []api.Tool{{Type: "function", Function: api.FunctionDef{
		Name: "search", Description: "d", Parameters: json.RawMessage(`{"type":"object","properties":{}}`),
	}}},
	ToolChoice: "none",
}

// TestApplyTools_ToolChoiceNoneKeepsToolsForVendorsThatAcceptIt pins the
// KV-cache contract: vendors whose dialect accepts tool_choice:"none"
// (OpenAI/DeepSeek/Anthropic-style baselines) keep both fields, so the
// request prefix stays aligned with tool-using turns.
func TestApplyTools_ToolChoiceNoneKeepsToolsForVendorsThatAcceptIt(t *testing.T) {
	t.Parallel()

	c := newClient(t, nil) // DefaultOpenAICompletions accepts "none"
	body := bodyJSON(t, c, conversation, toolChoiceNoneOpts, false)
	require.Contains(t, body, "tools")
	require.Contains(t, body, "tool_choice")
	require.Equal(t, "none", body["tool_choice"])
	tools, ok := body["tools"].([]any)
	require.True(t, ok)
	require.Len(t, tools, 1)
}

// TestApplyTools_ToolChoiceNoneOmitsToolsForZhipuAndMimo pins the P1 fix:
// Zhipu/Mimo accept only tool_choice:"auto", so sending tools without a way
// to say "none" risks a forced tool call or a hard 4xx on a turn that must
// end without tools. The tools are withheld entirely and the model answers
// terminally; no tool_choice leaks either.
func TestApplyTools_ToolChoiceNoneOmitsToolsForZhipuAndMimo(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		mutate func(*Config)
	}{
		{
			name: "zhipu",
			mutate: func(c *Config) {
				c.Settings.ToolChoiceModes = []string{"auto"}
			},
		},
		{
			name: "mimo",
			mutate: func(c *Config) {
				c.Settings.ToolChoiceModes = []string{"auto"}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := newClient(t, tc.mutate)
			require.False(t, c.cfg.Settings.AllowsToolChoice("none"))
			body := bodyJSON(t, c, conversation, toolChoiceNoneOpts, false)
			require.NotContains(t, body, "tools",
				"vendor without tool_choice:none must not receive bare tools")
			require.NotContains(t, body, "tool_choice")
			// parallel_tool_calls is meaningless without tools.
			require.NotContains(t, body, "parallel_tool_calls")
		})
	}
}

// TestApplyTools_NamedFunctionChoiceStillEmitsTools pins that only the
// "none" mode is gated: a named-function tool_choice still emits tools.
func TestApplyTools_NamedFunctionChoiceStillEmitsTools(t *testing.T) {
	t.Parallel()

	c := newClient(t, func(c *Config) {
		c.Settings.ToolChoiceModes = []string{"auto"}
	})
	opts := &api.Options{
		Tools:      toolChoiceNoneOpts.Tools,
		ToolChoice: "search",
	}
	body := bodyJSON(t, c, conversation, opts, false)
	// "function" mode is also not allowed for this vendor, so the tools stay
	// but the specific choice is dropped — same shape as before this change.
	require.Contains(t, body, "tools")
	require.NotContains(t, body, "tool_choice")
}
