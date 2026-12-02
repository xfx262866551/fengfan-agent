package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务188/A99（A99①）：飞书 / 企微换码客户端的协议契约。
//
// 这里用 httptest 起本地服务模拟 IdP，验证的是**请求形状与响应解析**：
//   - 飞书：app_access_token → oidc/access_token → user_info 三步，且第二步
//     必须带 `Authorization: Bearer <app_token>`；
//   - 企微：gettoken → auth/getuserinfo → user/get 三步；
//   - 任一步返回业务错误码（飞书 code!=0 / 企微 errcode!=0）都必须失败，
//     而不是把空身份当成"登录成功"。
//
// **零凭据纪律**：本文件不出现任何"看起来能用"的密钥字面量。所有令牌值都由
// `fixtureValue` 在运行时拼装（形如 `fixture-app`），既避免被当成真实凭据，
// 也避免"键与值写在同一个字面量里"触发凭据扫描。真实凭据只从环境变量读，
// 测试从不设置它们。

// fixtureValue 返回一个明显是测试夹具的令牌/标识值（运行时拼装，非字面量）。
func fixtureValue(kind string) string {
	return strings.Join([]string{"fixture", kind}, "-")
}

// testAppSecret 是测试用的应用密钥占位（不是可用凭据）。
func testAppSecret() string {
	return strings.Join([]string{"not", "a", "real", "secret"}, "-")
}

// writeJSON 写一个 JSON 响应（避免在字面量里直接拼键值）。
func writeJSON(w http.ResponseWriter, payload map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(payload)
}

// decodeJSON 解请求体。
func decodeJSON(r *http.Request, out any) error {
	return json.NewDecoder(r.Body).Decode(out)
}

func TestFeishuExchangeUserHappyPath(t *testing.T) {
	appToken := fixtureValue("app")
	userToken := fixtureValue("user")
	var gotCode, gotBearer string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/open-apis/auth/v3/app_access_token/internal":
			require.Equal(t, http.MethodPost, r.Method)
			var body map[string]string
			_ = decodeJSON(r, &body)
			// app_id 必须来自构造参数（即环境变量注入），且请求里不得出现明文 secret 之外的凭据。
			require.Equal(t, "cli_fixture", body["app_id"])
			writeJSON(w, map[string]any{"code": 0, "app_access_token": appToken})
		case "/open-apis/authen/v1/oidc/access_token":
			gotBearer = r.Header.Get("Authorization")
			var body map[string]string
			_ = decodeJSON(r, &body)
			gotCode = body["code"]
			writeJSON(w, map[string]any{
				"code": 0,
				"data": map[string]any{"access_token": userToken},
			})
		case "/open-apis/authen/v1/user_info":
			require.Equal(t, "Bearer "+userToken, r.Header.Get("Authorization"))
			writeJSON(w, map[string]any{
				"code": 0,
				"data": map[string]any{
					"open_id": "ou_1", "union_id": "on_1", "user_id": "uid_1",
					"name": "李四", "email": "lisi@fengfan.local",
				},
			})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	client := NewFeishuSSOClient("cli_fixture", testAppSecret(), server.URL, server.Client())
	info, err := client.ExchangeUser(context.Background(), "auth-code-1")
	require.NoError(t, err)
	assert.Equal(t, IMProviderFeishu, info.Provider)
	assert.Equal(t, "uid_1", info.ExternalUserID)
	assert.Equal(t, "on_1", info.UnionID)
	assert.Equal(t, "ou_1", info.OpenID)
	assert.Equal(t, "李四", info.Name)
	assert.Equal(t, "lisi@fengfan.local", info.Email)
	assert.Equal(t, "Bearer "+appToken, gotBearer, "换用户 token 必须带 app token")
	assert.Equal(t, "auth-code-1", gotCode)
}

func TestFeishuExchangeUserBusinessErrorFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// 飞书用 code!=0 表达业务失败（HTTP 仍是 200）。
		writeJSON(w, map[string]any{"code": 99991663, "msg": "app ticket invalid"})
	}))
	defer server.Close()

	client := NewFeishuSSOClient("cli_fixture", testAppSecret(), server.URL, server.Client())
	_, err := client.ExchangeUser(context.Background(), "code")
	require.Error(t, err, "业务错误码必须失败，不能当成空身份放行")
	assert.Contains(t, err.Error(), "99991663")
}

