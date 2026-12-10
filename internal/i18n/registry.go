package i18n

import (
	"context"
	"regexp"
	"sync"

	"github.com/Tencent/WeKnora/internal/types"
)

// regMu guards exactErrorEN, exactErrorZH and patternRules. Registration
// happens from package init() functions; lookups happen at request time.
var regMu sync.RWMutex

// RegisterExact merges exact zh -> en catalog entries. Call it from an init()
// function in a catalog_<area>.go file so independent areas (handlers,
// services, IM, sandbox …) can each own their own catalog file.
func RegisterExact(m map[string]string) {
	regMu.Lock()
	defer regMu.Unlock()
	for k, v := range m {
		exactErrorEN[k] = v
	}
}

// RegisterEnglishToChinese merges exact en -> zh entries into the reverse
// catalog. Use it for messages whose source literal is already English:
// those never hit exactErrorEN (which is keyed by Chinese) and would
// otherwise leak English to zh-CN users verbatim.
//
// Keep this physically separate from RegisterExact: the two directions have
// independent keyspaces, and merging them would make a Chinese key and an
// English key with the same text ambiguous.
func RegisterEnglishToChinese(m map[string]string) {
	regMu.Lock()
	defer regMu.Unlock()
	for k, v := range m {
		exactErrorZH[k] = v
	}
}

// RegisterPattern adds a regex -> template rule for parameterised messages
// (fmt.Sprintf output). The template uses regexp replacement syntax ($1, $2).
// Call it from init(); it panics on an invalid expression so mistakes fail fast.
func RegisterPattern(expr, tmpl string) {
	re := regexp.MustCompile(expr)
	regMu.Lock()
	defer regMu.Unlock()
	patternRules = append(patternRules, patternRule{re: re, tmpl: tmpl})
}

// Localize translates msg for the locale carried by ctx. When ctx carries no
// language (or a Chinese one) msg is returned unchanged. Use it for HTTP
// paths that bypass ErrorHandler, e.g. inline c.JSON(..., gin.H{"error": msg}).
func Localize(ctx context.Context, msg string) string {
	return translate(LocaleFromContext(ctx), msg)
}

// LocalizeDefault is like Localize but falls back to the deployment default
// language (WEKNORA_LANGUAGE, then zh-CN) when ctx carries none. Use it for
// channels without an HTTP Accept-Language: IM bots, async workers, cards.
func LocalizeDefault(ctx context.Context, msg string) string {
	if ctx == nil {
		ctx = context.Background()
	}
	return translate(types.ResolveLanguage(ctx, ""), msg)
}

// ForLocale translates msg for an explicit locale string.
func ForLocale(locale, msg string) string {
	return translate(locale, msg)
}

// catalogSnapshot returns copies for tests.
func catalogSnapshot() (map[string]string, []patternRule) {
	regMu.RLock()
	defer regMu.RUnlock()
	exact := make(map[string]string, len(exactErrorEN))
	for k, v := range exactErrorEN {
		exact[k] = v
	}
	return exact, append([]patternRule(nil), patternRules...)
}
