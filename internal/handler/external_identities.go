package handler

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// ExternalIdentityHandler 渠道外部身份映射 API（任务10/16/132）：
// 钉钉/飞书/企微的外部账号 ↔ 内部用户（严格 1 对 1），支持管理员管理与用户自助查询/解绑。
type ExternalIdentityHandler struct {
	svc *service.ExternalIdentityService
}

// NewExternalIdentityHandler constructs the handler.
func NewExternalIdentityHandler(svc *service.ExternalIdentityService) *ExternalIdentityHandler {
	return &ExternalIdentityHandler{svc: svc}
}

func mapIdentityError(c *gin.Context, err error) bool {
	if err == nil {
		return false
	}
	switch {
	case errors.Is(err, service.ErrForbidden):
		c.JSON(http.StatusForbidden, apperrors.NewForbiddenError("forbidden"))
	case errors.Is(err, service.ErrInvalidIdentity):
		c.JSON(http.StatusBadRequest, apperrors.NewBadRequestError(err.Error()))
	case errors.Is(err, service.ErrIdentityNotFound):
		c.JSON(http.StatusNotFound, apperrors.NewNotFoundError(err.Error()))
	case errors.Is(err, service.ErrIdentityAlreadyBound),
		errors.Is(err, service.ErrUserAlreadyBound),
		errors.Is(err, service.ErrCannotUnbindOnlyLogin):
		c.JSON(http.StatusConflict, apperrors.NewConflictError(err.Error()))
	default:
		logger.Errorf(c.Request.Context(), "external identity error: %v", err)
		c.JSON(http.StatusInternalServerError, apperrors.NewInternalServerError("external identity operation failed"))
	}
	return true
}

func serializeExternalIdentities(rows []*types.ExternalIdentity) []gin.H {
	items := make([]gin.H, 0, len(rows))
	for _, row := range rows {
		items = append(items, gin.H{
			"id":                   row.ID,
			"source":               row.Source,
			"external_user_id":     row.ExternalUserID,
			"external_union_id":    row.ExternalUnionID,
			"user_id":              row.UserID,
			"org_node_external_id": row.OrgNodeExternalID,
			"created_at":           row.CreatedAt,
			"updated_at":           row.UpdatedAt,
		})
	}
	return items
}

// Upsert godoc
// @Summary      建立/刷新外部身份映射
// @Description  source=dingtalk|feishu|wecom；严格 1 对 1，冲突返回 409
// @Tags         企业平台
// @Accept       json
// @Produce      json
// @Param        id    path string true "空间ID"
// @Param        body  body   object true "{source, external_user_id, user_id, external_union_id?, org_node_external_id?}"
// @Success      200 {object} map[string]any
// @Router       /tenants/{id}/external-identities [put]
func (h *ExternalIdentityHandler) Upsert(c *gin.Context) {
	var body struct {
		Source            string `json:"source" binding:"required"`
		ExternalUserID    string `json:"external_user_id" binding:"required"`
		UserID            string `json:"user_id" binding:"required"`
		ExternalUnionID   string `json:"external_union_id"`
		OrgNodeExternalID string `json:"org_node_external_id"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, apperrors.NewBadRequestError(err.Error()))
		return
	}
	identity, err := h.svc.Upsert(c.Request.Context(), callerFromContext(c),
		body.Source, body.ExternalUserID, body.ExternalUnionID, body.UserID, body.OrgNodeExternalID)
	if mapIdentityError(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "identity": identity})
}

// List godoc
// @Summary      外部身份映射列表
// @Tags         企业平台
// @Produce      json
// @Param        id      path  string true "空间ID"
// @Param        source  query string false "dingtalk|feishu|wecom（默认 dingtalk）"
// @Param        limit   query int    false "条数（默认 200）"
// @Success      200 {object} map[string]any
// @Router       /tenants/{id}/external-identities [get]
func (h *ExternalIdentityHandler) List(c *gin.Context) {
	source := c.DefaultQuery("source", "dingtalk")
	limit := 200
	if raw := c.Query("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed <= 500 {
			limit = parsed
		}
	}
	rows, err := h.svc.List(c.Request.Context(), callerFromContext(c), source, limit)
	if mapIdentityError(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "identities": serializeExternalIdentities(rows)})
}

// ListMine godoc
// @Summary      查看我绑定的外部账号列表
// @Tags         认证
// @Produce      json
// @Success      200 {object} map[string]any
// @Router       /auth/external-identities/mine [get]
func (h *ExternalIdentityHandler) ListMine(c *gin.Context) {
	userID, ok := types.UserIDFromContext(c.Request.Context())
	if !ok || strings.TrimSpace(userID) == "" {
		c.JSON(http.StatusUnauthorized, apperrors.NewUnauthorizedError("unauthorized"))
		return
	}
	rows, err := h.svc.ListMine(c.Request.Context(), userID)
	if mapIdentityError(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "identities": serializeExternalIdentities(rows)})
}

// UnbindMine godoc
// @Summary      自助解绑指定渠道外部账号
// @Tags         认证
// @Produce      json
// @Param        source path string true "dingtalk|feishu|wecom"
// @Success      200 {object} map[string]any
// @Router       /auth/external-identities/mine/{source} [delete]
func (h *ExternalIdentityHandler) UnbindMine(c *gin.Context) {
	userID, ok := types.UserIDFromContext(c.Request.Context())
	if !ok || strings.TrimSpace(userID) == "" {
		c.JSON(http.StatusUnauthorized, apperrors.NewUnauthorizedError("unauthorized"))
		return
	}
	source := c.Param("source")
	if err := h.svc.UnbindMine(c.Request.Context(), userID, source); mapIdentityError(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// DeleteByAdmin godoc
// @Summary      管理员解除指定外部身份绑定
// @Tags         企业平台
// @Produce      json
// @Param        id           path string true "空间ID"
// @Param        identity_id  path string true "绑定记录ID"
// @Success      200 {object} map[string]any
// @Router       /tenants/{id}/external-identities/{identity_id} [delete]
func (h *ExternalIdentityHandler) DeleteByAdmin(c *gin.Context) {
	identityID := c.Param("identity_id")
	if err := h.svc.UnbindByAdmin(c.Request.Context(), callerFromContext(c), identityID); mapIdentityError(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}
