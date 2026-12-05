package middleware

import (
	"net/http"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// OfficeUserActivityTracker 是办公室在线态需要的最小跟踪面（任务184/A95）。
type OfficeUserActivityTracker interface {
	TouchUserActivity(tenantID uint64, userID string)
}

// OfficeActivity 在已鉴权请求完成后刷新人类员工活跃时间。
// 只接受真实交互式 web 用户（不含 ActingVia 委托代理）；且仅在 c.Next() 成功后刷新，
// 防止离线用户直接请求 /confirm 时在鉴权检查前把自己"刷在线"绕过离线挂起门禁（任务194/A105）。
func OfficeActivity(tracker OfficeUserActivityTracker) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodOptions {
			c.Next()
			return
		}
		c.Next()
		if tracker == nil || len(c.Errors) > 0 || c.Writer.Status() >= http.StatusBadRequest {
			return
		}
		if principal, ok := types.PrincipalFromContext(c.Request.Context()); ok &&
			principal.Type == types.PrincipalWebUser && principal.ActingVia == "" {
			caller := types.CallerFromContext(c.Request.Context())
			if caller.TenantID != 0 && caller.UserID != "" {
				tracker.TouchUserActivity(caller.TenantID, caller.UserID)
			}
		}
	}
}
