package i18n

import (
	"context"
	"testing"
	"unicode"

	"github.com/Tencent/WeKnora/internal/types"
)

func hasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// Every registered translation (from every catalog_*.go file) must be
// non-empty English with zero Han characters, and every key must be Chinese.
func TestCatalogValuesAreEnglishOnly(t *testing.T) {
	exact, patterns := catalogSnapshot()
	if len(exact) == 0 {
		t.Fatal("catalog is empty")
	}
	for zh, en := range exact {
		if en == "" {
			t.Errorf("empty translation for %q", zh)
		}
		if hasHan(en) {
			t.Errorf("translation for %q leaks Han characters: %q", zh, en)
		}
	}
	for _, p := range patterns {
		if hasHan(p.tmpl) {
			t.Errorf("pattern %q template leaks Han characters: %q", p.re.String(), p.tmpl)
		}
	}
}

func TestRegisterExactAndPattern(t *testing.T) {
	RegisterExact(map[string]string{"测试注册条目": "Test registered entry"})
	RegisterPattern(`^测试共 (\d+) 条$`, "Test total $1 items")
	if got := ForLocale("en-US", "测试注册条目"); got != "Test registered entry" {
		t.Fatalf("exact: got %q", got)
	}
	if got := ForLocale("en-US", "测试共 12 条"); got != "Test total 12 items" {
		t.Fatalf("pattern: got %q", got)
	}
	if got := ForLocale("zh-CN", "测试注册条目"); got != "测试注册条目" {
		t.Fatalf("zh must keep original, got %q", got)
	}
	if got := ForLocale("en-US", "未登记的消息"); got != "未登记的消息" {
		t.Fatalf("unknown must fall back unchanged, got %q", got)
	}
}

func TestLocalizeAndLocalizeDefault(t *testing.T) {
	RegisterExact(map[string]string{"默认语言测试": "Default language test"})
	en := context.WithValue(context.Background(), types.LanguageContextKey, "en-US")
	if got := Localize(en, "默认语言测试"); got != "Default language test" {
		t.Fatalf("Localize en: got %q", got)
	}
	if got := Localize(context.Background(), "默认语言测试"); got != "默认语言测试" {
		t.Fatalf("Localize unset ctx must keep zh, got %q", got)
	}
	//nolint:staticcheck // nil ctx safety is part of the contract
	if got := Localize(nil, "默认语言测试"); got != "默认语言测试" {
		t.Fatalf("Localize nil ctx: got %q", got)
	}
	if got := LocalizeDefault(en, "默认语言测试"); got != "Default language test" {
		t.Fatalf("LocalizeDefault en ctx: got %q", got)
	}
}
