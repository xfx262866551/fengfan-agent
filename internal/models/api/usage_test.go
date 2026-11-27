package api

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAIUsage_ParsesDashScopeCacheCreationDetails(t *testing.T) {
	t.Parallel()

	raw := `{
		"prompt_tokens": 2000,
		"completion_tokens": 300,
		"total_tokens": 2300,
		"prompt_tokens_details": {
			"cached_tokens": 1200,
			"cache_creation_input_tokens": 500,
			"cache_creation": {
				"ephemeral_5m_input_tokens": 300,
				"ephemeral_1h_input_tokens": 200
			}
		}
	}`
	var u OpenAIUsage
	require.NoError(t, json.Unmarshal([]byte(raw), &u))
	got := u.ToTokenUsage(true)
	require.Equal(t, 2000, got.PromptTokens)
	require.Equal(t, 1200, got.CacheReadTokens)
	require.Equal(t, 500, got.CacheWriteTokens)

	// When cache_creation_input_tokens is omitted, sum ephemeral_5m + ephemeral_1h.
	rawEphemeralOnly := `{
		"prompt_tokens": 1000,
		"completion_tokens": 100,
		"prompt_tokens_details": {
			"cache_creation": {
				"ephemeral_5m_input_tokens": 400,
				"ephemeral_1h_input_tokens": 150
			}
		}
	}`
	var u2 OpenAIUsage
	require.NoError(t, json.Unmarshal([]byte(rawEphemeralOnly), &u2))
	got2 := u2.ToTokenUsage(true)
	require.Equal(t, 0, got2.CacheReadTokens)
	require.Equal(t, 550, got2.CacheWriteTokens)
}
