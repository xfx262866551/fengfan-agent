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
// 任务179/A90 返工 P1-A：
//   - 成员资格必须 `Status == TenantMemberStatusActive`（原实现只判 member != nil，
//     把停用/待审批成员当成了活跃成员）；
//   - 写入 ctx 的 Role 用**成员真实角色**，不再硬编码 viewer——公司管理员切到
//     部门空间时，服务层的「根管理员」判据需要看到真实的 Owner/Admin。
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
			if role, ok := activeMemberRole(ctx, tenantService, memberService, user.ID, targetTenantID); ok {
				c.Request = c.Request.WithContext(
					contextWithIdentity(ctx, targetTenantID, user.ID, role))
			}
			c.Next()
			return
		}

		// 跨空间（通常是公司管理员切到部门空间）：必须证明在目标租户有活跃成员资格，
		// 或持有公司根管理员身份。切换后写入的 Role 优先用**目标租户的真实成员角色**；
		// 若只是因为持有根管理员身份才获准（在目标租户没有成员行），则沿用其在根租户
		// 的 Owner/Admin 角色——服务层的「根管理员」判据依赖这个角色。
		if role, ok := switchRole(ctx, tenantService, memberService, user.ID, homeTenantID, targetTenantID); ok {
			tenant, tenantErr := tenantService.GetTenantByID(ctx, targetTenantID)
			if tenantErr == nil && tenant != nil && !strings.EqualFold(tenant.Status, "disabled") {
				c.Request = c.Request.WithContext(
					contextWithIdentity(ctx, targetTenantID, user.ID, role))
			}
		}
		c.Next()
	}
}

// activeMemberRole 返回用户在给定租户的**活跃**成员角色。
//
// 只有 status == active 的成员行才算数：invited/pending/disabled 的成员行
// 在认证语义上等于「没有资格」。租户本身被停用时同样不返回资格。
func activeMemberRole(
	ctx context.Context,
	tenantService interfaces.TenantService,
	memberService interfaces.TenantMemberService,
	userID string,
	tenantID uint64,
) (types.TenantRole, bool) {
	if tenantService == nil || userID == "" || tenantID == 0 {
		return "", false
	}
	tenant, err := tenantService.GetTenantByID(ctx, tenantID)
	if err != nil || tenant == nil || strings.EqualFold(tenant.Status, "disabled") {
		return "", false
	}
	if memberService == nil {
		// 没有成员服务时无法证明活跃资格——公开门的默认姿态是拒绝。
		return "", false
	}
	member, mErr := memberService.GetMembership(ctx, userID, tenantID)
	if mErr != nil || member == nil || member.Status != types.TenantMemberStatusActive {
		return "", false
	}
	return member.Role, true
}

// switchRole 判断是否允许把身份切到 targetTenant，并给出应写入的角色。
//
// 允许两类：
//  1. 用户在目标租户有**活跃**成员资格 → 用其在该租户的真实角色；
//  2. 用户是公司根租户的**活跃** Owner/Admin → 用其在根租户的角色（这是服务层
//     判定「公司根管理员可审阅各部门门户」的依据）。
//
// 其余一律拒绝（调用方会降级为匿名）。
func switchRole(
	ctx context.Context,
	tenantService interfaces.TenantService,
	memberService interfaces.TenantMemberService,
	userID string,
	homeTenantID, targetTenantID uint64,
) (types.TenantRole, bool) {
	if role, ok := activeMemberRole(ctx, tenantService, memberService, userID, targetTenantID); ok {
		return role, true
	}
	if tenantService == nil || memberService == nil {
		return "", false
	}
	root, rootErr := tenantService.GetCompanyRootTenant(ctx)
	if rootErr != nil || root == nil {
		return "", false
	}
	// 只有「从根租户出发」的切换才算公司管理员跨部门审阅；
	// 部门管理员不能借 X-Tenant-ID 跳到别部门。
	if homeTenantID != root.ID {
		return "", false
	}
	member, mErr := memberService.GetMembership(ctx, userID, root.ID)
	if mErr != nil || member == nil || member.Status != types.TenantMemberStatusActive {
		return "", false
	}
	if member.Role != types.TenantRoleOwner && member.Role != types.TenantRoleAdmin {
		return "", false
	}
	return member.Role, true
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