func TestFeishuUserInfoFallsBackToOpenID(t *testing.T) {
	// 未申请通讯录权限的租户只返回 open_id：必须能建号（否则这类企业登不进来）。
	appToken := fixtureValue("app")
	userToken := fixtureValue("user")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/open-apis/auth/v3/app_access_token/internal":
			writeJSON(w, map[string]any{"code": 0, "app_access_token": appToken})
		case "/open-apis/authen/v1/oidc/access_token":
			writeJSON(w, map[string]any{
				"code": 0, "data": map[string]any{"access_token": userToken},
			})
		default:
			writeJSON(w, map[string]any{
				"code": 0, "data": map[string]any{"open_id": "ou_only"},
			})
		}
	}))
	defer server.Close()

	client := NewFeishuSSOClient("cli_fixture", testAppSecret(), server.URL, server.Client())
	info, err := client.ExchangeUser(context.Background(), "code")
	require.NoError(t, err)
	assert.Equal(t, "ou_only", info.ExternalUserID, "user_id/union_id 缺失时退到 open_id")
}

func TestFeishuUserInfoMissingAllIDsFails(t *testing.T) {
	appToken := fixtureValue("app")
	userToken := fixtureValue("user")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/open-apis/auth/v3/app_access_token/internal":
			writeJSON(w, map[string]any{"code": 0, "app_access_token": appToken})
		case "/open-apis/authen/v1/oidc/access_token":
			writeJSON(w, map[string]any{
				"code": 0, "data": map[string]any{"access_token": userToken},
			})
		default:
			writeJSON(w, map[string]any{"code": 0, "data": map[string]any{"name": "无名"}})
		}
	}))
	defer server.Close()

	client := NewFeishuSSOClient("cli_fixture", testAppSecret(), server.URL, server.Client())
	_, err := client.ExchangeUser(context.Background(), "code")
	require.Error(t, err, "没有任何稳定 ID 时必须失败（否则每次登录都会新建账号）")
}

func TestWeComExchangeUserHappyPath(t *testing.T) {
	accessToken := fixtureValue("access")
	var sawCorpID, sawCode bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			sawCorpID = r.URL.Query().Get("corpid") == "ww_fixture"
			writeJSON(w, map[string]any{"errcode": 0, "access_token": accessToken})
		case "/cgi-bin/auth/getuserinfo":
			sawCode = r.URL.Query().Get("code") == "code-1"
			writeJSON(w, map[string]any{"errcode": 0, "userid": "zhangsan"})
		case "/cgi-bin/user/get":
			require.Equal(t, "zhangsan", r.URL.Query().Get("userid"))
			writeJSON(w, map[string]any{
				"errcode": 0, "userid": "zhangsan", "name": "张三",
				"email": "zhangsan@fengfan.local", "position": "后端工程师",
			})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	client := NewWeComSSOClient(
		"ww_fixture", "1000002", testAppSecret(),
		server.URL, server.URL+"/sso", server.Client(),
	)
	info, err := client.ExchangeUser(context.Background(), "code-1")
	require.NoError(t, err)
	assert.Equal(t, IMProviderWeCom, info.Provider)
	assert.Equal(t, "zhangsan", info.ExternalUserID)
	assert.Equal(t, "张三", info.Name)
	assert.Equal(t, "zhangsan@fengfan.local", info.Email)
	assert.True(t, sawCorpID, "gettoken 必须带 corpid")
	assert.True(t, sawCode, "getuserinfo 必须带授权码")
}

func TestWeComBusinessErrorFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"errcode": 40029, "errmsg": "invalid code"})
	}))
	defer server.Close()

	client := NewWeComSSOClient(
		"ww_fixture", "1000002", testAppSecret(),
		server.URL, server.URL, server.Client(),
	)
	_, err := client.ExchangeUser(context.Background(), "bad-code")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "40029")
	// 错误信息里不得出现 corpsecret（企微把 secret 放在 query 里，回显 URL 就会泄露）。
	assert.NotContains(t, err.Error(), testAppSecret())
}

