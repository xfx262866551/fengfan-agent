package router

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务188/A99：飞书 / 企业微信 SSO 的路由注册契约。
//
// 与钉钉的策略必须完全一致（否则登录页的动态探测会出现"某个渠道永远
// 看不到按钮"这类静默缺陷）：
//   - nil handler → 该渠道不注册任何路由（连 config 都没有，因为连渠道名都取不到）；
//   - 未启用（有 handler 但 Enabled()==false）→ 只注册 config；
//   - 启用 → 注册 config / url / callback / bind 四个端点。

func TestRegisterIMSSORoutesNilHandlers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	assert.NotPanics(t, func() { RegisterIMSSORoutes(r.Group("/api/v1")) })
	assert.NotPanics(t, func() { RegisterIMSSORoutes(r.Group("/api/v1"), nil) })
	assert.Empty(t, r.Routes(), "nil handler 无渠道名，不应注册任何路由")
}

func TestRegisterIMSSORoutesDisabledOnlyConfig(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterIMSSORoutes(r.Group("/api/v1"),
		handler.NewIMSSOHandler(service.IMProviderFeishu, nil),
		handler.NewIMSSOHandler(service.IMProviderWeCom, nil),
	)
	paths := map[string]bool{}
	for _, rt := range r.Routes() {
		paths[rt.Method+" "+rt.Path] = true
	}
	require.Len(t, paths, 2, "未启用的两个渠道各只应注册 config：%v", paths)
	assert.True(t, paths["GET /api/v1/auth/feishu/config"])
	assert.True(t, paths["GET /api/v1/auth/wecom/config"])
	// 授权/回调/绑定不得注册（404 才是确定的 fail-safe）。
	assert.False(t, paths["GET /api/v1/auth/feishu/url"])
	assert.False(t, paths["POST /api/v1/auth/wecom/callback"])
}

func TestRegisterIMSSORoutesEnabledRegistersAllEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterIMSSORoutes(r.Group("/api/v1"),
		handler.NewIMSSOHandler(service.IMProviderFeishu, &imSSONoopPort{provider: service.IMProviderFeishu}),
		handler.NewIMSSOHandler(service.IMProviderWeCom, &imSSONoopPort{provider: service.IMProviderWeCom}),
	)
	paths := map[string]bool{}
	for _, rt := range r.Routes() {
		paths[rt.Method+" "+rt.Path] = true
	}
	for _, provider := range []string{service.IMProviderFeishu, service.IMProviderWeCom} {
		base := "/api/v1/auth/" + provider
		for _, want := range []string{
			"GET " + base + "/config",
			"GET " + base + "/url",
			"POST " + base + "/callback",
			"POST " + base + "/bind",
		} {
			assert.True(t, paths[want], "缺 %s（provider=%s）：%v", want, provider, paths)
		}
	}
}

// 钉钉路由必须保持原样（任务188 要求 100% 向后兼容）。
func TestDingTalkRoutesUnchangedByIMSSO(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api/v1")
	RegisterDingTalkSSORoutes(api, nil)
	RegisterIMSSORoutes(api,
		handler.NewIMSSOHandler(service.IMProviderFeishu, nil),
		handler.NewIMSSOHandler(service.IMProviderWeCom, nil),
	)
	paths := map[string]bool{}
	for _, rt := range r.Routes() {
		paths[rt.Method+" "+rt.Path] = true
	}
	assert.True(t, paths["GET /api/v1/auth/dingtalk/config"], "钉钉 config 必须仍存在：%v", paths)
	// 两个渠道的 config 与钉钉 config 互不覆盖。
	assert.True(t, paths["GET /api/v1/auth/feishu/config"])
	assert.True(t, paths["GET /api/v1/auth/wecom/config"])
}

// imSSONoopPort 只用于路由注册测试。
type imSSONoopPort struct{ provider string }

func (p *imSSONoopPort) Provider() string { return p.provider }

func (p *imSSONoopPort) GetAuthorizeURL(
	_ context.Context, _, _, _ string,
) (string, string, string, error) {
	return "", "", "", nil
}

func (p *imSSONoopPort) LoginWithIM(
	_ context.Context, _ string, _ types.TenantProvisioningMode, _ string,
) (*service.IMSSOLoginResult, error) {
	return nil, nil
}

func (p *imSSONoopPort) BindIMToUser(
	_ context.Context, _, _ string,
) (*types.ExternalIdentity, error) {
	return nil, nil
}
