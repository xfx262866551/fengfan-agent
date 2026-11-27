package api

import "github.com/Tencent/WeKnora/internal/types"

// OpenAIUsage is the superset of the usage shapes OpenAI-compatible
// endpoints return. Vendors disagree on where cache counters live:
//   - OpenAI / Azure / most gateways: prompt_tokens_details.cached_tokens
//   - DeepSeek: prompt_cache_hit_tokens / prompt_cache_miss_tokens
//   - Kimi: top-level cached_tokens
//   - Anthropic-through-OpenRouter: cache_read_input_tokens / cache_creation_input_tokens
//
// All of them are decoded here so protocol code never guesses per vendor.
type OpenAIUsage struct {
	PromptTokens             int  `json:"prompt_tokens"`
	CompletionTokens         int  `json:"completion_tokens"`
	TotalTokens              int  `json:"total_tokens"`
	PromptCacheHitTokens     *int `json:"prompt_cache_hit_tokens"`
	PromptCacheMissTokens    *int `json:"prompt_cache_miss_tokens"`
	CachedTokens             *int `json:"cached_tokens"`
	CacheReadInputTokens     *int `json:"cache_read_input_tokens"`
	CacheCreationInputTokens *int `json:"cache_creation_input_tokens"`
	PromptTokensDetails      *struct {
		CachedTokens             *int `json:"cached_tokens"`
		CacheWriteTokens         *int `json:"cache_write_tokens"`
		CacheCreationInputTokens *int `json:"cache_creation_input_tokens"`
		CacheCreation            *struct {
			Ephemeral5mInputTokens *int `json:"ephemeral_5m_input_tokens"`
			Ephemeral1hInputTokens *int `json:"ephemeral_1h_input_tokens"`
		} `json:"cache_creation"`
	} `json:"prompt_tokens_details"`
	CompletionTokensDetails *struct {
		ReasoningTokens int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

// ToTokenUsage normalizes the counters. cacheAccounting states whether the
// vendor documents prompt-cache accounting at all: when it does not, a
// missing counter means "unsupported" rather than "unreported".
func (u OpenAIUsage) ToTokenUsage(cacheAccounting bool) types.TokenUsage {
	out := types.TokenUsage{
		PromptTokens:     u.PromptTokens,
		CompletionTokens: u.CompletionTokens,
		TotalTokens:      u.TotalTokens,
	}
	if out.TotalTokens == 0 {
		out.TotalTokens = out.PromptTokens + out.CompletionTokens
	}
	switch {
	case u.PromptCacheHitTokens != nil || u.PromptCacheMissTokens != nil:
		read := valueOrZero(u.PromptCacheHitTokens)
		miss := valueOrZero(u.PromptCacheMissTokens)
		out.SetPromptCacheUsage(read, 0, miss, true)
	case u.CacheReadInputTokens != nil || u.CacheCreationInputTokens != nil:
		read := valueOrZero(u.CacheReadInputTokens)
		write := valueOrZero(u.CacheCreationInputTokens)
		out.SetPromptCacheUsage(read, write, max(0, u.PromptTokens-read), true)
	case u.PromptTokensDetails != nil && u.hasPromptTokensDetailsCache():
		read := valueOrZero(u.PromptTokensDetails.CachedTokens)
		write := u.promptDetailsCacheWriteTokens()
		out.SetPromptCacheUsage(read, write, max(0, u.PromptTokens-read), true)
	case u.CachedTokens != nil:
		read := valueOrZero(u.CachedTokens)
		out.SetPromptCacheUsage(read, 0, max(0, u.PromptTokens-read), true)
	case cacheAccounting:
		out.SetPromptCacheUsage(0, 0, 0, false)
	default:
		out.MarkPromptCacheUnsupported()
	}
	return out
}

func (u OpenAIUsage) hasPromptTokensDetailsCache() bool {
	d := u.PromptTokensDetails
	if d == nil {
		return false
	}
	if d.CachedTokens != nil || d.CacheWriteTokens != nil || d.CacheCreationInputTokens != nil {
		return true
	}
	return d.CacheCreation != nil &&
		(d.CacheCreation.Ephemeral5mInputTokens != nil || d.CacheCreation.Ephemeral1hInputTokens != nil)
}

func (u OpenAIUsage) promptDetailsCacheWriteTokens() int {
	d := u.PromptTokensDetails
	if d == nil {
		return 0
	}
	write := valueOrZero(d.CacheWriteTokens)
	if write == 0 {
		write = valueOrZero(d.CacheCreationInputTokens)
	}
	if write == 0 && d.CacheCreation != nil {
		write = valueOrZero(d.CacheCreation.Ephemeral5mInputTokens) +
			valueOrZero(d.CacheCreation.Ephemeral1hInputTokens)
	}
	return write
}

func valueOrZero(value *int) int {
	if value == nil {
		return 0
	}
	return *value
}
