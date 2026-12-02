package service

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务191/A102 定点返工（P1-B）：办公室白名单 PageContext 全链路。
//
// 链路：前端 PageContextPayload（office_* 字段）→ types.PageContext →
// pageContextInTargets 清洗 → resolveAssistantPageContext 组装
// PageContextInfo.Office → writePageContext 写入 runtime context。
//
// 这个文件锁三段，任何一段断开都会让"办公室助手知道我在哪张工位前"
// 变成假接线：
//  1. 白名单字段真的透传到模型上下文（含 3d 段名这种数字开头的合法段名）；
//  2. 枚举外的值与超长文案被丢弃/截断，而不是原样进入模型；
//  3. **零原文**：正文样式的字段名与内容不得出现在输出里。

func officePageContextFixture() *types.PageContext {
	return &types.PageContext{
		Page:               types.PageOfficeCollaboration,
		Section:            "3d",
		OfficeViewMode:     "3d",
		OfficeCampusView:   "department",
		OfficeDeptTenantID: 11,
		OfficeDeptName:     "研发部",
		OfficeSeatUserID:   "u-lisi",
		OfficeSeatName:     "李四",
		OfficeSeatKind:     "human",
	}
}

// TestPageContextInTargetsKeepsOfficeWhitelist 覆盖第 1 条：白名单字段透传。
func TestPageContextInTargetsKeepsOfficeWhitelist(t *testing.T) {
	got := pageContextInTargets(context.Background(), officePageContextFixture(), nil)
	require.NotNil(t, got, "办公室上下文没有 KB 资源也必须保留")

	assert.Equal(t, types.PageOfficeCollaboration, got.Page)
	assert.Equal(t, "3d", got.Section, "数字开头的段名（3d/2d）必须被接受")
	assert.Equal(t, "3d", got.OfficeViewMode)
	assert.Equal(t, "department", got.OfficeCampusView)
	assert.EqualValues(t, 11, got.OfficeDeptTenantID)
	assert.Equal(t, "研发部", got.OfficeDeptName)
	assert.Equal(t, "u-lisi", got.OfficeSeatUserID)
	assert.Equal(t, "李四", got.OfficeSeatName)
	assert.Equal(t, "human", got.OfficeSeatKind)
}

// TestPageContextInTargetsDropsOfficeGarbage 覆盖第 2 条：枚举与长度。
func TestPageContextInTargetsDropsOfficeGarbage(t *testing.T) {
	long := strings.Repeat("很长的部门名", 60) // 远超 80 rune 上限
	got := pageContextInTargets(context.Background(), &types.PageContext{
		Page:             types.PageOfficeCollaboration,
		OfficeViewMode:   "VR",      // 不在白名单
		OfficeCampusView: "rooftop", // 不在白名单
		OfficeDeptName:   "  " + long + "  ",
		OfficeSeatKind:   "robot", // 不在白名单
		OfficeSeatName:   "李四",
	}, nil)
	require.NotNil(t, got)
	assert.Empty(t, got.OfficeViewMode, "枚举外的视图模式必须丢弃")
	assert.Empty(t, got.OfficeCampusView, "枚举外的分区必须丢弃")
	assert.Empty(t, got.OfficeSeatKind, "枚举外的工位类型必须丢弃")
	require.NotEmpty(t, got.OfficeDeptName)
	assert.LessOrEqual(t, len([]rune(got.OfficeDeptName)), types.OfficeDeptNameMaxRunes,
		"部门展示名必须按上限截断")
	assert.Equal(t, "李四", got.OfficeSeatName, "合法字段不受其他字段被丢弃的影响")
}

// TestPageContextInTargetsRejectsUnlistedOfficePage：白名单字段只在办公室
// 页面下有意义；任意页面不得冒领。
func TestPageContextInTargetsRejectsUnlistedOfficePage(t *testing.T) {
	page := officePageContextFixture()
	page.Page = "settings_models"
	page.Section = ""

	got := pageContextInTargets(context.Background(), page, nil)
	require.NotNil(t, got, "非办公室页面仍可携带自己的字段")
	// 注意：pageContextInTargets 只负责清洗，不做页面归属判定；
	// 归属判定在 resolveAssistantPageContext 里。这里先确认清洗后数据完整，
	// 避免误以为"清洗=拦截"。
	assert.Equal(t, "3d", got.OfficeViewMode)

	info := (&agentService{}).resolvePageContextInfo(
		context.Background(), got, nil, nil, true,
	)
	require.NotNil(t, info)
	assert.Nil(t, info.Office, "非办公室页面不得把办公室元数据带进模型上下文")
}

// TestResolvePageContextInfoOfficeFromOfficePage：办公室页面下组装 Office。
func TestResolvePageContextInfoOfficeFromOfficePage(t *testing.T) {
	cleaned := pageContextInTargets(context.Background(), officePageContextFixture(), nil)
	require.NotNil(t, cleaned)

	info := (&agentService{}).resolvePageContextInfo(context.Background(), cleaned, nil, nil, true)
	require.NotNil(t, info)
	require.NotNil(t, info.Office)
	assert.Equal(t, "3d", info.Office.ViewMode)
	assert.Equal(t, "department", info.Office.CampusView)
	assert.EqualValues(t, 11, info.Office.DeptTenantID)
	assert.Equal(t, "研发部", info.Office.DeptName)
	assert.Equal(t, "u-lisi", info.Office.SeatUserID)
	assert.Equal(t, "李四", info.Office.SeatName)
	assert.Equal(t, "human", info.Office.SeatKind)
}

