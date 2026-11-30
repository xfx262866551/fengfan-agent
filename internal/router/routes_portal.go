package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

// 任务179/A90：公开只读知识门户路由。
//
// 这组路由注册在**全局 AuthWithRevocation 之前**，因为 scoped_token 档的
// 访问者没有登录态。身份解析改由 portalOptionalAuth 负责：带 JWT 就填 caller，
// 不带/无效就放行成匿名，是否允许访问由服务层按 access_mode 判定。
//
// handler 为 nil 时整组不注册：未接线部署保持既有行为（404）。
func RegisterPublicPortalRoutes(
	r *gin.RouterGroup, h *handler.WikiPortalHandler, users interfaces.UserService,
) {
	if h == nil {
		return
	}
	portal := r.Group("/portal", portalOptionalAuth(users))
	{
		portal.GET("/:slug", h.PublicPortalMeta)
		portal.GET("/:slug/pages/:page_slug", h.PublicPortalPage)
		portal.GET("/:slug/search", h.PublicPortalSearch)
	}
}
