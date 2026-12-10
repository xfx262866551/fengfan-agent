package i18n

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
)

// ---------------------------------------------------------------------------
// IsChineseLocale
// ---------------------------------------------------------------------------

func TestIsChineseLocale(t *testing.T) {
	for _, tc := range []struct {
		locale string
		want   bool
	}{
		{"", true},
		{"zh-CN", true},
		{"zh-TW", true},
		{"zh", true},
		{"ZH-CN", true},
		{"  zh-CN  ", true},
		{"en-US", false},
		{"ja-JP", false},
		{"ko-KR", false},
		{"ru-RU", false},
	} {
		assert.Equal(t, tc.want, IsChineseLocale(tc.locale), "locale=%q", tc.locale)
	}
}

// ---------------------------------------------------------------------------
// LocaleFromContext
// ---------------------------------------------------------------------------

func TestLocaleFromContext_Nil(t *testing.T) {
	assert.Equal(t, "", LocaleFromContext(nil))
}

func TestLocaleFromContext_Empty(t *testing.T) {
	assert.Equal(t, "", LocaleFromContext(context.Background()))
}

func TestLocaleFromContext_Set(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.LanguageContextKey, "en-US")
	assert.Equal(t, "en-US", LocaleFromContext(ctx))
}

// ---------------------------------------------------------------------------
// 9 internal/errors/errors.go default messages (Chinese → English)
// ---------------------------------------------------------------------------

func TestLocalizeDefaultErrors_English(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.LanguageContextKey, "en-US")

	cases := []struct {
		code errors.ErrorCode
		zh   string
		en   string
	}{
		{errors.ErrInternalServer, "服务器内部错误", "Internal server error"},
		{errors.ErrServiceUnavailable, "服务暂时不可用", "Service temporarily unavailable"},
		{errors.ErrTenantNotFound, "空间不存在", "Workspace not found"},
		{errors.ErrTenantAlreadyExists, "空间已存在", "Workspace already exists"},
		{errors.ErrTenantInactive, "空间已停用", "Workspace is inactive"},
		{errors.ErrAgentMissingThinkingModel, "启用Agent模式前，请先选择思考模型",
			"Please select a thinking model before enabling Agent mode"},
		{errors.ErrAgentMissingAllowedTools, "至少需要选择一个允许的工具",
			"At least one allowed tool must be selected"},
		{errors.ErrAgentInvalidMaxIterations, "最大迭代次数须为正整数，或 -1 表示不限制",
			"Max iterations must be a positive integer, or -1 for unlimited"},
		{errors.ErrAgentInvalidTemperature, "温度参数必须在0-2之间",
			"Temperature must be between 0 and 2"},
	}

	for _, tc := range cases {
		got := LocalizeErrorMessage(ctx, tc.code, tc.zh)
		assert.Equal(t, tc.en, got, "code=%d zh=%q", tc.code, tc.zh)
		// Verify no Han characters remain.
		for _, r := range got {
			assert.False(t, r >= 0x4E00 && r <= 0x9FFF,
				"Han character U+%04X in English translation of %q", r, tc.zh)
		}
	}
}

// ---------------------------------------------------------------------------
// Chinese / unset locale → original message preserved (zero regressions)
// ---------------------------------------------------------------------------

func TestLocalizePreservesChinese(t *testing.T) {
	zhCtx := context.WithValue(context.Background(), types.LanguageContextKey, "zh-CN")
	bgCtx := context.Background() // no language key

	msg := "服务器内部错误"
	assert.Equal(t, msg, LocalizeErrorMessage(zhCtx, errors.ErrInternalServer, msg))
	assert.Equal(t, msg, LocalizeErrorMessage(bgCtx, errors.ErrInternalServer, msg))
	assert.Equal(t, msg, LocalizeErrorMessage(nil, errors.ErrInternalServer, msg))
}

// ---------------------------------------------------------------------------
// StorageQuotaExceededError patterns
// ---------------------------------------------------------------------------

