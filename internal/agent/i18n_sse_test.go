package agent

import (
	"context"
	"strings"
	"testing"

	agenttools "github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// resolveToolDisplayName / formatToolHint i18n
// ---------------------------------------------------------------------------

func TestI18nSSE_ResolveToolDisplayName_ZhCN(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.LanguageContextKey, "zh-CN")
	got := resolveToolDisplayName(ctx, agenttools.ToolSearchKnowledge)
	require.Equal(t, "检索知识库", got)
}

func TestI18nSSE_ResolveToolDisplayName_EnUS(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.LanguageContextKey, "en-US")
	got := resolveToolDisplayName(ctx, agenttools.ToolSearchKnowledge)
	require.Equal(t, "Search Knowledge Base", got)
}

func TestI18nSSE_ResolveToolDisplayName_JaJP(t *testing.T) {
	// Non-Chinese, non-empty → English label.
	ctx := context.WithValue(context.Background(), types.LanguageContextKey, "ja-JP")
	got := resolveToolDisplayName(ctx, agenttools.ToolWebSearch)
	require.Equal(t, "Web Search", got)
}

func TestI18nSSE_ResolveToolDisplayName_EmptyCtxDefaultsChinese(t *testing.T) {
	// context.Background() has no language key → DefaultLanguage() = "zh-CN" → Chinese.
	got := resolveToolDisplayName(context.Background(), agenttools.ToolThinking)
	require.Equal(t, "深度思考", got)
}

func TestI18nSSE_ResolveToolDisplayName_NilCtxDefaultsChinese(t *testing.T) {
	// nil ctx must not panic and must return Chinese label.
	got := resolveToolDisplayName(nil, agenttools.ToolThinking)
	require.Equal(t, "深度思考", got)
}

func TestI18nSSE_ResolveToolDisplayName_UnknownToolReturnRawName(t *testing.T) {
	got := resolveToolDisplayName(context.Background(), "some_unknown_tool")
	require.Equal(t, "some_unknown_tool", got)
}

func TestI18nSSE_FormatToolHint_EnUS(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.LanguageContextKey, "en-US")
	hint := formatToolHint(ctx, agenttools.ToolWebSearch, map[string]any{"query": "hello"})
	require.Equal(t, `Web Search("hello")`, hint)
}

func TestI18nSSE_FormatToolHint_ZhCN(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.LanguageContextKey, "zh-CN")
	hint := formatToolHint(ctx, agenttools.ToolWebSearch, map[string]any{"query": "hello"})
	require.Equal(t, `搜索网页("hello")`, hint)
}

func TestI18nSSE_FormatToolHint_NilCtx(t *testing.T) {
	// nil ctx → Chinese.
	hint := formatToolHint(nil, agenttools.ToolWebSearch, map[string]any{"query": "hello"})
	require.Equal(t, `搜索网页("hello")`, hint)
}

func TestI18nSSE_FormatToolHint_NoArgs(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.LanguageContextKey, "en-US")
	hint := formatToolHint(ctx, agenttools.ToolThinking, nil)
	require.Equal(t, "Deep Thinking", hint)
}

// ---------------------------------------------------------------------------
// Every entry in toolDisplayNames has a non-empty English label
// ---------------------------------------------------------------------------

func TestI18nSSE_AllToolDisplayNamesHaveEnglish(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.LanguageContextKey, "en-US")
	for name, pair := range toolDisplayNames {
		assert.NotEmpty(t, pair[0], "tool %s missing Chinese label", name)
		assert.NotEmpty(t, pair[1], "tool %s missing English label", name)
		en := resolveToolDisplayName(ctx, name)
		assert.Equal(t, pair[1], en, "tool %s English mismatch", name)
	}
}

// ---------------------------------------------------------------------------
// MaskSensitiveOutputForLocale / MaskSensitiveOutputWithContext
// ---------------------------------------------------------------------------

const testSensitiveText = "密钥 sk-abcdefghij1234567890abcdEFGH 手机 13812345678"

func TestI18nSSE_MaskSensitiveOutputForLocale_ZhCN(t *testing.T) {
	out := MaskSensitiveOutputForLocale(testSensitiveText, "zh-CN")
	assert.Contains(t, out, "[已脱敏:secret_key]")
	assert.Contains(t, out, "[已脱敏:phone]")
	assert.NotContains(t, out, "[REDACTED:")
}

func TestI18nSSE_MaskSensitiveOutputForLocale_Empty(t *testing.T) {
	out := MaskSensitiveOutputForLocale(testSensitiveText, "")
	assert.Contains(t, out, "[已脱敏:secret_key]")
	assert.Contains(t, out, "[已脱敏:phone]")
}

