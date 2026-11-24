package service

import (
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/skills"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestAgentBrowserSkillTextMatchesTheWrapper(t *testing.T) {
	parsed, err := skills.ParseSkillFile(agentBrowserSkillMD)
	require.NoError(t, err)
	require.Equal(t, "agent-browser", parsed.Name)
	require.LessOrEqual(t, len(parsed.Description), 600)
	require.Contains(t, parsed.Description, "local_browser")
	require.NotContains(t, parsed.Description, "ask_user",
		"the browser is visible by default; the agent must not ask headed-vs-headless")
	require.NotContains(t, parsed.Description, "<")

	body := parsed.Instructions
	for _, phrase := range []string{
		"agent-browser open", "snapshot -i", "agent-browser close",
		"agent-browser --help", "without skill_name",
	} {
		require.Contains(t, body, phrase)
	}
	require.NotContains(t, body, "ask_user",
		"the browser is visible by default; the agent must not ask headed-vs-headless")
	require.NotContains(t, body, "--headed",
		"the wrapper adds --headed itself; teaching the flag invites --headed false")
	require.Contains(t, body, "Desktop tab",
		"the skill must say where the visible browser window appears")
	require.Contains(t, body, "skills get core",
		"the skill is a discovery stub: it must point the model at the CLI's own guide")
	require.NotContains(t, body, "wk-desk")
	require.NotContains(t, body, "/opt/agent-browser")
	require.NotContains(t, body, "vault.json")
	require.NotContains(t, agentBrowserSkillMD, "wk-auth")
}

// officeSkillNames parses the embedded office packs the same way production
// does, so a broken SKILL.md shows up as a missing row here too.
func officeSkillNames() []string {
	names := make([]string, 0, len(officeSkillSources))
	for _, source := range officeSkillSources {
		raw, err := officeSkillFS.ReadFile(source)
		if err != nil {
			continue
		}
		parsed, err := skills.ParseSkillFile(string(raw))
		if err != nil {
			continue
		}
		names = append(names, parsed.Name)
	}
	return names
}

func skillRowNames(rows []*types.TenantSkillEntity) []string {
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		names = append(names, row.Name)
	}
	return names
}

func TestBuiltinSkillRowsIncludeOfficeSkillsOnEveryConfig(t *testing.T) {
	desktop := builtinSkillRows(t.Context(), &types.TenantSandboxConfig{DesktopEnabled: true}, 7, "cfg-1")
	require.Len(t, desktop, len(officeSkillSources)+1)
	require.Equal(t, "agent-browser", desktop[len(desktop)-1].Name)
	for _, row := range desktop {
		require.True(t, row.Builtin)
		require.True(t, row.Enabled)
		require.Equal(t, types.SkillStatusReady, row.Status)
		require.True(t, sandbox.IsValidSkillName(row.Name))
	}

	// 非桌面配置：办公写作技能仍然可用（纯指令包，不依赖镜像）。
	plain := builtinSkillRows(t.Context(), &types.TenantSandboxConfig{}, 7, "cfg-1")
	require.ElementsMatch(t, officeSkillNames(), skillRowNames(plain))
	require.NotContains(t, skillRowNames(plain), "agent-browser")

	// nil 配置同理：办公技能不依赖 sandbox config。
	none := builtinSkillRows(t.Context(), nil, 7, "cfg-1")
	require.ElementsMatch(t, officeSkillNames(), skillRowNames(none))
}

