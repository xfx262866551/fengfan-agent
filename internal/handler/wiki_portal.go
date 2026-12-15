package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// 任务179/A90：Wiki 只读知识门户的 HTTP 面。
//
// 两组路由，权限模型完全不同：
//   - /knowledge-bases/:id/portal*  管理面，走登录态 + 层级写门（服务层判定）
//   - /portal/:slug*                公开只读面，可按 access_mode 用登录态或 scoped_token
//
// 管理面刻意不挂 g.Admin()：真正该判的是「对这个库有没有写权限」，角色守卫
// 表达不了跨部门与库级归属（与实体别名词表同一取舍）。

// WikiPortalServicePort 是处理器看到的最小服务面。
type WikiPortalServicePort interface {
	PublishPortal(ctx context.Context, in types.PortalPublishInput) (*types.WikiPortal, error)
	UnpublishPortal(ctx context.Context, kbID string) error
	RevokePortal(ctx context.Context, kbID string) (*types.WikiPortal, error)
	RotateToken(ctx context.Context, kbID string, expiresAt *time.Time) (*types.PortalTokenIssue, error)
	RevokeToken(ctx context.Context, kbID string) (*types.WikiPortal, error)
	GetPortalForManagement(ctx context.Context, kbID string) (*types.WikiPortal, error)
	ListPortalsForManagement(ctx context.Context, tenantID uint64) ([]*types.WikiPortal, error)
	ResolvePortalAccess(ctx context.Context, slug, token string) (*types.PortalContext, error)
	PortalCatalog(ctx context.Context, portalCtx *types.PortalContext) ([]*types.PortalCatalogNode, error)
	PortalPage(ctx context.Context, portalCtx *types.PortalContext, slug string) (*types.PortalPageView, error)
	PortalSearch(ctx context.Context, portalCtx *types.PortalContext, query string, limit int) ([]*types.PortalSearchHit, error)
	AuthorizePortalFile(ctx context.Context, slug, token, rawReference string) (*types.PortalContext, string, error)
}

// WikiPortalHandler 暴露门户的管理面与公开只读面。
type WikiPortalHandler struct {
	service WikiPortalServicePort
}

// NewWikiPortalHandler 构造处理器。
func NewWikiPortalHandler(svc WikiPortalServicePort) *WikiPortalHandler {
	return &WikiPortalHandler{service: svc}
}

// portalResponse 是门户的管理面响应。
//
// ⚠️ 刻意不含 token_hash：序列化出去等于把可离线爆破的素材送到前端。
// 只暴露 has_token 这个布尔，够前端显示「已签发」状态。
type portalResponse struct {
	ID          string `json:"id" extensions:"x-agent"`
	KBID        string `json:"kb_id" extensions:"x-agent"`
	Slug        string `json:"slug" extensions:"x-agent"`
	Title       string `json:"title" extensions:"x-agent"`
	Description string `json:"description" extensions:"x-agent"`
	AccessMode  string `json:"access_mode" extensions:"x-agent"`
	HasToken    bool   `json:"has_token" extensions:"x-agent"`
	ExpiresAt   string `json:"expires_at,omitempty" extensions:"x-agent"`
	Status      string `json:"status" extensions:"x-agent"`
	PublishedBy string `json:"published_by" extensions:"x-agent"`
	CreatedAt   string `json:"created_at" extensions:"x-agent"`
	UpdatedAt   string `json:"updated_at" extensions:"x-agent"`
}

func toPortalResponse(p *types.WikiPortal) portalResponse {
	if p == nil {
		return portalResponse{}
	}
	out := portalResponse{
		ID:          p.ID,
		KBID:        p.KBID,
		Slug:        p.Slug,
		Title:       p.Title,
		Description: p.Description,
		AccessMode:  string(p.AccessMode),
		HasToken:    p.HasScopedToken(),
		Status:      string(p.Status),
		PublishedBy: p.PublishedBy,
		CreatedAt:   p.CreatedAt.Format(time.RFC3339),
		UpdatedAt:   p.UpdatedAt.Format(time.RFC3339),
	}
	if p.ExpiresAt != nil {
		out.ExpiresAt = p.ExpiresAt.Format(time.RFC3339)
	}
	return out
}

