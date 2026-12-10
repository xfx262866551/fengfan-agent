package i18n

import (
	"context"
	"regexp"
	"strings"

	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
)

// ---------------------------------------------------------------------------
// Locale helpers
// ---------------------------------------------------------------------------

// IsChineseLocale returns true when locale is empty (context.Background()
// default) or starts with "zh".  This guarantees that every existing Go test
// that never injects Language() middleware keeps its current Chinese messages
// unchanged — zero regressions.
func IsChineseLocale(locale string) bool {
	locale = strings.TrimSpace(strings.ToLower(locale))
	return locale == "" || strings.HasPrefix(locale, "zh")
}

// LocaleFromContext extracts the language string carried by ctx.
// Returns "" when ctx is nil or the key is absent (do NOT force English when
// absent — callers rely on IsChineseLocale("") == true for backwards compat).
func LocaleFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	lang, _ := types.LanguageFromContext(ctx)
	return lang
}

// ---------------------------------------------------------------------------
// Pattern rules — compiled once at init time
// ---------------------------------------------------------------------------

type patternRule struct {
	re   *regexp.Regexp
	tmpl string // Go template-style replacement ($1, $2, …)
}

var patternRules []patternRule

func init() {
	// append (not assign): catalog_*.go files may register patterns from their
	// own init() functions, which can run before this file's init.
	patternRules = append(patternRules, []patternRule{
		// StorageQuotaExceededError – knowledge base
		{
			re:   regexp.MustCompile(`^该知识库存储空间已达上限（已用 (.+?) / 上限 (.+?)），请联系管理员扩容或清理文档$`),
			tmpl: "This knowledge base has reached its storage quota (used $1 / limit $2). Contact an administrator to expand quota or clean up documents.",
		},
		// StorageQuotaExceededError – department
		{
			re:   regexp.MustCompile(`^本部门存储额度已满（已用 (.+?) / 上限 (.+?)），请联系总公司管理员扩容$`),
			tmpl: "Department storage quota is full (used $1 / limit $2). Contact a company administrator to expand quota.",
		},
		// "无权" + action prefix (generic "no permission to …")
		{
			re:   regexp.MustCompile(`^无权(.+)$`),
			tmpl: "No permission to $1",
		},
		// "参数错误：…" / "参数错误:…"
		{
			re:   regexp.MustCompile(`^参数错误[：:](.+)$`),
			tmpl: "Parameter error: $1",
		},
		// "请求参数无效：…"
		{
			re:   regexp.MustCompile(`^请求参数无效[：:](.+)$`),
			tmpl: "Invalid request parameter: $1",
		},
		// "文件大小超过限制…"
		{
			re:   regexp.MustCompile(`^文件大小超过限制(.*)$`),
			tmpl: "File size exceeds the limit$1",
		},
	}...)
}

// ---------------------------------------------------------------------------
// Core localisation entry point
// ---------------------------------------------------------------------------

// LocalizeErrorMessage translates an error message based on the locale
// carried in ctx.  It is designed to be called from ErrorHandler() right
// before the JSON response is serialised.
//
// Rules:
//  1. If the locale is Chinese (or absent/empty), return the original
//     message unchanged — preserving backwards compatibility.
//  2. Otherwise try an exact match, then pattern/regex match, then fall
//     back to the original message unchanged.
//
// The errors.ErrorCode parameter is accepted for future per-code overrides
// but is currently unused; passing 0 is safe.
func LocalizeErrorMessage(ctx context.Context, _ errors.ErrorCode, msg string) string {
	return translate(LocaleFromContext(ctx), msg)
}

// translate is the shared lookup.
//
// Two directions:
//   - zh locale: look up the reverse (en -> zh) catalog so a message whose
//     source literal is already English still renders as Chinese. Messages
//     with no reverse entry fall through unchanged, preserving the historical
//     "Chinese locale returns msg verbatim" behaviour for everything else.
//   - non-zh locale: exact zh -> en, then pattern rules, then unchanged
//     (never drop information).
func translate(locale, msg string) string {
	if msg == "" {
		return msg
	}
	regMu.RLock()
	defer regMu.RUnlock()

	if IsChineseLocale(locale) {
		if zh, ok := exactErrorZH[msg]; ok {
			return zh
		}
		if zh, ok := exactErrorZH[strings.TrimSpace(msg)]; ok {
			return zh
		}
		return msg
	}

	if en, ok := exactErrorEN[msg]; ok {
		return en
	}
	if en, ok := exactErrorEN[strings.TrimSpace(msg)]; ok {
		return en
	}
	for _, pr := range patternRules {
		if pr.re.MatchString(msg) {
			return pr.re.ReplaceAllString(msg, pr.tmpl)
		}
	}
	return msg
}
