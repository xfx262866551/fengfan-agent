package router

import (
	"context"
	"strconv"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

// portalOptionalAuth 是公开门户路由的**可选**身份中间件（任务179/A90）。
//
// 为什么需要它：公开门户挂在全局 AuthWithRevocation 之前（scoped_token 档的
// 访问者没有登录态），但 company_auth / department_auth 两档仍需知道调用者是谁。
// 所以这里只做「有令牌就解析、解析失败就放行成匿名」，**绝不拦截**：
// 任意校验不通过都降级为匿名，保证 scoped_token 档仍然可用。
//
// 任务179/A90 返工 P1-3(c)：
//   - 支持合法的 X-Tenant-ID 切空间（公司管理员切到某部门空间审阅该部门门户）；
//   - 校验用户在**目标租户**存在活跃成员资格（或为公司根管理员）；
//   - 非公司管理员时校验其部门未停用；
//   - 以上任一不满足 → 不写身份（匿名），而不是 401。
func portalOptionalAuth(
	userService interfaces.UserService,
	tenantService interfaces.TenantService,
	memberService interfaces.TenantMemberService,
) gin.HandlerFunc {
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

		homeTenantID := jwtTenantID
		if homeTenantID == 0 {
			homeTenantID = user.TenantID
		}
		targetTenantID := homeTenantID
		// X-Tenant-ID 切空间：只在它是**合法目标**时采用，否则沿用 JWT 租户。
		if raw := strings.TrimSpace(c.GetHeader("X-Tenant-ID")); raw != "" {
			if parsed, parseErr := strconv.ParseUint(raw, 10, 64); parseErr == nil && parsed != 0 {
				targetTenantID = parsed
			}
		}

		ctx := c.Request.Context()
		if targetTenantID == homeTenantID {
			// 本空间：只要不是停用部门即可（停用部门成员在公司级门户上也不该放行，
			// 这点由服务层 belongsToCompany 再判一次，这里只是尽早收敛）。
			if activeInTenant(ctx, tenantService, memberService, user.ID, targetTenantID) {
				c.Request = c.Request.WithContext(
					contextWithIdentity(ctx, targetTenantID, user.ID, types.TenantRoleViewer))
			}
			c.Next()
			return
		}

		// 跨空间（通常是公司管理员切到部门空间）：必须证明在目标租户有活跃成员资格，
		// 或持有公司根管理员身份。
		if switchAllowed(ctx, tenantService, memberService, user.ID, homeTenantID, targetTenantID) {
			tenant, tenantErr := tenantService.GetTenantByID(ctx, targetTenantID)
			if tenantErr == nil && tenant != nil && !strings.EqualFold(tenant.Status, "disabled") {
				c.Request = c.Request.WithContext(
					contextWithIdentity(ctx, targetTenantID, user.ID, types.TenantRoleViewer))
			}
		}
		c.Next()
	}
}

// activeInTenant 判断用户在给定租户是否为活跃成员（或该租户本身未停用且用户属于它）。
//
// 取不到成员记录时按「不是成员」处理——公开门的默认姿态是拒绝。
func activeInTenant(
	ctx context.Context,
	tenantService interfaces.TenantService,
	memberService interfaces.TenantMemberService,
	userID string,
	tenantID uint64,
) bool {
	if tenantService == nil || userID == "" || tenantID == 0 {
		return false
	}
	tenant, err := tenantService.GetTenantByID(ctx, tenantID)
	if err != nil || tenant == nil || strings.EqualFold(tenant.Status, "disabled") {
		return false
	}
	if memberService == nil {
		// 没有成员服务时退化为「租户健康即可」。（当前装配总是提供它。）
		return true
	}
	member, mErr := memberService.GetMembership(ctx, userID, tenantID)
	return mErr == nil && member != nil
}

// switchAllowed 判断是否允许把身份切到 targetTenant。
//
// 允许两类：用户本人在目标租户有活跃成员资格；或用户是公司根租户的管理员。
// 其余一律拒绝（调用方会降级为匿名）。
func switchAllowed(
	ctx context.Context,
	tenantService interfaces.TenantService,
	memberService interfaces.TenantMemberService,
	userID string,
	homeTenantID, targetTenantID uint64,
) bool {
	if activeInTenant(ctx, tenantService, memberService, userID, targetTenantID) {
		return true
	}
	if tenantService == nil {
		return false
	}
	root, rootErr := tenantService.GetCompanyRootTenant(ctx)
	if rootErr != nil || root == nil {
		return false
	}
	// 只有「从根租户出发」的切换才算公司管理员跨部门审阅；
	// 部门管理员不能借 X-Tenant-ID 跳到别部门。
	if homeTenantID != root.ID {
		return false
	}
	if memberService == nil {
		return true
	}
	member, mErr := memberService.GetMembership(ctx, userID, root.ID)
	if mErr != nil || member == nil {
		return false
	}
	role := member.Role
	return role == types.TenantRoleOwner || role == types.TenantRoleAdmin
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
