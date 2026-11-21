package router

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// handler 为 nil（未配 DINGTALK_APP_KEY/SECRET）时必须安全跳过：
// 容器在这种情况给的就是 nil，注册函数若不解引用就会启动 panic。
func TestRegisterDingTalkSSORoutesNilHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api/v1")
	assert.NotPanics(t, func() { RegisterDingTalkSSORoutes(api, nil) })
}

// 未启用时只注册 config（让前端能问"开了没"），不暴露授权/回调端点。
func TestRegisterDingTalkSSORoutesRegistersOnlyConfigWhenNil(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterDingTalkSSORoutes(r.Group("/api/v1"), nil)

	routes := r.Routes()
	require.Len(t, routes, 1, "nil handler 只应注册 config")
	assert.Equal(t, "/api/v1/auth/dingtalk/config", routes[0].Path)
}

// 可用时应注册四个端点（含已登录扫码绑定 bind）。
func TestRegisterDingTalkSSORoutesRegistersEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterDingTalkSSORoutes(r.Group("/api/v1"), handler.NewDingTalkSSOHandler(&noopSSO{}))
	paths := map[string]bool{}
	for _, rt := range r.Routes() {
		paths[rt.Method+" "+rt.Path] = true
	}
	assert.True(t, paths["GET /api/v1/auth/dingtalk/config"], "缺 config: %v", paths)
	assert.True(t, paths["GET /api/v1/auth/dingtalk/url"], "缺 url: %v", paths)
	assert.True(t, paths["POST /api/v1/auth/dingtalk/callback"], "缺 callback: %v", paths)
	assert.True(t, paths["POST /api/v1/auth/dingtalk/bind"], "缺 bind: %v", paths)
}

// noopSSO 只用于路由注册测试。
type noopSSO struct{}

func (n *noopSSO) GetAuthorizeURL(
	ctx context.Context, redirectURI string,
) (string, string, string, error) {
	return "", "", "", nil
}

func (n *noopSSO) LoginWithDingTalk(
	ctx context.Context, authCode string, provisioning types.TenantProvisioningMode,
) (*types.OIDCCallbackResponse, error) {
	return nil, nil
}

func (n *noopSSO) BindDingTalkToUser(
	ctx context.Context, userID, authCode string,
) (*types.ExternalIdentity, error) {
	return nil, nil
}
