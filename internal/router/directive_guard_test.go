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

// directiveGuardAllows 返回**守卫是否明确放行**。
//
// 上一轮只判「不是 403 就算放行」，于是路由漏挂（404）或认证失败（401）也会
// 被当成通过 —— 那种情况下"viewer 能过"的结论是假的。现在要求：
//   - 403 / 401 / 404 一律视为**不放行**（前两者是守卫拒绝，后者说明路由根本没挂上）；
//   - 其余状态（含处理器内部因空依赖产生的 5xx/panic 前无状态码）才算放行。
func directiveGuardAllows(t *testing.T, engine *gin.Engine, method, path string) bool {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	rec := httptest.NewRecorder()
	func() {
		defer func() { _ = recover() }()
		engine.ServeHTTP(rec, req)
	}()
	switch rec.Code {
	case http.StatusForbidden, http.StatusUnauthorized, http.StatusNotFound:
		return false
	}
	return true
}

// TestDirectiveGuardEngineRoutesExist 先证明探测路径真的挂上了。
//
// 没有这一步，上面三条断言在路由被改名/挪走后仍可能"全绿"（404 被误当成
// 放行或拒绝）。这里用 admin 身份打一遍，要求**不是 404**。
func TestDirectiveGuardEngineRoutesExist(t *testing.T) {
	engine := directiveRoleEngine(t, types.TenantRoleOwner)
	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/tenants/1/directives/d1/read"},
		{http.MethodPost, "/api/v1/tenants/1/directives/d1/reply"},
		{http.MethodPost, "/api/v1/tenants/1/directives"},
		{http.MethodPost, "/api/v1/tenants/1/directives/d1/complete"},
		// 任务194/A105：AI 指令路由。
		{http.MethodPost, "/api/v1/tenants/1/directives/ai"},
		{http.MethodPost, "/api/v1/tenants/1/directives/d1/confirm"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		rec := httptest.NewRecorder()
		func() {
			defer func() { _ = recover() }()
			engine.ServeHTTP(rec, req)
		}()
		assert.NotEqual(t, http.StatusNotFound, rec.Code,
			"%s %s 路由未挂上（404）", tc.method, tc.path)
	}
}

// TestDirectiveRecipientActionsStayViewer：viewer 必须能过 read/reply/AI发令/AI确认 守卫。
func TestDirectiveRecipientActionsStayViewer(t *testing.T) {
	engine := directiveRoleEngine(t, types.TenantRoleViewer)

	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/tenants/1/directives/d1/read"},
		{http.MethodPost, "/api/v1/tenants/1/directives/d1/reply"},
		// 任务194/A105：AI 指令发令与确认对 viewer 放行——
		// 普通员工有权调用本部门共享 AI，目标合法性由 service 校验。
		{http.MethodPost, "/api/v1/tenants/1/directives/ai"},
		{http.MethodPost, "/api/v1/tenants/1/directives/d1/confirm"},
	} {
		assert.True(t, directiveGuardAllows(t, engine, tc.method, tc.path),
			"%s %s 必须对 viewer 放行", tc.method, tc.path)
	}

	// 真人管理动作仍必须被拦：真人发令、完结。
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

	// viewer 可用：收件人动作 + AI 指令发令/确认。
	for _, id := range []string{"directive.mark_read", "directive.reply", "directive.create_ai", "directive.confirm_ai"} {
		op, ok := catalog.Get(id)
		require.True(t, ok, "%s 不在目录", id)
		assert.Equal(t, types.TenantRoleViewer, op.Role,
			"%s 必须是 viewer", id)
	}
	// admin 才可用：真人发令与完结。
	for _, id := range []string{"directive.create", "directive.complete"} {
		op, ok := catalog.Get(id)
		require.True(t, ok, "%s 不在目录", id)
		assert.Equal(t, types.TenantRoleAdmin, op.Role, "%s 必须是 admin", id)
	}
}
