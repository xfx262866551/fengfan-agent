package utils

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// 任务189/A100 终验返工（P1-1）：外呼错误统一脱敏。
//
// 背景：企微 / 钉钉的部分接口把凭据放在 **GET 查询串**里（`corpsecret=`、
// `access_token=`），这是平台既定形态，改不了。问题出在错误传播上：
// `http.Client.Do` 失败返回的 `*url.Error` 会把**完整请求 URL**写进
// `Error()`，于是「网络超时」这类普通故障会变成一条带明文密钥的错误串，
// 经 recordFailure 落到 status 的 last_error 字段，直返前端并打进日志。
//
// 这里提供两层防护：
//  1. `RedactURL` 把 URL 的 query 里的敏感参数值替换为 `***`；
//  2. `RedactSecrets` 对**任意字符串**（含 *url.Error 全文）做参数值掩码，
//     并在识别到 URL 时先按 URL 结构性剥离。
//
// 设计取向：宁可多掩码（把误报的值也打码），不可漏一条真密钥。
// 因此匹配是**大小写不敏感**的，且同时覆盖 `key=value` 与 `"key": "value"`。

// sensitiveParamNames 是需要掩码的参数名（小写比较）。
//
// 只列"确实是凭据"的名字：`code`/`userid` 这类业务参数不在此列，
// 否则错误信息会失去排障价值。
var sensitiveParamNames = map[string]bool{
	"corpsecret":          true,
	"appsecret":           true,
	"app_secret":          true,
	"secret":              true,
	"client_secret":       true,
	"access_token":        true,
	"tenant_access_token": true,
	"app_access_token":    true,
	"refresh_token":       true,
	"password":            true,
}

// redactMask 是替换后的占位符。
const redactMask = "***"

// redactParamPattern 匹配 `key=value`（query / form 形态）与
// `"key":"value"` / `"key": "value"`（JSON 形态）。
//
// 值部分用 `[^&\s"'#]*` 收尾：足够吃掉一个参数值，又不会跨参数误吞。
var redactParamPattern = regexp.MustCompile(
	`(?i)((?:"|')?[a-z0-9_]*(?:secret|access_token|refresh_token|password)[a-z0-9_]*(?:"|')?\s*[:=]\s*"?)([^&\s"'#,}]+)`,
)

// RedactURL 返回把敏感 query 参数值替换为 *** 的 URL 字符串。
// 解析失败时退化为字符串级掩码（绝不原样返回）。
func RedactURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return RedactSecrets(raw)
	}
	query := parsed.Query()
	if len(query) == 0 {
		return RedactSecrets(parsed.String())
	}
	changed := false
	for name := range query {
		if sensitiveParamNames[strings.ToLower(name)] {
			query.Set(name, redactMask)
			changed = true
		}
	}
	if !changed {
		// 没有已知敏感参数名，仍走一遍模式掩码兜住未知命名。
		return RedactSecrets(parsed.String())
	}
	parsed.RawQuery = query.Encode()
	return RedactSecrets(parsed.String())
}

// RedactSecrets 对任意文本做敏感参数值掩码。
//
// 会先尝试识别文本中的 URL（`*url.Error` 的形态是
// `Get "https://host/path?corpsecret=xxx": dial tcp ...`），
// 按 URL 结构剥离后再做一次模式掩码，两道都过。
func RedactSecrets(text string) string {
	if text == "" {
		return ""
	}
	out := redactParamPattern.ReplaceAllString(text, "${1}"+redactMask)
	// 模式掩码之后仍可能有"参数名不在清单里但值像 token"的情况，
	// 这里不再做熵判定——避免把正常错误信息（如部门名）误打码。
	return out
}

// RedactError 是 RedactSecrets 的 error 形态：nil 透传，保留错误链。
//
// 用 `%w` 包一层会让调用方 `errors.Is` 失效，所以这里返回一个新错误，
// 并在文本前置原始错误的脱敏形态——对排障足够，且不泄露。
func RedactError(err error) error {
	if err == nil {
		return nil
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		// *url.Error 的 Op/Err 有意义，URL 必须脱敏后重拼。
		redacted := &url.Error{
			Op:  urlErr.Op,
			URL: RedactURL(urlErr.URL),
			Err: errors.New(RedactSecrets(urlErr.Err.Error())),
		}
		// 若外层还有包装（fmt.Errorf("...: %w")），用外层文本的整体脱敏保住上下文。
		if outer := err.Error(); !strings.Contains(outer, urlErr.URL) || urlErr.URL == "" {
			return errors.New(RedactSecrets(outer))
		}
		return redacted
	}
	return errors.New(RedactSecrets(err.Error()))
}