func TestOfficeSkillsParseAndCarryTheirCoreRules(t *testing.T) {
	expectations := map[string][]string{
		"office-gongwen": {"GB/T 9704", "请示", "特此通知", "submit_document_workflow", "python-docx"},
		"office-weekly":  {"本期完成", "下期计划", "问题与风险", "submit_document_workflow", "python-docx"},
		"office-report":  {"结论先行", "现状与数据", "下一步", "submit_document_workflow", "python-docx"},
		"office-ppt":     {"口播", "一句话结论", "一页一个信息点", "submit_document_workflow", "python-pptx"},
		"office-email":   {"主题行", "需要的行动", "全文 ≤ 200 字", "submit_document_workflow"},
		// 营销出图（任务76/A68②③⑤）：问尺寸用 ask_user、品牌规范自己查、
		// 改图走 reference_image="last" 图生图、出图后自检。
		"marketing-image": {"ask_user", "search_knowledge", "reference_image", "自检"},
		// ERP 产供销与财务分析（任务134/135）：双轨路由 + A24 屏蔽 + 采购申请草稿确认。
		"erp-analysis": {"query_external_db", "erp_create_purchase_requisition", "unit_cost_yuan", "contract_discount_rate", "ask_user"},
		// 任务153/A79 新增 8 个高频内置 Skill：各自必须保留其判定骨架与红线。
		"legal-contract-review":  {"🔴", "🟡", "🟢", "未见原文", "search_knowledge"},
		"doc-diff-compare":       {"新增", "删除", "修改", "结构调整", "search_knowledge"},
		"office-meeting-minutes": {"【待指派】", "责任人", "截止时间", "待决事项"},
		"hr-policy-advisor":      {"search_knowledge", "未收录该规定", "离职", "调岗", "授权回收"},
		"finance-expense-check":  {"search_knowledge", "不予报销", "需补材料", "超标"},
		"marketing-copywriting":  {"search_knowledge", "绝对化用语", "待补", "渠道"},
		"biz-data-briefing":      {"query_external_db", "data_analysis", "假设", "证据"},
		"project-postmortem":     {"5-Why", "系统性原因", "改进项", "不做人身评价"},
	}
	seen := map[string]bool{}
	for _, source := range officeSkillSources {
		raw, err := officeSkillFS.ReadFile(source)
		require.NoError(t, err)
		parsed, err := skills.ParseSkillFile(string(raw))
		require.NoError(t, err, source)
		require.True(t, sandbox.IsValidSkillName(parsed.Name), source)
		require.NotEmpty(t, parsed.Description, source)
		require.LessOrEqual(t, len(parsed.Description), skills.MaxDescriptionLength, source)
		require.NotEmpty(t, parsed.Instructions, source)
		require.False(t, seen[parsed.Name], "duplicate skill name %s", parsed.Name)
		seen[parsed.Name] = true
		phrases, ok := expectations[parsed.Name]
		require.True(t, ok, "unexpected skill %s", parsed.Name)
		for _, phrase := range phrases {
			require.Contains(t, parsed.Instructions, phrase, "%s must keep %q", parsed.Name, phrase)
		}
	}
	require.Len(t, seen, len(officeSkillSources))
}

// 任务153/A79：内置 Skill 总数必须达到 15（13 个纯指令包 + agent-browser 仅在
// 桌面配置追加），且新增 8 个名字逐个到位。这是「扩了 8 个」的直接断言，
// 防止有人只改 officeSkillSources 却漏改 embed 指令导致编译期静默漏项。
func TestStage5BuiltinSkillCountAndNames(t *testing.T) {
	expected := []string{
		"legal-contract-review", "doc-diff-compare", "office-meeting-minutes",
		"hr-policy-advisor", "finance-expense-check", "marketing-copywriting",
		"biz-data-briefing", "project-postmortem",
	}
	names := officeSkillNames()
	for _, want := range expected {
		require.Contains(t, names, want, "新增内置 Skill 未加载: %s", want)
	}
	require.Len(t, names, 15, "纯指令内置 Skill 应为 15 个（原 7 + 新增 8）")

	// 负对照：既有 7 个不能被改名，否则租户同名覆盖与老用户习惯一起断。
	for _, keep := range []string{
		"office-gongwen", "office-weekly", "office-report", "office-ppt",
		"office-email", "marketing-image", "erp-analysis",
	} {
		require.Contains(t, names, keep, "既有内置 Skill 被改名: %s", keep)
	}
}