func TestI18nSSE_MaskSensitiveOutputForLocale_EnUS(t *testing.T) {
	out := MaskSensitiveOutputForLocale(testSensitiveText, "en-US")
	assert.Contains(t, out, "[REDACTED:secret_key]")
	assert.Contains(t, out, "[REDACTED:phone]")
	assert.NotContains(t, out, "[已脱敏:")
}

func TestI18nSSE_MaskSensitiveOutputForLocale_JaJP(t *testing.T) {
	out := MaskSensitiveOutputForLocale(testSensitiveText, "ja-JP")
	assert.Contains(t, out, "[REDACTED:secret_key]")
	assert.Contains(t, out, "[REDACTED:phone]")
}

func TestI18nSSE_MaskSensitiveOutputWithContext_EnUS(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.LanguageContextKey, "en-US")
	out := MaskSensitiveOutputWithContext(ctx, testSensitiveText)
	assert.Contains(t, out, "[REDACTED:secret_key]")
	assert.Contains(t, out, "[REDACTED:phone]")
}

func TestI18nSSE_MaskSensitiveOutputWithContext_ZhCN(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.LanguageContextKey, "zh-CN")
	out := MaskSensitiveOutputWithContext(ctx, testSensitiveText)
	assert.Contains(t, out, "[已脱敏:secret_key]")
	assert.Contains(t, out, "[已脱敏:phone]")
}

func TestI18nSSE_MaskSensitiveOutputWithContext_NilCtx(t *testing.T) {
	// nil ctx must not panic, and defaults to Chinese.
	out := MaskSensitiveOutputWithContext(nil, testSensitiveText)
	assert.Contains(t, out, "[已脱敏:secret_key]")
	assert.Contains(t, out, "[已脱敏:phone]")
}

func TestI18nSSE_MaskSensitiveOutputWithContext_EmptyCtx(t *testing.T) {
	// context.Background() → DefaultLanguage() = "zh-CN" → Chinese.
	out := MaskSensitiveOutputWithContext(context.Background(), testSensitiveText)
	assert.Contains(t, out, "[已脱敏:secret_key]")
	assert.Contains(t, out, "[已脱敏:phone]")
}

// MaskSensitiveOutput (the original wrapper) still uses Chinese.
func TestI18nSSE_MaskSensitiveOutputBackwardCompat(t *testing.T) {
	out := MaskSensitiveOutput(testSensitiveText)
	assert.Contains(t, out, "[已脱敏:secret_key]")
	assert.Contains(t, out, "[已脱敏:phone]")
}

// All four GuardKind categories get English placeholders.
func TestI18nSSE_MaskSensitiveOutputForLocale_AllKinds_EnUS(t *testing.T) {
	text := "身份证 11010519491231002X 手机 13812345678 " +
		"密钥 sk-abcdefghij1234567890abcdEFGH AKIAIOSFODNN7EXAMPLE " +
		"连接 postgres://admin:P@ssw0rd@db.internal:5432/app"
	out := MaskSensitiveOutputForLocale(text, "en-US")
	for _, kind := range []string{"id_card", "phone", "secret_key", "connection_string"} {
		assert.Contains(t, out, "[REDACTED:"+kind+"]", "missing REDACTED for %s", kind)
		assert.NotContains(t, out, "[已脱敏:"+kind+"]", "Chinese placeholder leaked for %s", kind)
	}
}

// Plaintext with no sensitive data remains untouched regardless of locale.
func TestI18nSSE_MaskSensitiveOutputForLocale_PlaintextUntouched(t *testing.T) {
	plain := "上月销售额 1,234,567 元，环比增长 12%"
	for _, locale := range []string{"", "zh-CN", "en-US", "ja-JP"} {
		got := MaskSensitiveOutputForLocale(plain, locale)
		assert.Equal(t, plain, got, "locale=%q should not modify plaintext", locale)
	}
}

// Empty / whitespace text is returned as-is.
func TestI18nSSE_MaskSensitiveOutputForLocale_EmptyText(t *testing.T) {
	for _, text := range []string{"", "   ", "\t\n"} {
		got := MaskSensitiveOutputForLocale(text, "en-US")
		assert.Equal(t, text, got)
	}
}

// Verify the maskPlaceholder helper used by legacy path still returns Chinese.
func TestI18nSSE_MaskPlaceholderLegacy(t *testing.T) {
	for _, k := range []GuardKind{GuardKindIDCard, GuardKindPhone, GuardKindSecretKey, GuardKindConnectionString} {
		got := maskPlaceholder(k)
		assert.True(t, strings.HasPrefix(got, "[已脱敏:"), "maskPlaceholder(%s) = %q", k, got)
	}
}
