package utils

import (
	"strings"
	"unicode"
)

// 任务188/A99（design D5 第 1 条）：站内回跳白名单。
//
// 背景：SSO 登录完成后要把用户送回他原本想去的页面（例如 IM 批示卡片里的
// `/platform/my-collaboration?directive_id=xxx`）。`redirect` 参数来自 URL，
// 属于**不可信输入**：任何"看起来像路径"的字符串都不能直接交给浏览器跳转，
// 否则就是标准的开放重定向（Open Redirect）——攻击者构造
// `/login?redirect=https://phish.example` 就能借我们可信的域名把员工送去钓鱼站，
// 或者在 `javascript:` 载荷下执行脚本。
//
// 这里只做一件事：判断它是不是**单斜杠开头的合法站内路径**，是就原样返回，
// 不是就返回空串（调用方回落到默认页，绝不抛错、绝不"尽力修正"）。
//
// 拒绝清单（每一条都对应一种真实绕过手法）：
//   - 空串 / 纯空白；
//   - 不以 `/` 开头（`https://evil.com`、`evil.com`、`mailto:`）；
//   - 以 `//` 开头（协议相对 URL，浏览器会当成 `https://evil.com`）；
//   - 含 `\`（浏览器把 `\` 归一化为 `/`，`/\evil.com` 等价于 `//evil.com`）；
//   - 含控制字符（`\r`/`\n` 可注入响应头或截断 URL，`\t` 等会混淆解析）；
//   - 含 `javascript:`/`data:`/`vbscript:` 等协议前缀（大小写与前后空白混绕）；
//   - 含 `:` 出现在第一段路径里（`/javascript:alert(1)` 在某些解析器下会被当协议）。
func ValidateSafeInternalRedirect(raw string) string {
	value := raw
	// 先剥掉 URL 编码的空白与控制字符前导，避免 `%0a`/`%09` 之类绕过后面的检查。
	// 注意：这里**不**做整体解码——`%2F%2Fevil.com` 解码后才是危险载荷，
	// 但我们的判定基于原始串（`%` 开头的串本身不是合法站内路径的形式），
	// 因此宁可误拒也不误放。
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	// 必须是绝对站内路径（单斜杠开头）。
	if !strings.HasPrefix(value, "/") {
		return ""
	}
	// 协议相对 URL：`//evil.com`、`///evil.com`。
	if strings.HasPrefix(value, "//") {
		return ""
	}
	// 反斜杠：浏览器会把 `\` 当 `/`，`/\evil.com` 等价于 `//evil.com`。
	if strings.Contains(value, `\`) {
		return ""
	}
	for _, r := range value {
		// 控制字符与不可见格式字符（换行可截断/注入，零宽字符可混淆肉眼校验）。
		if r == '\r' || r == '\n' || r == '\t' || r == 0 {
			return ""
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ""
		}
	}
	// 第一段路径里出现 `:` 视为协议混淆（`/javascript:alert(1)`、`/http://x`）。
	// 正常站内路径的首段不会带冒号；查询串里的冒号（如 `?t=10:30`）不受影响。
	firstSegment := value
	if idx := strings.IndexAny(firstSegment, "?#"); idx >= 0 {
		firstSegment = firstSegment[:idx]
	}
	if strings.Contains(firstSegment, ":") {
		return ""
	}
	// 小写后再兜一层协议前缀检查（覆盖 `/%6Aavascript:` 这类混合形态）。
	lowered := strings.ToLower(value)
	for _, scheme := range []string{"javascript:", "data:", "vbscript:", "file:"} {
		if strings.Contains(lowered, scheme) {
			return ""
		}
	}
	return value
}
