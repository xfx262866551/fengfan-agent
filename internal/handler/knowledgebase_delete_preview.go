package handler

import (
	"context"
	"net/http"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// KnowledgeBaseDeletePreviewer is a read-only, separately wired dependency.
type KnowledgeBaseDeletePreviewer interface {
	PreviewKnowledgeBaseDelete(context.Context, *types.KnowledgeBase) (*types.KnowledgeBaseDeletePreview, error)
}

func (h *KnowledgeBaseHandler) SetDeletePreviewService(svc KnowledgeBaseDeletePreviewer) {
	h.deletePreviewService = svc
}

// GetKnowledgeBaseDeletePreview applies precisely the same owner-tenant/admin
// check as DeleteKnowledgeBase, using the caller's Gin tenant, not the request
// tenant that KBAccessWrite may have rewritten for a shared KB.
func (h *KnowledgeBaseHandler) GetKnowledgeBaseDeletePreview(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	kb, _, _, permission, err := h.validateAndGetKnowledgeBase(c)
	if err != nil {
		_ = c.Error(err)
		return
	}
	tenantID := c.GetUint64(types.TenantIDContextKey.String())
	if kb.TenantID != tenantID || permission != types.OrgRoleAdmin {
		_ = c.Error(apperrors.NewForbiddenError("Only knowledge base owner can delete"))
		return
	}
	if h.deletePreviewService == nil {
		_ = c.Error(apperrors.NewInternalServerError("Knowledge base delete preview is unavailable"))
		return
	}
	preview, err := h.deletePreviewService.PreviewKnowledgeBaseDelete(c.Request.Context(), kb)
	if err != nil {
		_ = c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": preview})
}