// writePortalError 把服务层 sentinel 映射成 HTTP 状态。
func (h *WikiPortalHandler) writePortalError(c *gin.Context, err error) {
	ctx := c.Request.Context()
	switch {
	case errors.Is(err, types.ErrPortalUnauthorized):
		c.Error(apperrors.NewUnauthorizedError(types.ErrPortalUnauthorized.Error()))
	case errors.Is(err, types.ErrPortalFrozen):
		// 冻结单独给一句话：访问者需要知道「不是你没权限，是部门停了」。
		c.Error(apperrors.NewForbiddenError(types.ErrPortalFrozen.Error()))
	case errors.Is(err, types.ErrPortalForbidden), errors.Is(err, types.ErrPortalTokenInvalid):
		c.Error(apperrors.NewForbiddenError(types.ErrPortalForbidden.Error()))
	case errors.Is(err, types.ErrPortalNotFound):
		c.Error(apperrors.NewNotFoundError(types.ErrPortalNotFound.Error()))
	case errors.Is(err, types.ErrPortalConflict):
		c.Error(apperrors.NewConflictError(types.ErrPortalConflict.Error()))
	case errors.Is(err, types.ErrPortalInvalid):
		c.Error(apperrors.NewBadRequestError(types.ErrPortalInvalid.Error()))
	default:
		if appErr, ok := err.(*apperrors.AppError); ok {
			c.Error(appErr)
			return
		}
		logger.ErrorWithFields(ctx, err, nil)
		_ = c.Error(apperrors.NewInternalServerError("Failed to handle wiki portal"))
	}
}

// portalPublishRequest 是发布/更新门户的请求体。
type portalPublishRequest struct {
	// Slug 门户短链（省略时沿用已有值）。
	Slug string `json:"slug" extensions:"x-agent"`
	// Title 门户标题。
	Title string `json:"title" extensions:"x-agent"`
	// Description 一句话说明。
	Description string `json:"description" extensions:"x-agent"`
	// AccessMode 访问档位：company / department / token。
	AccessMode string `json:"access_mode" enums:"company,department,token" extensions:"x-agent"`
	// ExpiresAt 是 RFC3339 时间串；空串 = 不过期。
	ExpiresAt string `json:"expires_at" extensions:"x-agent"`
}

// PublishPortal godoc
// @Summary      发布或更新只读知识门户
// @Description  个人知识库严禁发布（403）；跨部门发布（403）
// @Tags         WikiPortals
// @Accept       json
// @Produce      json
// @Param        id       path  string                true  "知识库 ID" extensions(x-agent=knowledge_base_id)
// @Param        request  body  portalPublishRequest  true  "门户配置"
// @Success      200  {object}  handler.PortalDetailResponse
// @Security     Bearer
// @x-agent      {"id":"portal.publish","risk":"write","target":"portal.get","label":"title"}
// @x-agent-hint "Publishes or updates the base\u2019s read-only portal. Personal bases cannot be published (product red line); failures explain why."
// @Router       /knowledge-bases/{id}/portal [put]
func (h *WikiPortalHandler) PublishPortal(c *gin.Context) {
	var req portalPublishRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewBadRequestError("invalid request body"))
		return
	}
	var expiresAt *time.Time
	if req.ExpiresAt != "" {
		parsed, parseErr := time.Parse(time.RFC3339, req.ExpiresAt)
		if parseErr != nil {
			c.Error(apperrors.NewBadRequestError("expires_at must be RFC3339"))
			return
		}
		expiresAt = &parsed
	}
	portal, err := h.service.PublishPortal(c.Request.Context(), types.PortalPublishInput{
		KBID:        c.Param("id"),
		Slug:        req.Slug,
		Title:       req.Title,
		Description: req.Description,
		AccessMode:  types.PortalAccessMode(req.AccessMode),
		ExpiresAt:   expiresAt,
	})
	if err != nil {
		h.writePortalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": toPortalResponse(portal)})
}

