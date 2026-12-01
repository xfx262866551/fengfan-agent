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
// 只接受真实 web 用户；API key/embed/MCP 等机器身份不参与员工在线态。
func OfficeActivity(tracker OfficeUserActivityTracker) gin.HandlerFunc {
	return func(c *gin.Context) {
		if tracker != nil {
			if principal, ok := types.PrincipalFromContext(c.Request.Context()); ok &&
				principal.Type == types.PrincipalWebUser {
				caller := types.CallerFromContext(c.Request.Context())
				if caller.TenantID != 0 && caller.UserID != "" {
					tracker.TouchUserActivity(caller.TenantID, caller.UserID)
				}
			}
		}
		if c.Request.Method == http.MethodOptions {
			c.Next()
			return
		}
		c.Next()
	}
}
