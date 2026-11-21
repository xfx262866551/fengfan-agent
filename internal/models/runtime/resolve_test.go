package runtime_test

import (
	"encoding/json"
	"testing"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/providers"
	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveGenericWithCustomThinkingFormatAndLevels(t *testing.T) {
	t.Run("openai format with explicit graded levels excludes disabled defaults", func(t *testing.T) {
		override := &types.ModelSpecOverride{
			ThinkingLevels: map[string]*string{
				"off":     nil,
				"auto":    nil,
				"minimal": nil,
				"low":     api.StringPtr("low"),
				"medium":  api.StringPtr("medium"),
				"high":    api.StringPtr("high"),
				"xhigh":   nil,
				"max":     nil,
			},
			Compat: map[string]any{
				"thinking_format":           "openai",
				"supports_reasoning_effort": true,
			},
		}

		r, err := modelruntime.Resolve(modelruntime.Ref{
			Provider: providers.GenericID,
			Model:    "custom-gpt-relay",
			BaseURL:  "https://relay.example.com/v1",
			Override: override,
		})
		require.NoError(t, err)
		assert.False(t, r.Cataloged)
		assert.Equal(t, api.APIOpenAICompletions, r.API)
		assert.Equal(t, api.ThinkingFormatOpenAI, r.OpenAICompletions.ThinkingFormat)
		assert.True(t, r.OpenAICompletions.SupportsReasoningEffort)

		caps := r.Capabilities()
		assert.Equal(t, "openai", caps.ThinkingFormat)
		assert.Equal(t, []api.ReasoningEffort{
			api.ReasoningLow,
			api.ReasoningMedium,
			api.ReasoningHigh,
		}, caps.ThinkingLevels)

		raw, err := json.Marshal(caps)
		require.NoError(t, err)
		var decoded map[string]any
		require.NoError(t, json.Unmarshal(raw, &decoded))
		assert.Equal(t, "openai", decoded["thinking_format"])
		assert.Equal(t, []any{"low", "medium", "high"}, decoded["thinking_levels"])

		require.NoError(t, modelruntime.ValidateRow("custom-gpt-relay", types.ModelTypeKnowledgeQA, &types.ModelParameters{
			Provider: providers.GenericID,
			BaseURL:  "https://relay.example.com/v1",
			Spec:     override,
		}))
	})

	t.Run("thinking-type format with empty-string off and xhigh enabled", func(t *testing.T) {
		override := &types.ModelSpecOverride{
			ThinkingLevels: map[string]*string{
				"off":     api.StringPtr(""),
				"auto":    nil,
				"minimal": nil,
				"low":     api.StringPtr("low"),
				"medium":  api.StringPtr("medium"),
				"high":    api.StringPtr("high"),
				"xhigh":   api.StringPtr("xhigh"),
				"max":     nil,
			},
			Compat: map[string]any{
				"thinking_format":           "thinking-type",
				"supports_reasoning_effort": true,
			},
		}

		r, err := modelruntime.Resolve(modelruntime.Ref{
			Provider: providers.GenericID,
			Model:    "custom-glm-relay",
			BaseURL:  "https://relay.example.com/v1",
			Override: override,
		})
		require.NoError(t, err)
		assert.Equal(t, api.ThinkingFormatThinkingType, r.OpenAICompletions.ThinkingFormat)
		assert.True(t, r.OpenAICompletions.SupportsReasoningEffort)
		assert.True(t, r.ThinkingLevels.Supports(api.ReasoningOff))

		caps := r.Capabilities()
		assert.Equal(t, "thinking-type", caps.ThinkingFormat)
		assert.Equal(t, []api.ReasoningEffort{
			api.ReasoningOff,
			api.ReasoningLow,
			api.ReasoningMedium,
			api.ReasoningHigh,
			api.ReasoningXHigh,
		}, caps.ThinkingLevels)
	})

	t.Run("chat-template-kwargs preserves graded levels when supports_reasoning_effort is true", func(t *testing.T) {
		r, err := modelruntime.Resolve(modelruntime.Ref{
			Provider: providers.GenericID,
			Model:    "custom-vllm-qwen",
			BaseURL:  "http://vllm.local:8000/v1",
			Override: &types.ModelSpecOverride{
				ThinkingLevels: map[string]*string{
					"off":     nil,
					"auto":    api.StringPtr("auto"),
					"minimal": nil,
					"low":     api.StringPtr("low"),
					"medium":  api.StringPtr("medium"),
					"high":    api.StringPtr("high"),
				},
				Compat: map[string]any{
					"thinking_format":           "chat-template-kwargs",
					"supports_reasoning_effort": true,
				},
			},
		})
		require.NoError(t, err)
		caps := r.Capabilities()
		assert.Equal(t, "chat-template-kwargs", caps.ThinkingFormat)
		assert.Equal(t, []api.ReasoningEffort{
			api.ReasoningAuto,
			api.ReasoningLow,
			api.ReasoningMedium,
			api.ReasoningHigh,
		}, caps.ThinkingLevels)
	})

	t.Run("enable-thinking and openrouter formats resolve cleanly", func(t *testing.T) {
		for _, format := range []string{"enable-thinking", "openrouter"} {
			r, err := modelruntime.Resolve(modelruntime.Ref{
				Provider: providers.GenericID,
				Model:    "custom-" + format,
				BaseURL:  "https://relay.example.com/v1",
				Override: &types.ModelSpecOverride{
					ThinkingLevels: map[string]*string{
						"off":     api.StringPtr(""),
						"auto":    api.StringPtr("auto"),
						"minimal": nil,
						"low":     api.StringPtr("low"),
						"medium":  api.StringPtr("medium"),
						"high":    api.StringPtr("high"),
					},
					Compat: map[string]any{
						"thinking_format":           format,
						"supports_reasoning_effort": true,
					},
				},
			})
			require.NoError(t, err, format)
			caps := r.Capabilities()
			assert.Equal(t, format, caps.ThinkingFormat)
			assert.Equal(t, []api.ReasoningEffort{
				api.ReasoningOff,
				api.ReasoningAuto,
				api.ReasoningLow,
				api.ReasoningMedium,
				api.ReasoningHigh,
			}, caps.ThinkingLevels)
		}
	})

	t.Run("omitted default levels stay supported while explicitly nulled off is removed", func(t *testing.T) {
		withOffNulled, err := modelruntime.Resolve(modelruntime.Ref{
			Provider: providers.GenericID,
			Model:    "partial-nulled",
			BaseURL:  "https://relay.example.com/v1",
			Override: &types.ModelSpecOverride{
				ThinkingLevels: map[string]*string{
					"off":    nil,
					"low":    api.StringPtr("low"),
					"medium": api.StringPtr("medium"),
					"high":   api.StringPtr("high"),
				},
				Compat: map[string]any{
					"thinking_format":           "openai",
					"supports_reasoning_effort": true,
				},
			},
		})
		require.NoError(t, err)
		assert.Equal(t, []api.ReasoningEffort{
			api.ReasoningAuto,
			api.ReasoningMinimal,
			api.ReasoningLow,
			api.ReasoningMedium,
			api.ReasoningHigh,
		}, withOffNulled.Capabilities().ThinkingLevels)

		withoutNils, err := modelruntime.Resolve(modelruntime.Ref{
			Provider: providers.GenericID,
			Model:    "partial-no-nil",
			BaseURL:  "https://relay.example.com/v1",
			Override: &types.ModelSpecOverride{
				ThinkingLevels: map[string]*string{
					"low":  api.StringPtr("low"),
					"high": api.StringPtr("high"),
				},
				Compat: map[string]any{
					"thinking_format":           "openai",
					"supports_reasoning_effort": true,
				},
			},
		})
		require.NoError(t, err)
		assert.Equal(t, []api.ReasoningEffort{
			api.ReasoningOff,
			api.ReasoningAuto,
			api.ReasoningMinimal,
			api.ReasoningLow,
			api.ReasoningMedium,
			api.ReasoningHigh,
		}, withoutNils.Capabilities().ThinkingLevels)
	})

	t.Run("none format disables thinking levels even if override specifies levels", func(t *testing.T) {
		r, err := modelruntime.Resolve(modelruntime.Ref{
			Provider: providers.GenericID,
			Model:    "disabled-thinking",
			BaseURL:  "https://relay.example.com/v1",
			Override: &types.ModelSpecOverride{
				ThinkingLevels: map[string]*string{
					"low": api.StringPtr("low"),
				},
				Compat: map[string]any{
					"thinking_format": "none",
				},
			},
		})
		require.NoError(t, err)
		caps := r.Capabilities()
		assert.Equal(t, "none", caps.ThinkingFormat)
		assert.Empty(t, caps.ThinkingLevels)
	})
}