// GetPortal godoc
// @Summary      查看某个知识库的门户配置（管理面）
// @Tags         WikiPortals
// @Produce      json
// @Param        id  path  string  true  "知识库 ID" extensions(x-agent=knowledge_base_id)
// @Success      200  {object}  handler.PortalDetailResponse
// @Security     Bearer
// @x-agent      {"id":"portal.get","role":"contributor","risk":"read"}
// @x-agent-hint "The read-only knowledge portal configuration of a base: slug, access mode, status. Never returns the access token itself."
// @Router       /knowledge-bases/{id}/portal [get]
func (h *WikiPortalHandler) GetPortal(c *gin.Context) {
	portal, err := h.service.GetPortalForManagement(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.writePortalError(c, err)
		return
	}
	// 任务190/A101（8-DEF-2）：写门通过但门户尚未发布时，服务层返回
	// (nil, nil)。这里必须是 **200 + published:false** 而不是 404——
	// 前端靠它区分「未发布」与「无权/不存在」。原来的 404 让管理员在设置页
	// 看到一片报错，误以为自己没有权限。
	if portal == nil {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": nil, "published": false})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": toPortalResponse(portal), "published": true})
}

// DeletePortal godoc
// @Summary      下线并删除门户
// @Tags         WikiPortals
// @Produce      json
// @Param        id  path  string  true  "知识库 ID" extensions(x-agent=knowledge_base_id)
// @Success      200  {object}  handler.SuccessResponse
// @Security     Bearer
// @x-agent      {"id":"portal.unpublish","risk":"destructive","label_param":"knowledge_base_id"}
// @x-agent-hint "Takes the portal offline. Visitors lose access immediately; always asks first."
// @Router       /knowledge-bases/{id}/portal [delete]
func (h *WikiPortalHandler) DeletePortal(c *gin.Context) {
	if err := h.service.UnpublishPortal(c.Request.Context(), c.Param("id")); err != nil {
		h.writePortalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// RevokePortal godoc
// @Summary      冻结门户（保留配置与令牌，仅停止对外访问）
// @Tags         WikiPortals
// @Produce      json
// @Param        id  path  string  true  "知识库 ID" extensions(x-agent=knowledge_base_id)
// @Success      200  {object}  handler.SuccessResponse
// @Security     Bearer
// @x-agent      {"id":"portal.revoke_token","risk":"destructive","label_param":"knowledge_base_id"}
// @x-agent-hint "Revokes the portal access token, invalidating every shared link. Always asks first."
// @Router       /knowledge-bases/{id}/portal/revoke [post]
func (h *WikiPortalHandler) RevokePortal(c *gin.Context) {
	portal, err := h.service.RevokePortal(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.writePortalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": toPortalResponse(portal)})
}

// RotatePortalToken godoc
// @Summary      签发/轮换 scoped_token，明文只在本次响应返回
// @Tags         WikiPortals
// @Accept       json
// @Produce      json
// @Param        id  path  string  true  "知识库 ID" extensions(x-agent=knowledge_base_id)
// @Success      200  {object}  handler.SuccessResponse
// @Security     Bearer
// @x-agent      {"id":"portal.issue_token","risk":"write","label_param":"knowledge_base_id","always_confirm":true}
// @x-agent-hint "Issues (or rotates) the portal access token. A token is an access credential for the portal, so this always asks first."
// @Router       /knowledge-bases/{id}/portal/token [post]
func (h *WikiPortalHandler) RotatePortalToken(c *gin.Context) {
	var req struct {
		ExpiresAt string `json:"expires_at"`
	}
	_ = c.ShouldBindJSON(&req)
	var expiresAt *time.Time
	if req.ExpiresAt != "" {
		parsed, parseErr := time.Parse(time.RFC3339, req.ExpiresAt)
		if parseErr != nil {
			c.Error(apperrors.NewBadRequestError("expires_at must be RFC3339"))
			return
		}
		expiresAt = &parsed
	}
	issue, err := h.service.RotateToken(c.Request.Context(), c.Param("id"), expiresAt)
	if err != nil {
		h.writePortalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"portal": toPortalResponse(issue.Portal),
			// 明文令牌：只此一次。前端必须提示用户立即保存。
			"token": issue.Token,
		},
	})
}

// RevokePortalToken godoc
// @Summary      撤销 scoped_token
// @Tags         WikiPortals
// @Produce      json
// @Router       /knowledge-bases/{id}/portal/token [delete]
func (h *WikiPortalHandler) RevokePortalToken(c *gin.Context) {
	portal, err := h.service.RevokeToken(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.writePortalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": toPortalResponse(portal)})
}

// ListPortals godoc
// @Summary      列出租户内可管理的门户
// @Tags         WikiPortals
// @Produce      json
// @Param        id path string true "空间 ID"
// @Security     Bearer
// @Router       /tenants/{id}/wiki-portals [get]
func (h *WikiPortalHandler) ListPortals(c *gin.Context) {
	tenantID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.Error(apperrors.NewBadRequestError("invalid tenant id"))
		return
	}
	rows, listErr := h.service.ListPortalsForManagement(c.Request.Context(), tenantID)
	if listErr != nil {
		h.writePortalError(c, listErr)
		return
	}
	out := make([]portalResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, toPortalResponse(row))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": out})
}

// resolvePortalAccess 是公开面的公共前置：解析 slug 与令牌并过门控。
func (h *WikiPortalHandler) resolvePortalAccess(c *gin.Context) *types.PortalContext {
	// 令牌可放查询串或自定义头：门户链接通常直接分享给非登录用户，
	// 查询串是最省事的载体；API 调用方可以用头避免令牌进访问日志。
	token := c.Query("token")
	if token == "" {
		token = c.GetHeader("X-Portal-Token")
	}
	portalCtx, err := h.service.ResolvePortalAccess(c.Request.Context(), c.Param("slug"), token)
	if err != nil {
		h.writePortalError(c, err)
		return nil
	}
	return portalCtx
}

// AuthorizePublicPortalFile 校验公开门户的图片/文件代理请求并统一输出错误信封。
func (h *WikiPortalHandler) AuthorizePublicPortalFile(
	c *gin.Context, rawReference string,
) (*types.PortalContext, string, bool) {
	token := c.Query("token")
	if token == "" {
		token = c.GetHeader("X-Portal-Token")
	}
	portalCtx, normalizedRef, err := h.service.AuthorizePortalFile(
		c.Request.Context(), c.Param("slug"), token, rawReference,
	)
	if err != nil {
		h.writePortalError(c, err)
		return nil, "", false
	}
	return portalCtx, normalizedRef, true
}

// PublicPortalMeta godoc
// @Summary      只读门户元信息 + 目录树（公开面）
// @Tags         WikiPortals
// @Produce      json
// @Router       /portal/{slug} [get]
func (h *WikiPortalHandler) PublicPortalMeta(c *gin.Context) {
	portalCtx := h.resolvePortalAccess(c)
	if portalCtx == nil {
		return
	}
	catalog, err := h.service.PortalCatalog(c.Request.Context(), portalCtx)
	if err != nil {
		h.writePortalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"kb_id":       portalCtx.Portal.KBID,
			"slug":        portalCtx.Portal.Slug,
			"title":       portalCtx.Portal.Title,
			"description": portalCtx.Portal.Description,
			"access_mode": string(portalCtx.Portal.AccessMode),
			"catalog":     catalog,
		},
	})
}

