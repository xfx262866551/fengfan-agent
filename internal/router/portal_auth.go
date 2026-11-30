package router

import (
	"context"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

// portalOptionalAuth 是公开门户路由的**可选**身份中间件（任务179/A90）。
//
// 为什么需要它：公开门户挂在全局 AuthWithRevocation 之前（scoped_token 档的
// 访问者没有登录态），但 company_auth / department_auth 两档仍需知道调用者是谁。
// 所以这里只做「有令牌就解析、解析失败就放行」，绝不拦截：
//
//   - 带有效 JWT → 把 tenant/user/role 写进 ctx，`types.CallerFromContext` 能读到；
//   - 不带或无效 → 什么也不写，服务层按「匿名」判定（department/company 档拒绝，
//     scoped_token 档靠 X-Portal-Token 通过）。
//
// 刻意不复用 AttachAuthenticatedUser：那个函数失败会直接写 401 并 Abort，
// 用在公开面会让「无令牌但走 token 档」的合法请求被拦死。
func portalOptionalAuth(userService interfaces.UserService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if userService == nil {
			c.Next()
			return
		}
		header := strings.TrimSpace(c.GetHeader("Authorization"))
		if !strings.HasPrefix(strings.ToLower(header), "bearer ") {
			c.Next()
			return
		}
		token := strings.TrimSpace(header[len("bearer "):])
		if token == "" {
			c.Next()
			return
		}
		user, jwtTenantID, err := userService.ValidateToken(c.Request.Context(), token)
		if err != nil || user == nil || !user.IsActive {
			// 无效令牌不阻断：公开门户允许匿名访问（是否放行由服务层档位决定）。
			c.Next()
			return
		}
		tenantID := jwtTenantID
		if tenantID == 0 {
			tenantID = user.TenantID
		}
		// 角色在这里不参与门户门控（三档只看「是否本部门/本公司成员」），
		// 因此不额外注入 TenantMemberService 去解析精确角色，避免为一个
		// 公开只读面引入角色解析链。给 viewer 是保守取值。
		ctx := c.Request.Context()
		ctx = contextWithIdentity(ctx, tenantID, user.ID, types.TenantRoleViewer)
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}

// contextWithIdentity 把身份写进 ctx 的三个键，供 types.CallerFromContext 回退读取。
func contextWithIdentity(
	ctx context.Context, tenantID uint64, userID string, role types.TenantRole,
) context.Context {
	ctx = types.WithCaller(ctx, types.Caller{TenantID: tenantID, UserID: userID, Role: role})
	if tenantID != 0 {
		ctx = context.WithValue(ctx, types.TenantIDContextKey, tenantID)
	}
	if userID != "" {
		ctx = context.WithValue(ctx, types.UserIDContextKey, userID)
	}
	return ctx
}
