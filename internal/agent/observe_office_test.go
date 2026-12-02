package agent

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// 任务191/A102 定点返工（P1-B）：办公室白名单视图在 runtime context 里的
// 渲染。隐私白名单铁律要求这里**物理上**只出现视图模式/分区/部门名/工位名，
// 绝不能出现正文、prompt、个人库名或文件路径。

func TestWritePageContextOfficeWhitelist(t *testing.T) {
	var sb strings.Builder
	writePageContext(&sb, &PageContextInfo{
		Page:    "office_collaboration",
		Section: "3d",
		Office: &PageContextOffice{
			ViewMode:     "3d",
			CampusView:   "department",
			DeptTenantID: 11,
			DeptName:     `研发 <部> "A"`,
			SeatUserID:   "u-lisi",
			SeatName:     `李四 & "B"`,
			SeatKind:     "human",
		},
	})
	got := sb.String()

	assert.Contains(t, got, `page="office_collaboration" section="3d"`,
		"数字开头的段名必须原样进入 page_context 属性")
	assert.Contains(t, got, `<office view_mode="3d" campus_view="department">`)
	assert.Contains(t, got,
		`<department tenant_id="11" name="研发 &lt;部&gt; &quot;A&quot;" />`,
		"部门展示名必须 XML 转义")
	assert.Contains(t, got,
		`<selected_seat user_id="u-lisi" name="李四 &amp; &quot;B&quot;" kind="human" />`,
		"工位名必须 XML 转义")
	assert.Contains(t, got, "this seat",
		"note 必须告诉模型 \"this seat\" 指的就是这里")
}

func TestWritePageContextOfficeOmitsEmpty(t *testing.T) {
	var sb strings.Builder
	writePageContext(&sb, &PageContextInfo{
		Page:   "office_collaboration",
		Office: &PageContextOffice{},
	})
	got := sb.String()
	assert.NotContains(t, got, "<office")
	assert.NotContains(t, got, "selected_seat")
	assert.Contains(t, got, `page="office_collaboration"`,
		"空办公室结构不应吞掉页面标识本身")
}

func TestWritePageContextOfficeNoRawTextFields(t *testing.T) {
	var sb strings.Builder
	writePageContext(&sb, &PageContextInfo{
		Page:    "office_collaboration",
		Section: "list",
		Office: &PageContextOffice{
			ViewMode: "list", CampusView: "overview", DeptName: "市场部",
			SeatUserID: "u-1", SeatName: "王五", SeatKind: "ai_agent",
		},
	})
	// 只检查办公室结构的**标签行**：note 是给模型的说明文字（"no content"
	// 之类的措辞本身不是泄露），标签行才是数据面。
	var structured strings.Builder
	for _, line := range strings.Split(sb.String(), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "<office") || strings.HasPrefix(trimmed, "<department") ||
			strings.HasPrefix(trimmed, "<selected_seat") || strings.HasPrefix(trimmed, "</office") {
			structured.WriteString(trimmed)
		}
	}
	got := strings.ToLower(structured.String())
	if got == "" {
		t.Fatal("办公室结构未渲染，测试前提不成立")
	}
	for _, forbidden := range []string{"prompt", "answer", "file_name", "file_path", "kb_name", "content"} {
		assert.NotContains(t, got, forbidden,
			"办公室结构不得含 %q：白名单只有视图/部门/工位名与 ID", forbidden)
	}
}

// 段名 3d/2d 是办公室视图模式；旧的 IsPageContextSection 只接受字母开头，
// 会让 section 被静默清空。这里锁住服务层结果（types 侧单测见 service 包）。
func TestWritePageContextOfficeTwoD(t *testing.T) {
	var sb strings.Builder
	writePageContext(&sb, &PageContextInfo{
		Page:    "office_collaboration",
		Section: "2d",
		Office:  &PageContextOffice{ViewMode: "2d"},
	})
	got := sb.String()
	assert.Contains(t, got, `section="2d"`)
	assert.Contains(t, got, `<office view_mode="2d">`)
}