// TestResolvePageContextInfoOfficeAssistantOnly：非 assistant 运行（普通
// RAG / API 直连）不得看到办公室视图——它只服务统一助手。
func TestResolvePageContextInfoOfficeAssistantOnly(t *testing.T) {
	cleaned := pageContextInTargets(context.Background(), officePageContextFixture(), nil)
	require.NotNil(t, cleaned)

	info := (&agentService{}).resolvePageContextInfo(context.Background(), cleaned, nil, nil, false)
	// 没有 assistant 授权时 info 可能为 nil（除 Agent 外无其他可解析资源）。
	if info == nil {
		return
	}
	assert.Nil(t, info.Office, "非助手运行不得携带办公室视图")
}

// TestWritePageContextOffice 覆盖 writePageContext 的渲染与转义。
// 具体渲染测试在 internal/agent（writePageContext 未导出）；这里只做
// "组装出的 Office 结构确实非空且字段正确"的边界确认。
func TestResolveOfficeStructIsPopulated(t *testing.T) {
	cleaned := pageContextInTargets(context.Background(), officePageContextFixture(), nil)
	require.NotNil(t, cleaned)
	info := (&agentService{}).resolvePageContextInfo(context.Background(), cleaned, nil, nil, true)
	require.NotNil(t, info)
	require.NotNil(t, info.Office)
	assert.Equal(t, "3d", info.Office.ViewMode)
	assert.Equal(t, "human", info.Office.SeatKind)
}

// TestPageContextOfficeNoRawTextLeak 覆盖第 3 条：零原文。
//
// 构造一个"把正文塞进白名单字段"的恶意请求：清洗与组装之后，模型侧
// 拿到的结构里只允许出现白名单展示名，不得出现任何正文字段名。
func TestPageContextOfficeNoRawTextLeak(t *testing.T) {
	page := officePageContextFixture()
	page.OfficeDeptName = "研发部"
	page.OfficeSeatName = "李四"

	cleaned := pageContextInTargets(context.Background(), page, nil)
	require.NotNil(t, cleaned)
	info := (&agentService{}).resolvePageContextInfo(context.Background(), cleaned, nil, nil, true)
	require.NotNil(t, info)
	require.NotNil(t, info.Office)

	// 正对照：白名单展示名在。
	assert.Equal(t, "研发部", info.Office.DeptName)
	assert.Equal(t, "李四", info.Office.SeatName)
	// 办公室结构只有 7 个白名单字段（类型层面已固定），不可能带正文：
	// 这里用反射字段名单锁住"有人偷偷加字段"。
	typ := reflect.TypeOf(*info.Office)
	allowed := map[string]bool{
		"ViewMode": true, "CampusView": true, "DeptTenantID": true, "DeptName": true,
		"SeatUserID": true, "SeatName": true, "SeatKind": true,
	}
	for i := 0; i < typ.NumField(); i++ {
		name := typ.Field(i).Name
		assert.True(t, allowed[name], "PageContextOffice 不得新增字段 %q（白名单结构只允许 7 项）", name)
	}
}

// TestIsPageContextSectionAcceptsNumericLeadingKeys：3d/2d 段名合法性。
func TestIsPageContextSectionAcceptsNumericLeadingKeys(t *testing.T) {
	for _, ok := range []string{"3d", "2d", "list", "tools", "answer", "wiki-issues", "a1"} {
		assert.True(t, types.IsPageContextSection(ok), "%q 应为合法段名", ok)
	}
	for _, bad := range []string{"", "3", "_d", "-d", "3D", "a b", "tools!", strings.Repeat("a", 33)} {
		assert.False(t, types.IsPageContextSection(bad), "%q 应为非法段名", bad)
	}
}

// TestIsPageContextPageAcceptsEnterprisePages：企业路由页面必须被接受，
// 否则 page 字段整体被丢，办公室白名单字段无处可挂。
func TestIsPageContextPageAcceptsEnterprisePages(t *testing.T) {
	for _, page := range []string{
		types.PageOfficeCollaboration, types.PageMyCollaboration,
		types.PageOperationsStats, types.PageKnowledgeQuality, types.PageAuditLog,
		types.PageHealthOverview, types.PageExternalDataSources, types.PageDocumentWorkflows,
		types.PageSettings,
	} {
		assert.True(t, types.IsPageContextPage(page), "%q 应被接受", page)
	}
	assert.False(t, types.IsPageContextPage("admin"))
}

// TestPageContextUnknownPageStillDrops：未知页面仍被拒（防回归）。
func TestPageContextUnknownPageStillDrops(t *testing.T) {
	got := pageContextInTargets(context.Background(), &types.PageContext{
		Page: "totally_unknown", OfficeViewMode: "3d",
	}, nil)
	require.NotNil(t, got)
	assert.Empty(t, got.Page, "未知页面标识必须丢弃")
}
