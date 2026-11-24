package service

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
)

// promptTemplateVariableRe 匹配 {{变量名}}。
//
// 变量名允许中文：企业模板里写「{{合同名称}}」「{{部门}}」是常态，只认
// [A-Za-z0-9_] 会让绝大多数中文模板提取不出变量，填空小窗就永远不出现。
// 首尾空格允许存在（{{ 合同名称 }}），提取时裁掉。
var promptTemplateVariableRe = regexp.MustCompile(`\{\{\s*([^{}\s][^{}]*?)\s*\}\}`)

// ExtractPromptTemplateVariables 从正文里抽出全部 {{变量}}，去重后按首次出现
// 顺序返回。同名变量只留一次：填空小窗里同一个变量出现两行会让人以为要填两次。
func ExtractPromptTemplateVariables(body string) []string {
	matches := promptTemplateVariableRe.FindAllStringSubmatch(body, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		name := strings.TrimSpace(m[1])
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

// EncodePromptTemplateVariables 把变量名列表编成落库用的 JSON 数组。
// nil 编码成 "[]" 而不是 "null"：库列默认值就是 '[]'，保持两种来源同形。
func EncodePromptTemplateVariables(names []string) string {
	if len(names) == 0 {
		return "[]"
	}
	if encoded, err := json.Marshal(names); err == nil {
		return string(encoded)
	}
	return "[]"
}

// DecodePromptTemplateVariables 解析落库的 JSON 数组；脏数据返回 nil 而不是报错。
// 模板正文本身仍可用，变量解析失败不该让整个列表读不出来。
//
// 空结果统一返回 nil（而不是空切片）：调用方与 JSON 输出都只需要「没有变量」
// 这一个语义，nil 与 []string{} 两种形态并存只会让序列化结果一会是 null
// 一会是 []，前端得多写一个判空分支。
func DecodePromptTemplateVariables(encoded string) []string {
	encoded = strings.TrimSpace(encoded)
	if encoded == "" || encoded == "null" {
		return nil
	}
	var names []string
	if err := json.Unmarshal([]byte(encoded), &names); err != nil {
		return nil
	}
	// 库里可能被人手改成含空串/重复的数组，读出来同样去重裁空。
	seen := make(map[string]bool, len(names))
	out := make([]string, 0, len(names))
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// RenderPromptTemplate 把 {{变量}} 按给定取值替换成正文。
// 未提供的变量保持原样：宁可让用户看到 {{部门}} 知道漏填，也不要静默留空
// 导致发出的问题缺一个限定词却看不出来。
func RenderPromptTemplate(body string, values map[string]string) string {
	if len(values) == 0 {
		return body
	}
	return promptTemplateVariableRe.ReplaceAllStringFunc(body, func(match string) string {
		sub := promptTemplateVariableRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		name := strings.TrimSpace(sub[1])
		v, ok := values[name]
		if !ok {
			return match
		}
		return v
	})
}

// sortedPromptTemplateVariables 返回排序后的变量名，仅用于测试与稳定输出。
func sortedPromptTemplateVariables(names []string) []string {
	out := append([]string(nil), names...)
	sort.Strings(out)
	return out
}
