package tools

import (
	"testing"
	"unicode"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// containsHan reports whether s has any CJK Unified Ideograph.
func containsHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// AvailableToolDefinitionsForLocale
// ---------------------------------------------------------------------------

func TestDefinitionsI18n_EnUS_EveryToolHasEnglishLabelAndDescription(t *testing.T) {
	zhDefs := AvailableToolDefinitions()
	enDefs := AvailableToolDefinitionsForLocale("en-US")
	require.Equal(t, len(zhDefs), len(enDefs), "locale must not change tool count")

	for i, def := range enDefs {
		assert.NotEmpty(t, def.Label, "tool %s has empty English label", def.Name)
		assert.NotEmpty(t, def.Description, "tool %s has empty English description", def.Name)
		assert.False(t, containsHan(def.Label),
			"tool %s English label contains Han characters: %q", def.Name, def.Label)
		assert.False(t, containsHan(def.Description),
			"tool %s English description contains Han characters: %q", def.Name, def.Description)
		// Name, Group and Danger must be unchanged.
		assert.Equal(t, zhDefs[i].Name, def.Name)
		assert.Equal(t, zhDefs[i].Group, def.Group)
		assert.Equal(t, zhDefs[i].Danger, def.Danger)
	}
}

func TestDefinitionsI18n_ZhCN_ReturnsChinese(t *testing.T) {
	zhDefs := AvailableToolDefinitions()
	localized := AvailableToolDefinitionsForLocale("zh-CN")
	require.Equal(t, len(zhDefs), len(localized))
	for i, def := range localized {
		assert.Equal(t, zhDefs[i].Label, def.Label, "zh-CN label mismatch for %s", def.Name)
		assert.Equal(t, zhDefs[i].Description, def.Description, "zh-CN desc mismatch for %s", def.Name)
	}
}

func TestDefinitionsI18n_Empty_ReturnsChinese(t *testing.T) {
	zhDefs := AvailableToolDefinitions()
	localized := AvailableToolDefinitionsForLocale("")
	require.Equal(t, len(zhDefs), len(localized))
	for i, def := range localized {
		assert.Equal(t, zhDefs[i].Label, def.Label)
	}
}

func TestDefinitionsI18n_JaJP_ReturnsEnglish(t *testing.T) {
	enDefs := AvailableToolDefinitionsForLocale("en-US")
	jaDefs := AvailableToolDefinitionsForLocale("ja-JP")
	require.Equal(t, len(enDefs), len(jaDefs))
	for i, def := range jaDefs {
		assert.Equal(t, enDefs[i].Label, def.Label, "ja-JP should equal en-US for %s", def.Name)
		assert.Equal(t, enDefs[i].Description, def.Description)
	}
}

func TestDefinitionsI18n_DoesNotMutateOriginal(t *testing.T) {
	before := AvailableToolDefinitions()
	_ = AvailableToolDefinitionsForLocale("en-US")
	after := AvailableToolDefinitions()
	require.Equal(t, len(before), len(after))
	for i := range before {
		assert.Equal(t, before[i].Label, after[i].Label, "original label mutated for %s", before[i].Name)
	}
}

// ---------------------------------------------------------------------------
// BuildAgentToolCatalogForLocale
// ---------------------------------------------------------------------------

func TestDefinitionsI18n_BuildCatalogForLocale_EnUS(t *testing.T) {
	zhCatalog := BuildAgentToolCatalog()
	enCatalog := BuildAgentToolCatalogForLocale("en-US")

	require.Equal(t, len(zhCatalog.Tools), len(enCatalog.Tools), "tool count must match")
	require.Equal(t, zhCatalog.DefaultTools, enCatalog.DefaultTools)
	require.Equal(t, zhCatalog.SwitchManagedTools, enCatalog.SwitchManagedTools)

	for i, info := range enCatalog.Tools {
		// Labels must be English.
		assert.NotEmpty(t, info.Label)
		assert.False(t, containsHan(info.Label), "catalog tool %s has Han label: %q", info.Name, info.Label)
		// Requirements preserved.
		zhReq := zhCatalog.Tools[i].Requirement
		assert.Equal(t, zhReq.AnyOf, info.Requirement.AnyOf, "AnyOf mismatch for %s", info.Name)
		assert.Equal(t, zhReq.AllOf, info.Requirement.AllOf, "AllOf mismatch for %s", info.Name)
	}
}

func TestDefinitionsI18n_BuildCatalogForLocale_ZhCN(t *testing.T) {
	zhCatalog := BuildAgentToolCatalog()
	locCatalog := BuildAgentToolCatalogForLocale("zh-CN")
	require.Equal(t, len(zhCatalog.Tools), len(locCatalog.Tools))
	for i, info := range locCatalog.Tools {
		assert.Equal(t, zhCatalog.Tools[i].Label, info.Label)
	}
}

// ---------------------------------------------------------------------------
// isChineseLocale helper
// ---------------------------------------------------------------------------

func TestDefinitionsI18n_IsChineseLocale(t *testing.T) {
	for _, tc := range []struct {
		locale string
		want   bool
	}{
		{"", true},
		{"zh-CN", true},
		{"zh-TW", true},
		{"zh", true},
		{"ZH-CN", true},
		{"  zh-Hans  ", true},
		{"en-US", false},
		{"ja-JP", false},
		{"ko-KR", false},
		{"ru-RU", false},
	} {
		assert.Equal(t, tc.want, isChineseLocale(tc.locale), "isChineseLocale(%q)", tc.locale)
	}
}

// ---------------------------------------------------------------------------
// Coverage: every tool in AvailableToolDefinitions has an English entry
// ---------------------------------------------------------------------------

func TestDefinitionsI18n_TranslationTableCoverageComplete(t *testing.T) {
	for _, def := range AvailableToolDefinitions() {
		_, hasLabel := toolLabelEN[def.Name]
		_, hasDesc := toolDescEN[def.Name]
		assert.True(t, hasLabel, "toolLabelEN missing entry for %s", def.Name)
		assert.True(t, hasDesc, "toolDescEN missing entry for %s", def.Name)
	}
}
