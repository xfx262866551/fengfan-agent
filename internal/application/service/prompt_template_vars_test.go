package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// {{变量}} 提取：中文变量名必须能识别，否则企业模板的填空小窗永远不出现。
func TestExtractPromptTemplateVariablesHandlesChinese(t *testing.T) {
	got := ExtractPromptTemplateVariables("请为 {{部门}} 起草一份关于 {{事由}} 的通知，抄送 {{ 部门 }}")
	require.Equal(t, []string{"部门", "事由"}, got, "中文变量要识别，同名只留一次")
}

// 同名变量只留一次：填空小窗出现两行同名会让人以为要填两次。
func TestExtractPromptTemplateVariablesDeduplicates(t *testing.T) {
	got := ExtractPromptTemplateVariables("{{a}} 和 {{b}} 以及 {{a}}")
	require.Equal(t, []string{"a", "b"}, got)
}

// 没有变量时返回 nil（而不是空串切片），落库时由 Encode 统一成 "[]"。
func TestExtractPromptTemplateVariablesEmpty(t *testing.T) {
	require.Nil(t, ExtractPromptTemplateVariables("没有任何占位的正文"))
	require.Nil(t, ExtractPromptTemplateVariables(""))
	// 单花括号不是变量，不能被误提取。
	require.Nil(t, ExtractPromptTemplateVariables("模板 {name} 不是变量写法"))
	// 空名 {{}} 必须忽略。
	require.Nil(t, ExtractPromptTemplateVariables("空变量 {{}} 与 {{   }}"))
}

// 编解码往返：nil → "[]" → nil，稳定且不出现 null。
func TestPromptTemplateVariableEncodeDecodeRoundTrip(t *testing.T) {
	require.Equal(t, "[]", EncodePromptTemplateVariables(nil))
	require.Equal(t, "[]", EncodePromptTemplateVariables([]string{}))
	require.Equal(t, `["a","b"]`, EncodePromptTemplateVariables([]string{"a", "b"}))

	require.Nil(t, DecodePromptTemplateVariables(""))
	require.Nil(t, DecodePromptTemplateVariables("[]"))
	require.Nil(t, DecodePromptTemplateVariables("null"))
	require.Equal(t, []string{"a", "b"}, DecodePromptTemplateVariables(`["a","b"]`))

	// 脏数据不 panic：解析失败返回 nil，模板正文仍可用。
	require.Nil(t, DecodePromptTemplateVariables("not json"))
	require.Nil(t, DecodePromptTemplateVariables(`{"a":1}`))
	// 库里被手改成含空串/重复的数组，读出来同样裁空去重。
	require.Equal(t, []string{"a"}, DecodePromptTemplateVariables(`["a","","a","  "]`))
}

// 渲染：提供值就替换，未提供的保持 {{原文}}。
// 保持不变是刻意的——静默留空会让发出的问题缺一个限定词却看不出来。
func TestRenderPromptTemplateKeepsUnfilledVariables(t *testing.T) {
	body := "请为 {{部门}} 起草关于 {{事由}} 的通知"
	got := RenderPromptTemplate(body, map[string]string{"部门": "研发部"})
	require.Equal(t, "请为 研发部 起草关于 {{事由}} 的通知", got,
		"未提供的变量必须原样保留，方便用户发现漏填")

	// 全部提供 → 全部替换，且带空格写法也能替换。
	got = RenderPromptTemplate("{{ 部门 }} - {{事由}}", map[string]string{"部门": "市场部", "事由": "年会"})
	require.Equal(t, "市场部 - 年会", got)

	// 空 map → 原样返回。
	require.Equal(t, body, RenderPromptTemplate(body, nil))
	require.Equal(t, body, RenderPromptTemplate(body, map[string]string{}))
}

func TestSortedPromptTemplateVariables(t *testing.T) {
	require.Equal(t, []string{"a", "b", "c"}, sortedPromptTemplateVariables([]string{"c", "a", "b"}))
}
