package agent

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// TestAgentMemoryLandsInRuntimeContextNotSystemPrompt verifies that per-turn
// dynamically recalled memories are placed in the current user turn's
// <runtime_context> instead of messages[0], so the system prompt prefix stays
// byte-identical across turns and queries.
func TestAgentMemoryLandsInRuntimeContextNotSystemPrompt(t *testing.T) {
	engineA := newTestEngine(t, nil)
	engineA.SetMemoryPrompt(types.WrapMemoryForPrompt("Preferences:\n- 回答请用中文", ""))

	engineB := newTestEngine(t, nil)
	engineB.SetMemoryPrompt(types.WrapMemoryForPrompt("Preferences:\n- Answer in English with tables", ""))

	sysA := engineA.buildSystemPrompt(t.Context())
	sysB := engineB.buildSystemPrompt(t.Context())
	require.Equal(t, sysA, sysB, "system prompt must remain 100% byte-identical across different per-query memories")
	require.NotContains(t, sysA, "<user_memory>")
	require.NotContains(t, sysA, "回答请用中文")

	history := []chat.Message{
		{Role: "user", Content: "上一轮的问题"},
		{Role: "assistant", Content: "上一轮的回答"},
	}
	messages := engineA.buildMessagesWithLLMContext(sysA, "这一轮的问题", "test-session", history, nil)
	require.Len(t, messages, 4)
	require.Equal(t, "system", messages[0].Role)
	require.NotContains(t, messages[0].Content, "<user_memory>")
	for i := 1; i < len(messages)-1; i++ {
		require.NotContains(t, messages[i].Content, "<user_memory>")
	}
	last := messages[len(messages)-1]
	require.Equal(t, "user", last.Role)
	require.Contains(t, last.Content, "<runtime_context scope=\"this_turn\">")
	require.Contains(t, last.Content, "<user_memory>")
	require.Contains(t, last.Content, "回答请用中文")
}

func TestAgentWithoutMemoryPromptIsUnchanged(t *testing.T) {
	engine := newTestEngine(t, nil)
	require.NotContains(t, engine.buildSystemPrompt(t.Context()), "<user_memory>")
}
