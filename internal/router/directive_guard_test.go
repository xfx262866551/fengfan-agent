package router

// 任务192/A103 返工 P1-1：收件人动作的权限**不得**被收紧。
//
// 8a 已签收的行为是：普通员工（viewer）能对上级批示标记已读并回复。
// 阶段 8b 补组织/预算的 admin 门槛时，一度把 directives 组的 read/reply
// 一起收成 Contributor——新员工连「已读」都点不了。这里用**真实路由表 +
// 真实 RBAC 守卫**把两端都锁住：
//
//   - read / reply：viewer 放行（收件人本人就是 viewer）；
//   - create / complete：admin 才放行（发令与完结是管理动作）；
//   - 目录声明与路由守卫一致，助手不会把管理动作当成员工可用。
//
// 守卫放行的请求会继续进入真实 handler；本测试的 handler 依赖为空，可能在
// 内部 panic——那恰好证明"守卫让过了"。因此断言只关心是否被 403 拦下。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/operations"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// directiveRoleEngine 构造带真实 RBAC 守卫的指令路由，调用者身份可注入。
func directiveRoleEngine(t *testing.T, role types.TenantRole) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	enforce := true
	cfg := &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enforce}}
	g := newRBACGuards(cfg, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)

	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		ctx := types.WithCaller(c.Request.Context(),
			types.Caller{TenantID: 1, UserID: "u-lisi", Role: role})
		ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "u-lisi"})
		// PathTenantMatch 读 ctx 里的租户；缺了它会先 401，角色守卫就测不到。
		ctx = context.WithValue(ctx, types.TenantIDContextKey, uint64(1))
		c.Set(types.TenantIDContextKey.String(), uint64(1))
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	registerEnterpriseOperationAreas(engine.Group("/api/v1"), g)
	return engine
}

// directiveGuardAllows 返回守卫是否放行（未被 403 拒绝即算放行）。
func directiveGuardAllows(t *testing.T, engine *gin.Engine, method, path string) bool {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	rec := httptest.NewRecorder()
	func() {
		defer func() { _ = recover() }()
		engine.ServeHTTP(rec, req)
	}()
	return rec.Code != http.StatusForbidden
}

// TestDirectiveRecipientActionsStayViewer：viewer 必须能过 read/reply 守卫。
func TestDirectiveRecipientActionsStayViewer(t *testing.T) {
	engine := directiveRoleEngine(t, types.TenantRoleViewer)

	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/tenants/1/directives/d1/read"},
		{http.MethodPost, "/api/v1/tenants/1/directives/d1/reply"},
	} {
		assert.True(t, directiveGuardAllows(t, engine, tc.method, tc.path),
			"%s %s 必须对 viewer 放行——收件人本人就是普通员工", tc.method, tc.path)
	}

	// 管理动作仍必须被拦：发令、完结。
	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/tenants/1/directives"},
		{http.MethodPost, "/api/v1/tenants/1/directives/d1/complete"},
	} {
		assert.False(t, directiveGuardAllows(t, engine, tc.method, tc.path),
			"%s %s 应要求 admin", tc.method, tc.path)
	}
}

// TestDirectiveCatalogRolesMatchRouteGuards：目录声明与上面的守卫同口径。
func TestDirectiveCatalogRolesMatchRouteGuards(t *testing.T) {
	catalog := operations.Builtin()

	for _, id := range []string{"directive.mark_read", "directive.reply"} {
		op, ok := catalog.Get(id)
		require.True(t, ok, "%s 不在目录", id)
		assert.Equal(t, types.TenantRoleViewer, op.Role,
			"%s 必须是 viewer：收件人动作不得要求更高角色", id)
	}
	for _, id := range []string{"directive.create", "directive.complete"} {
		op, ok := catalog.Get(id)
		require.True(t, ok, "%s 不在目录", id)
		assert.Equal(t, types.TenantRoleAdmin, op.Role, "%s 必须是 admin", id)
	}
}
