package utils

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务188/A99：站内回跳白名单的**正负对照**。
//
// 负对照是这条函数的全部意义：开放重定向是"看起来能用"的典型缺陷——
// 正常路径一路通畅，只有攻击载荷没被挡住时才出问题。所以这里逐条钉死
// 已知的绕过手法，且断言"非法输入返回空串"而不是"尽力修正后返回一个近似值"
// （后者会把 `https://evil.com` 修成 `/evil.com` 之类的伪安全结果）。

func TestValidateSafeInternalRedirectAcceptsInternalPaths(t *testing.T) {
	cases := []string{
		"/platform/chat",
		"/platform/my-collaboration?directive_id=abc-123",
		"/platform/my-collaboration?directive_id=abc&tab=reply",
		"/platform/settings#section=profile",
		"/",
		"/platform/office",
		// 查询串里的冒号是合法数据（时间/URL 参数），不该被协议检查误伤。
		"/platform/logs?since=2026-12-02T10:30:00Z",
	}
	for _, raw := range cases {
		assert.Equal(t, raw, ValidateSafeInternalRedirect(raw), "合法站内路径必须原样返回：%q", raw)
	}
}

func TestValidateSafeInternalRedirectRejectsOpenRedirectPayloads(t *testing.T) {
	cases := []struct {
		raw    string
		reason string
	}{
		{"", "空串"},
		{"   ", "纯空白"},
		{"https://evil.com", "绝对外部 URL"},
		{"http://evil.com/phish", "绝对外部 URL（http）"},
		{"//evil.com", "协议相对 URL"},
		{"///evil.com", "三斜杠协议相对 URL"},
		{`/\evil.com`, "反斜杠归一化绕过"},
		{`/platform\..\..\evil`, "反斜杠路径穿越"},
		{"javascript:alert(1)", "javascript 协议（无前导斜杠）"},
		{"/javascript:alert(1)", "首段含冒号伪装协议"},
		{"/JaVaScRiPt:alert(1)", "大小写混绕"},
		{"data:text/html,<script>alert(1)</script>", "data 协议"},
		{"/data:text/html,<script>alert(1)</script>", "首段含冒号的 data 协议"},
		{"vbscript:msgbox(1)", "vbscript 协议"},
		{"/\r\nLocation: https://evil.com", "CRLF 响应头注入"},
		{"/platform/chat\nhttps://evil.com", "换行截断"},
		{" /platform/chat", "前导空格（TrimSpace 后合法，但这里断言的是归一后的形态）"},
		{"evil.com", "裸域名"},
		{"mailto:a@b.c", "mailto 协议"},
	}
	for _, tc := range cases {
		got := ValidateSafeInternalRedirect(tc.raw)
		switch tc.raw {
		case " /platform/chat":
			// 前导空格会被 TrimSpace 去掉，剩下的是合法站内路径。
			assert.Equal(t, "/platform/chat", got, tc.reason)
		default:
			assert.Equal(t, "", got, "必须拒绝（%s）：%q", tc.reason, tc.raw)
		}
	}
}

// 尾随空白属于可安全归一化的输入：TrimSpace 后仍是合法站内路径，
// 与"前导空格"同理，不应误拒（否则 IM 卡片链接带尾空格会登不进去）。
func TestValidateSafeInternalRedirectTrimsSurroundingWhitespace(t *testing.T) {
	assert.Equal(t, "/platform/chat", ValidateSafeInternalRedirect("/platform/chat\t"))
	assert.Equal(t, "/platform/chat", ValidateSafeInternalRedirect("  /platform/chat  "))
	assert.Equal(t, "/platform/chat", ValidateSafeInternalRedirect("\n/platform/chat"))
	// 但夹在中间的换行仍是拒绝项（可截断 URL）。
	assert.Equal(t, "", ValidateSafeInternalRedirect("/platform/chat\nhttps://evil.com"))
}

func TestValidateSafeInternalRedirectNeverReturnsNonSlashResult(t *testing.T) {
	// 不变量：返回值要么是空串，要么以单个 `/` 开头（绝不返回 `//`）。
	for _, raw := range []string{
		"/ok", "//bad", "https://bad", "/a?b=1", "/a#c", "", "  /pad  ",
		"/\u200bzero-width", "/%2F%2Fevil.com",
	} {
		got := ValidateSafeInternalRedirect(raw)
		if got == "" {
			continue
		}
		assert.True(t, strings.HasPrefix(got, "/"), "返回值必须站内：%q -> %q", raw, got)
		assert.False(t, strings.HasPrefix(got, "//"), "返回值不得为协议相对：%q -> %q", raw, got)
	}
}

func TestOIDCStateCarriesAndVerifiesRedirectPath(t *testing.T) {
	state, err := SignOIDCState(&OIDCStatePayload{
		Nonce:        "nonce-1",
		RedirectURI:  "https://ff.example/api/v1/auth/feishu/callback",
		Mode:         "login",
		RedirectPath: "/platform/my-collaboration?directive_id=d-1",
	})
	require.NoError(t, err)

	payload, err := VerifyOIDCState(state)
	require.NoError(t, err)
	assert.Equal(t, "/platform/my-collaboration?directive_id=d-1", payload.RedirectPath,
		"RedirectPath 必须能随签名载荷往返")

	// 篡改 payload 里的 RedirectPath 必须验签失败。
	//
	// 注意：state 是 base64url(payload).base64url(hmac)，直接做字符串替换
	// 不会命中（载荷已编码）。这里按真实攻击路径构造：解码 payload、
	// 改字段、重新编码，但保留原签名。
	parts := strings.Split(state, ".")
	require.Len(t, parts, 2)
	rawPayload, err := base64.RawURLEncoding.DecodeString(parts[0])
	require.NoError(t, err)
	tamperedPayload := bytes.Replace(rawPayload, []byte("directive_id=d-1"), []byte("directive_id=d-2"), 1)
	require.NotEqual(t, rawPayload, tamperedPayload, "篡改必须真的改到字节")
	tampered := base64.RawURLEncoding.EncodeToString(tamperedPayload) + "." + parts[1]
	_, err = VerifyOIDCState(tampered)
	assert.Error(t, err, "篡改 RedirectPath 必须破坏 HMAC")

	// 负对照：连签名一起重算就变成"合法签名的新载荷"，这属于服务端重新签发，
	// 不是客户端篡改——所以这里只断言原签名无法复用，不把重签当绕过。
	_, err = VerifyOIDCState(state)
	require.NoError(t, err)
}