func TestLocalizeStorageQuota_KnowledgeBase(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.LanguageContextKey, "en-US")

	msg := "该知识库存储空间已达上限（已用 512.0 MB / 上限 1.0 GB），请联系管理员扩容或清理文档"
	got := LocalizeErrorMessage(ctx, 0, msg)

	assert.Equal(t,
		"This knowledge base has reached its storage quota (used 512.0 MB / limit 1.0 GB). Contact an administrator to expand quota or clean up documents.",
		got)
	assert.Contains(t, got, "512.0 MB")
	assert.Contains(t, got, "1.0 GB")
}

func TestLocalizeStorageQuota_Department(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.LanguageContextKey, "en-US")

	msg := "本部门存储额度已满（已用 2.5 GB / 上限 5.0 GB），请联系总公司管理员扩容"
	got := LocalizeErrorMessage(ctx, 0, msg)

	assert.Equal(t,
		"Department storage quota is full (used 2.5 GB / limit 5.0 GB). Contact a company administrator to expand quota.",
		got)
	assert.Contains(t, got, "2.5 GB")
	assert.Contains(t, got, "5.0 GB")
}

// ---------------------------------------------------------------------------
// Generic "无权…" prefix pattern
// ---------------------------------------------------------------------------

func TestLocalizeNoPermissionPrefix(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.LanguageContextKey, "en-US")

	// An exact-match entry
	got := LocalizeErrorMessage(ctx, errors.ErrForbidden, "无权修改标签")
	assert.Equal(t, "No permission to modify tags", got)

	// A novel message caught by the regex fallback
	got = LocalizeErrorMessage(ctx, errors.ErrForbidden, "无权删除该记录")
	assert.Equal(t, "No permission to 删除该记录", got) // partial — mixed but not empty
}

// ---------------------------------------------------------------------------
// Fallback: unmatched messages returned unchanged
// ---------------------------------------------------------------------------

func TestLocalizeFallback(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.LanguageContextKey, "en-US")

	// English message already → pass through
	msg := "Agent not found"
	assert.Equal(t, msg, LocalizeErrorMessage(ctx, errors.ErrNotFound, msg))

	// Unknown Chinese message → pass through (never empty)
	cnMsg := "未知的自定义错误"
	assert.Equal(t, cnMsg, LocalizeErrorMessage(ctx, 0, cnMsg))
}

// ---------------------------------------------------------------------------
// Non-English, non-Chinese locales → still attempt translation
// ---------------------------------------------------------------------------

func TestLocalizeNonChineseNonEnglish(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.LanguageContextKey, "ja-JP")
	got := LocalizeErrorMessage(ctx, errors.ErrInternalServer, "服务器内部错误")
	assert.Equal(t, "Internal server error", got) // falls through to English
}

// ---------------------------------------------------------------------------
// "Internal server error" reverse-catalog behaviour
// ---------------------------------------------------------------------------

func TestLocalize_InternalServerError_Fallback(t *testing.T) {
	msg := "Internal server error"

	// No language → treated as Chinese. The reverse catalog now renders it in
	// Chinese; previously the English literal leaked through, which is exactly
	// the defect catalog_en_to_zh.go was added to fix.
	assert.Equal(t, "服务器内部错误", LocalizeErrorMessage(context.Background(), errors.ErrInternalServer, msg))

	// zh-CN → Chinese rendering (was: unchanged English)
	zhCtx := context.WithValue(context.Background(), types.LanguageContextKey, "zh-CN")
	assert.Equal(t, "服务器内部错误", LocalizeErrorMessage(zhCtx, errors.ErrInternalServer, msg))

	// en-US → unchanged (already English)
	enCtx := context.WithValue(context.Background(), types.LanguageContextKey, "en-US")
	assert.Equal(t, msg, LocalizeErrorMessage(enCtx, errors.ErrInternalServer, msg))

	// ja-JP → not Chinese, no zh->en hit → unchanged
	jaCtx := context.WithValue(context.Background(), types.LanguageContextKey, "ja-JP")
	assert.Equal(t, msg, LocalizeErrorMessage(jaCtx, errors.ErrInternalServer, msg))
}