// 任务153/A79：描述长度按 spec 要求控在 ≤45 词，避免目录注入膨胀输入 Token。
func TestStage5NewSkillDescriptionsStayShort(t *testing.T) {
	shortOnes := map[string]bool{
		"legal-contract-review": true, "doc-diff-compare": true,
		"office-meeting-minutes": true, "hr-policy-advisor": true,
		"finance-expense-check": true, "marketing-copywriting": true,
		"biz-data-briefing": true, "project-postmortem": true,
	}
	for _, source := range officeSkillSources {
		raw, err := officeSkillFS.ReadFile(source)
		require.NoError(t, err)
		parsed, err := skills.ParseSkillFile(string(raw))
		require.NoError(t, err, source)
		if !shortOnes[parsed.Name] {
			continue
		}
		words := len(strings.Fields(parsed.Description))
		require.LessOrEqual(t, words, 45,
			"%s 的 description 有 %d 词，超过 45 词上限", parsed.Name, words)
	}
}

// 任务153/A79③：办公 5 件套必须把「沙箱开源库导出」的指引写实，
// 且不能教模型编造下载链接（负对照）。
func TestStage5OfficeSkillsRouteRealFilesToSandboxLibraries(t *testing.T) {
	cases := map[string][]string{
		"office-gongwen": {"python-docx", "docx"},
		"office-weekly":  {"python-docx"},
		"office-report":  {"python-docx", "openpyxl"},
		"office-ppt":     {"python-pptx", "pptx"},
		"office-email":   {"python-docx"},
	}
	for _, source := range officeSkillSources {
		raw, err := officeSkillFS.ReadFile(source)
		require.NoError(t, err)
		parsed, err := skills.ParseSkillFile(string(raw))
		require.NoError(t, err, source)
		wants, ok := cases[parsed.Name]
		if !ok {
			continue
		}
		for _, want := range wants {
			require.Contains(t, parsed.Instructions, want,
				"%s 必须指明沙箱开源库 %s", parsed.Name, want)
		}
		require.Contains(t, parsed.Instructions, "submit_document_workflow",
			"%s 必须引导送审", parsed.Name)
		// 负对照：不许教模型说「点击下载」这类没有文件的假链接。
		require.NotContains(t, parsed.Instructions, "点击下载",
			"%s 不得编造下载链接", parsed.Name)
	}
}

func TestBuiltinOfficeSkillCanBeReplacedByAnInstalledOne(t *testing.T) {
	rows := []*types.TenantSkillEntity{
		{Name: "office-weekly", Enabled: true, Status: types.SkillStatusReady},
	}
	builtin := builtinOfficeSkillRows(t.Context(), 7, "cfg-1")
	merged := mergeBuiltinSkills(rows, builtin)
	count := 0
	for _, row := range merged {
		if row.Name == "office-weekly" {
			count++
			require.False(t, row.Builtin, "an installed office-weekly must win")
		}
	}
	require.Equal(t, 1, count)
	require.Len(t, merged, len(builtin))
}

// The rows must be loadable through the same source the agent uses at run
// time — a builtin row is just data until LoadSkillInstructions serves it.
func TestBuiltinOfficeSkillsAreLoadableByTheAgentSource(t *testing.T) {
	rows := builtinOfficeSkillRows(t.Context(), 7, "cfg-1")
	src := skills.NewTenantSkillSourceAt("/tmp/weknora-skills", rows, nil)

	discovered, err := src.DiscoverSkills()
	require.NoError(t, err)
	names := make([]string, 0, len(discovered))
	for _, meta := range discovered {
		names = append(names, meta.Name)
	}
	require.ElementsMatch(t, officeSkillNames(), names)

	loaded, err := src.LoadSkillInstructions("office-gongwen")
	require.NoError(t, err)
	require.True(t, loaded.Loaded)
	require.Equal(t, "office-gongwen", loaded.Name)
	require.Contains(t, loaded.Instructions, "GB/T 9704")

	loaded, err = src.LoadSkillInstructions("office-ppt")
	require.NoError(t, err)
	require.Contains(t, loaded.Instructions, "口播")

	loaded, err = src.LoadSkillInstructions("erp-analysis")
	require.NoError(t, err)
	require.Equal(t, "erp-analysis", loaded.Name)
	require.Contains(t, loaded.Instructions, "query_external_db")
	require.Contains(t, loaded.Instructions, "erp_create_purchase_requisition")
}
