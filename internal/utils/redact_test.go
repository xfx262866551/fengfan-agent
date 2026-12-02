package utils

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// 任务189/A100 终验返工（P1-1）：外呼错误脱敏的负对照。
//
// 全部断言都以"敏感值原文 0 次出现"为准——不是"看起来像打码了"。

func TestRedactURLMasksKnownSecretParams(t *testing.T) {
	cases := []struct {
		name string
		in   string
		leak string
	}{
		{
			name: "企微 gettoken",
			in:   "https://qyapi.weixin.qq.com/cgi-bin/gettoken?corpid=c_corp&corpsecret=s3cr3t-value",
			leak: "s3cr3t-value",
		},
		{
			name: "企微 user list",
			in:   "https://qyapi.weixin.qq.com/cgi-bin/user/list?access_token=tok-value&department_id=1",
			leak: "tok-value",
		},
		{
			name: "飞书 app_secret",
			in:   "https://open.feishu.cn/open-apis/auth?app_id=cli&app_secret=feishu-value",
			leak: "feishu-value",
		},
		{
			name: "大小写混合",
			in:   "https://example.com/x?CorpSecret=MixedCaseValue",
			leak: "MixedCaseValue",
		},
		{
			name: "password 参数",
			in:   "https://example.com/login?user=bob&password=hunter2",
			leak: "hunter2",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := RedactURL(tc.in)
			assert.NotContains(t, got, tc.leak, "脱敏后不得残留敏感值")
			assert.Contains(t, got, redactMask, "必须留下打码痕迹便于排障")
		})
	}
}

func TestRedactURLKeepsNonSensitiveParams(t *testing.T) {
	// 正对照：业务参数必须保留，否则错误信息失去排障价值。
	got := RedactURL("https://qyapi.weixin.qq.com/cgi-bin/user/list?access_token=tok&department_id=10")
	assert.Contains(t, got, "department_id=10")
	assert.Contains(t, got, "qyapi.weixin.qq.com")
	assert.NotContains(t, got, "tok&")
}

func TestRedactSecretsMasksURLInsideGoErrorText(t *testing.T) {
	// 这是真实形态：http.Client.Do 失败返回 *url.Error，
	// Error() 形如 `Get "URL": dial tcp: i/o timeout`。
	raw := `Get "https://qyapi.weixin.qq.com/cgi-bin/gettoken?corpid=c&corpsecret=REAL-SECRET": dial tcp 1.2.3.4:443: i/o timeout`
	got := RedactSecrets(raw)
	assert.NotContains(t, got, "REAL-SECRET")
	assert.Contains(t, got, "dial tcp", "排障信息必须保留")
	assert.Contains(t, got, "corpid=c", "非敏感参数保留")
}

func TestRedactSecretsMasksJSONForm(t *testing.T) {
	raw := `{"app_secret": "json-secret-value", "name": "研发部"}`
	got := RedactSecrets(raw)
	assert.NotContains(t, got, "json-secret-value")
	assert.Contains(t, got, "研发部", "非敏感字段保留")
}

func TestRedactErrorHandlesURLAndPlainErrors(t *testing.T) {
	t.Run("nil 透传", func(t *testing.T) {
		assert.NoError(t, RedactError(nil))
	})
	t.Run("url.Error 结构化脱敏", func(t *testing.T) {
		inner := &url.Error{
			Op:  "Get",
			URL: "https://qyapi.weixin.qq.com/cgi-bin/gettoken?corpsecret=URL-LAYER-SECRET",
			Err: errors.New("connection refused"),
		}
		got := RedactError(inner)
		assert.NotContains(t, got.Error(), "URL-LAYER-SECRET")
		assert.Contains(t, got.Error(), "connection refused")
	})
	t.Run("普通 error", func(t *testing.T) {
		got := RedactError(errors.New("call failed: access_token=PLAIN-SECRET&x=1"))
		assert.NotContains(t, got.Error(), "PLAIN-SECRET")
	})
	t.Run("包裹 error 保留上下文", func(t *testing.T) {
		wrapped := errors.New(`wecom directory: token request: Get "https://h/p?corpsecret=WRAPPED-SECRET": timeout`)
		got := RedactError(wrapped)
		assert.NotContains(t, got.Error(), "WRAPPED-SECRET")
		assert.Contains(t, got.Error(), "wecom directory: token request")
	})
}

func TestRedactSecretsEdgeCases(t *testing.T) {
	assert.Equal(t, "", RedactSecrets(""))
	assert.Equal(t, "", RedactURL(""))
	// 不含敏感参数的普通文本原样返回（不得无故改写）。
	plain := "feishu directory: contact/users failed: code=10003 invalid param"
	assert.Equal(t, plain, RedactSecrets(plain))
	// 未闭合引号也不能把后续内容整段吞掉。
	got := RedactSecrets(`access_token=abc`)
	assert.False(t, strings.Contains(got, "abc"))
}
