package handler

import (
	"strconv"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/gin-gonic/gin"
)

// ExternalIdentityHandler 渠道外部身份映射 API（任务10/16）：
// 钉钉/飞书/企微的外部账号 → 内部用户，渠道消息按映射解析真实权限。
type ExternalIdentityHandler struct {
	svc *service.ExternalIdentityService
}

// NewExternalIdentityHandler constructs the handler.
func NewExternalIdentityHandler(svc *service.ExternalIdentityService) *ExternalIdentityHandler {
	return &ExternalIdentityHandler{svc: svc}
}

// Upsert godoc
// @Summary      建立/修正外部身份映射
// @Description  source=dingtalk|feishu|wecom；同一 (source, external_user_id) 幂等覆盖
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
		c.JSON(400, apperrors.NewBadRequestError(err.Error()))
		return
	}
	identity, err := h.svc.Upsert(c.Request.Context(), callerFromContext(c),
		body.Source, body.ExternalUserID, body.ExternalUnionID, body.UserID, body.OrgNodeExternalID)
	if err != nil {
		if err == service.ErrForbidden {
			c.JSON(403, apperrors.NewForbiddenError("forbidden"))
			return
		}
		if err == service.ErrInvalidIdentity {
			c.JSON(400, apperrors.NewBadRequestError(err.Error()))
			return
		}
		logger.Errorf(c.Request.Context(), "failed to save identity mapping: %v", err)
		c.JSON(500, apperrors.NewInternalServerError("failed to save identity mapping"))
		return
	}
	c.JSON(200, gin.H{"success": true, "identity": identity})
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
	if err != nil {
		if err == service.ErrForbidden {
			c.JSON(403, apperrors.NewForbiddenError("forbidden"))
			return
		}
		if err == service.ErrInvalidIdentity {
			c.JSON(400, apperrors.NewBadRequestError(err.Error()))
			return
		}
		c.JSON(500, apperrors.NewInternalServerError("failed to list identity mappings"))
		return
	}
	items := make([]gin.H, 0, len(rows))
	for _, row := range rows {
		items = append(items, gin.H{
			"id": row.ID, "source": row.Source,
			"external_user_id":     row.ExternalUserID,
			"external_union_id":    row.ExternalUnionID,
			"user_id":              row.UserID,
			"org_node_external_id": row.OrgNodeExternalID,
			"updated_at":           row.UpdatedAt,
		})
	}
	c.JSON(200, gin.H{"success": true, "identities": items})
}