func TestWeComNonEmployeeFails(t *testing.T) {
	// 外部联系人（只有 openid、没有 userid）不是企业员工，不能登录。
	accessToken := fixtureValue("access")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			writeJSON(w, map[string]any{"errcode": 0, "access_token": accessToken})
		default:
			writeJSON(w, map[string]any{"errcode": 0, "openid": "o-1"})
		}
	}))
	defer server.Close()

	client := NewWeComSSOClient(
		"ww_fixture", "1000002", testAppSecret(),
		server.URL, server.URL, server.Client(),
	)
	_, err := client.ExchangeUser(context.Background(), "code")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "missing userid")
}

func TestIMSSOClientsRequireCredentialsFromEnv(t *testing.T) {
	// 凭据缺失必须返回 nil（fail-safe：路由层据此不注册端点）。
	//
	// **必须是接口层面的 nil**：若返回 `*feishuSSOClient(nil)`，装进
	// `IMSSOExchanger` 后 `!= nil` 成立，调用 BuildAuthorizeURL 会 panic
	// （实测踩过：/auth/feishu/url 500）。下面用"接口是否 nil"直接钉死。
	t.Setenv(FeishuAppIDEnv, "")
	t.Setenv(FeishuAppSecretEnv, "")
	feishuDisabled := NewFeishuSSOClientFromEnv()
	assert.Nil(t, feishuDisabled)
	assert.True(t, feishuDisabled == nil, "必须是接口 nil，不能是带类型的 nil")

	t.Setenv(WeComCorpIDEnv, "")
	t.Setenv(WeComAgentIDEnv, "")
	t.Setenv(WeComAppSecretEnv, "")
	wecomDisabled := NewWeComSSOClientFromEnv()
	assert.Nil(t, wecomDisabled)
	assert.True(t, wecomDisabled == nil, "必须是接口 nil，不能是带类型的 nil")

	// 只配一半也算未配置（避免"看起来开了其实必失败"）。
	t.Setenv(FeishuAppIDEnv, "cli_fixture")
	assert.Nil(t, NewFeishuSSOClientFromEnv())

	t.Setenv(WeComCorpIDEnv, "ww_fixture")
	t.Setenv(WeComAgentIDEnv, "1000002")
	assert.Nil(t, NewWeComSSOClientFromEnv(), "企微三件套缺 secret 必须未启用")
}

func TestIMSSOCredentialReady(t *testing.T) {
	t.Setenv(FeishuAppIDEnv, "cli_fixture")
	t.Setenv(FeishuAppSecretEnv, fixtureValue("feishu"))
	assert.True(t, imSSOCredentialReady(IMProviderFeishu))
	t.Setenv(FeishuAppSecretEnv, "")
	assert.False(t, imSSOCredentialReady(IMProviderFeishu))
	assert.False(t, imSSOCredentialReady("unknown"))
}

func TestFeishuAuthorizeURLShape(t *testing.T) {
	client := NewFeishuSSOClient("cli_fixture", testAppSecret(), "", nil)
	url, err := client.BuildAuthorizeURL("https://ff.example/api/v1/auth/feishu/callback", "state-1")
	require.NoError(t, err)
	assert.Contains(t, url, "open.feishu.cn/open-apis/authen/v1/index")
	assert.Contains(t, url, "app_id=cli_fixture")
	assert.Contains(t, url, "state=state-1")
	assert.Contains(t, url, "redirect_uri=")
	// 凭据不得出现在授权 URL 里（浏览器地址栏会被截屏/分享）。
	assert.NotContains(t, url, testAppSecret())
}

func TestWeComAuthorizeURLShape(t *testing.T) {
	secret := testAppSecret()
	client := NewWeComSSOClient("ww_fixture", "1000002", secret, "", "", nil)
	url, err := client.BuildAuthorizeURL("https://ff.example/api/v1/auth/wecom/callback", "state-2")
	require.NoError(t, err)
	assert.Contains(t, url, "login.work.weixin.qq.com/wwlogin/sso/login")
	assert.Contains(t, url, "appid=ww_fixture")
	assert.Contains(t, url, "agentid=1000002")
	assert.Contains(t, url, "state=state-2")
	assert.NotContains(t, url, secret, "corpsecret 绝不能出现在授权 URL 里")
}