// PublicPortalPage godoc
// @Summary      只读门户单页（公开面）
// @Tags         WikiPortals
// @Produce      json
// @Router       /portal/{slug}/pages/{page_slug} [get]
func (h *WikiPortalHandler) PublicPortalPage(c *gin.Context) {
	portalCtx := h.resolvePortalAccess(c)
	if portalCtx == nil {
		return
	}
	// 任务179/A90 返工 P1-4：路由用通配段接收层级 slug（guides/travel-policy），
	// gin 会把前导 "/" 一起放进参数，这里 TrimPrefix 还原成裸 slug。
	pageSlug := strings.TrimPrefix(c.Param("page_slug"), "/")
	view, err := h.service.PortalPage(c.Request.Context(), portalCtx, pageSlug)
	if err != nil {
		h.writePortalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": view})
}

// PublicPortalSearch godoc
// @Summary      门户内检索（公开面）
// @Tags         WikiPortals
// @Produce      json
// @Router       /portal/{slug}/search [get]
func (h *WikiPortalHandler) PublicPortalSearch(c *gin.Context) {
	portalCtx := h.resolvePortalAccess(c)
	if portalCtx == nil {
		return
	}
	limit, _ := strconv.Atoi(c.Query("limit"))
	hits, err := h.service.PortalSearch(c.Request.Context(), portalCtx, c.Query("query"), limit)
	if err != nil {
		h.writePortalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": hits})
}

// 编译期确认服务实现满足处理器需要的面。
var _ WikiPortalServicePort = (*service.WikiPortalService)(nil)
