package router

import (
	"net/http"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
)

// PortalFileProxyDeps carries the storage dependencies used by the public
// read-only portal image/file proxy (`GET /portal/:slug/files...`).
type PortalFileProxyDeps struct {
	FileService     interfaces.FileService
	StorageResolver interfaces.StorageBackendResolver
	ResourceCatalog interfaces.ResourceCatalog
}

// 任务179/A90：公开只读知识门户路由。
//
// 这组路由注册在**全局 AuthWithRevocation 之前**，因为 scoped_token 档的
// 访问者没有登录态。身份解析改由 portalOptionalAuth 负责：带 JWT 就填 caller，
// 不带/无效就放行成匿名，是否允许访问由服务层按 access_mode 判定。
//
// handler 为 nil 时整组不注册：未接线部署保持既有行为（404）。
func RegisterPublicPortalRoutes(
	r *gin.RouterGroup,
	h *handler.WikiPortalHandler,
	users interfaces.UserService,
	tenants interfaces.TenantService,
	members interfaces.TenantMemberService,
	fileDeps ...PortalFileProxyDeps,
) {
	if h == nil {
		return
	}
	var deps PortalFileProxyDeps
	if len(fileDeps) > 0 {
		deps = fileDeps[0]
	}
	fileHandler := newPortalFileServeHandler(h, tenants, deps)

	portal := r.Group("/portal", portalOptionalAuth(users, tenants, members))
	{
		portal.GET("/:slug", h.PublicPortalMeta)
		// 任务179/A90 返工 P1-4：既有 Wiki 页支持含 "/" 的层级 slug
		// （如 guides/travel-policy），写死单段 :page_slug 会让这类页面 404。
		// 用通配段接收，handler 里 TrimPrefix("/") 还原完整 slug。
		portal.GET("/:slug/pages/*page_slug", h.PublicPortalPage)
		portal.GET("/:slug/search", h.PublicPortalSearch)
		portal.GET("/:slug/files", fileHandler)
		portal.HEAD("/:slug/files", fileHandler)
		portal.GET("/:slug/files/*filepath", fileHandler)
		portal.HEAD("/:slug/files/*filepath", fileHandler)
	}
}

func newPortalFileServeHandler(
	h *handler.WikiPortalHandler,
	tenants interfaces.TenantService,
	deps PortalFileProxyDeps,
) gin.HandlerFunc {
	return func(c *gin.Context) {
		rawRef := strings.TrimSpace(c.Query("file_path"))
		if rawRef == "" {
			rawRef = strings.TrimSpace(c.Query("path"))
		}
		if rawRef == "" {
			rawRef = strings.TrimPrefix(strings.TrimSpace(c.Param("filepath")), "/")
		}
		portalCtx, normalizedRef, ok := h.AuthorizePublicPortalFile(c, rawRef)
		if !ok {
			return
		}
		if tenants == nil || portalCtx == nil || portalCtx.Portal == nil {
			c.Status(http.StatusServiceUnavailable)
			return
		}
		ownerTenantID := portalCtx.Portal.TenantID
		if ownerTenantID == 0 && portalCtx.KB != nil {
			ownerTenantID = portalCtx.KB.TenantID
		}
		if ownerTenantID == 0 {
			c.JSON(http.StatusForbidden, gin.H{"error": "forbidden: invalid portal tenant"})
			return
		}

		ctx := c.Request.Context()
		file := access.FileAccess{
			OwnerTenantID: ownerTenantID,
			Path:          normalizedRef,
			Filename:      normalizedRef,
		}
		if deps.ResourceCatalog != nil {
			resolvedPath, resource, err := deps.ResourceCatalog.ResolvePath(ctx, normalizedRef)
			if err != nil {
				c.Status(http.StatusNotFound)
				return
			}
			file.Path = resolvedPath
			file.Filename = resolvedPath
			if resource != nil {
				if resource.TenantID != ownerTenantID {
					c.JSON(http.StatusForbidden, gin.H{"error": "forbidden: resource not accessible"})
					return
				}
				file.StorageBackendID = resource.StorageBackendID
				if strings.TrimSpace(resource.OriginalName) != "" {
					file.Filename = resource.OriginalName
				}
				if bindings, ok := deps.ResourceCatalog.(interfaces.KBResourceLookup); ok && bindings != nil {
					bound, bErr := bindings.IsReferencedByKnowledgeBase(ctx, ownerTenantID, portalCtx.Portal.KBID, normalizedRef)
					if bErr != nil || !bound {
						c.JSON(http.StatusForbidden, gin.H{"error": "forbidden: file not bound to portal knowledge base"})
						return
					}
				}
			}
		} else if _, isRes := types.ParseResourcePath(normalizedRef); isRes {
			c.Status(http.StatusNotFound)
			return
		}

		if err := secutils.ValidateKBScopedStoragePath(file.Path, ownerTenantID); err != nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "forbidden: file path not accessible"})
			return
		}
		serveAuthorizedFile(c, file, tenants, deps.FileService, deps.StorageResolver, "portal files")
	}
}
