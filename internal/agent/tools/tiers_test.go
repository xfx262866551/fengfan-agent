package tools

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务22/A13：每级工具都有明确归属；未知工具保守归为 write。
func TestToolTierCatalogCoversSelectableTools(t *testing.T) {
	catalog := ToolTierCatalog()
	for _, tool := range AvailableToolDefinitions() {
		tier, ok := catalog[tool.Name]
		require.True(t, ok, "selectable tool %s must have a tier", tool.Name)
		assert.Contains(t, []ToolTier{ToolTierRead, ToolTierWrite}, tier)
	}
	// 只读工具不能同时是写工具
	assert.Equal(t, ToolTierRead, ToolTierOf(ToolSearchKnowledge))
	assert.Equal(t, ToolTierWrite, ToolTierOf(ToolWikiDeletePage))
	// 未知工具 → 保守归为 write
	assert.Equal(t, ToolTierWrite, ToolTierOf("some_future_tool"))
}

// 只读场景：写级工具被剔除，只读工具保留且顺序不变。
func TestFilterByTiersReadOnly(t *testing.T) {
	allowed := []string{
		ToolSearchKnowledge, ToolWikiDeletePage, ToolReadDocument,
		ToolWikiWritePage, ToolAskUser,
	}
	filtered := FilterByTiers(allowed, TierDisabledSet{ToolTierWrite: true})
	assert.Equal(t, []string{ToolSearchKnowledge, ToolReadDocument, ToolAskUser}, filtered)
}

// 空集合 → 原样返回（不关闭任何级别）。
func TestFilterByTiersNoop(t *testing.T) {
	allowed := []string{ToolWikiDeletePage, ToolSearchKnowledge}
	assert.Equal(t, allowed, FilterByTiers(allowed, nil))
	assert.Equal(t, allowed, FilterByTiers(allowed, TierDisabledSet{}))
}

// 关闭只读级：只读工具被剔除（用于"仅写"的受限场景）。
func TestFilterByTiersDisableRead(t *testing.T) {
	allowed := []string{ToolSearchKnowledge, ToolWikiWritePage}
	filtered := FilterByTiers(allowed, TierDisabledSet{ToolTierRead: true})
	assert.Equal(t, []string{ToolWikiWritePage}, filtered)
}

// 字符串级别解析：未知级别被忽略，不误伤工具。
func TestParseDisabledTiers(t *testing.T) {
	set := ParseDisabledTiers([]string{"write", "bogus", ""})
	assert.True(t, set[ToolTierWrite])
	assert.False(t, set[ToolTierRead])

	assert.Empty(t, ParseDisabledTiers(nil))
}

// 分级汇总覆盖每一级（编辑器/接口展示用）。
func TestTierSummary(t *testing.T) {
	summary := TierSummary()
	assert.NotEmpty(t, summary[ToolTierRead])
	assert.NotEmpty(t, summary[ToolTierWrite])
	total := len(summary[ToolTierRead]) + len(summary[ToolTierWrite])
	assert.Equal(t, len(ToolTierCatalog()), total)
}
