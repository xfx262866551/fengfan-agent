package tools

// 工具分级标签（tasks.md 任务22 / A13）：每个工具按“能造成多大影响”分级，
// 场景开关按级生效——关闭某一级即关闭该级全部工具，无需逐个勾选。
//
// 分级语义（与 types.AssistantAccessLevel 对齐）：
//   - read  只读：检索、读文档、看历史、看数据元信息
//   - write 可写：修改知识/Wiki/计划等可回滚的变更
//   - 外部与执行类工具（联网、shell、MCP、浏览器）由既有开关管理
//     （SwitchManagedTools + agent 的 web_search / sandbox / MCP 设置），
//     分级开关不重复接管它们，避免两个来源互相覆盖。
type ToolTier string

const (
	// ToolTierRead marks read-only tools: they cannot change stored state.
	ToolTierRead ToolTier = "read"
	// ToolTierWrite marks tools that modify content (recoverable changes).
	ToolTierWrite ToolTier = "write"
)

// ToolTierCatalog 是工具的静态分级表。未列出的工具视为 write（保守：
// 未知能力的工具不该被"只读场景"默认放行）。
func ToolTierCatalog() map[string]ToolTier {
	return map[string]ToolTier{
		// 只读
		ToolThinking:            ToolTierRead,
		ToolSearchKnowledge:     ToolTierRead,
		ToolReadDocument:        ToolTierRead,
		ToolListDocuments:       ToolTierRead,
		ToolSearchConversations: ToolTierRead,
		ToolQueryKnowledgeGraph: ToolTierRead,
		ToolDatabaseQuery:       ToolTierRead,
		// 外部 OA 库查询（阶段3）：只读，不改数据；但它访问客户生产库，
		// 数据源启停与表白名单在 runner 里强制，与本分级正交。
		ToolQueryExternalDB: ToolTierRead,
		ToolWikiReadPage:    ToolTierRead,
		ToolWikiSearch:      ToolTierRead,
		ToolWikiReadIssue:   ToolTierRead,
		ToolDataSchema:      ToolTierRead,
		ToolAskUser:         ToolTierRead,
		// 营销出图（阶段2a 任务77）：不改存储状态；消耗的是出图配额。
		// 交付单定为 read，不叠加二次确认。
		ToolGenerateMarketingImage: ToolTierRead,
		// 文档工作流进对话（任务116/A67①②）：落库建单（可恢复的增量写），
		// 定为 write。审批本身不是工具——职责分离（作者不能自批）由 service
		// 强制，审批是管理员的人工决策。
		ToolSubmitDocumentWorkflow: ToolTierWrite,
		// S1 可视化工作流执行工具：触发工作流运行并可能写库/发审批，定为 write。
		ToolRunAgentWorkflow: ToolTierWrite,
		// 可写
		ToolTodoWrite:       ToolTierWrite,
		ToolDataAnalysis:    ToolTierWrite,
		ToolWikiWritePage:   ToolTierWrite,
		ToolWikiReplaceText: ToolTierWrite,
		ToolWikiRenamePage:  ToolTierWrite,
		ToolWikiDeletePage:  ToolTierWrite,
		ToolWikiFlagIssue:   ToolTierWrite,
		ToolWikiUpdateIssue: ToolTierWrite,
	}
}

// ToolTier returns the tier of one tool; unknown tools are write.
func ToolTierOf(name string) ToolTier {
	if tier, ok := ToolTierCatalog()[name]; ok {
		return tier
	}
	return ToolTierWrite
}

// TierDisabledSet 是"被场景开关关闭的级别"集合，例如 {"write"} 表示
// 只读场景：所有写工具不可用。
type TierDisabledSet map[ToolTier]bool

// ParseDisabledTiers 把接口传入的字符串级别解析为集合；未知级别被忽略
// （调用方已做参数校验，这里只做容错）。
func ParseDisabledTiers(tiers []string) TierDisabledSet {
	set := TierDisabledSet{}
	for _, raw := range tiers {
		switch ToolTier(raw) {
		case ToolTierRead:
			set[ToolTierRead] = true
		case ToolTierWrite:
			set[ToolTierWrite] = true
		}
	}
	return set
}

// FilterByTiers 从 allowed_tools 列表中剔除被关闭级别的工具。
// 顺序保持原样；空集表示不关闭任何级别（原样返回）。
func FilterByTiers(allowed []string, disabled TierDisabledSet) []string {
	if len(disabled) == 0 {
		return allowed
	}
	out := make([]string, 0, len(allowed))
	for _, name := range allowed {
		if disabled[ToolTierOf(name)] {
			continue
		}
		out = append(out, name)
	}
	return out
}

// TierSummary 返回按级别汇总的工具清单（编辑器/接口用于展示分级）。
func TierSummary() map[ToolTier][]string {
	out := map[ToolTier][]string{ToolTierRead: {}, ToolTierWrite: {}}
	for name, tier := range ToolTierCatalog() {
		out[tier] = append(out[tier], name)
	}
	return out
}
