package handler

import (
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/gin-gonic/gin"
)

// SessionHistoryHandler 会话历史自助导出 API（A15）。
// 删除复用上游 SessionService.DeleteSession（/sessions/:id），不在此重复实现。
type SessionHistoryHandler struct {
	svc *service.SessionHistoryService
}

// NewSessionHistoryHandler constructs the handler.
func NewSessionHistoryHandler(svc *service.SessionHistoryService) *SessionHistoryHandler {
	return &SessionHistoryHandler{svc: svc}
}

// Export godoc
// @Summary      导出会话历史
// @Description  仅会话 owner 可导出；format=json（默认）或 markdown 下载
// @Tags         会话
// @Produce      json
// @Param        id      path  string true "空间 ID"
// @Param        session_id path string true "会话 ID"
// @Param        format  query string false "json|markdown（默认 json）"
// @Success      200 {object} map[string]any
// @Failure      404 {object} github_com_Tencent_WeKnora_internal_errors.AppError
// @Router       /tenants/{id}/sessions/{session_id}/export [get]
func (h *SessionHistoryHandler) Export(c *gin.Context) {
	caller := callerFromContext(c)
	// 路由组内通配符名为 :session_id；兼容 :id 便于直接挂到 /sessions/:id 上。
	sessionID := strings.TrimSpace(c.Param("session_id"))
	if sessionID == "" {
		sessionID = strings.TrimSpace(c.Param("id"))
	}
	if sessionID == "" {
		c.JSON(400, apperrors.NewBadRequestError("session id is required"))
		return
	}
	export, err := h.svc.ExportSession(c.Request.Context(), caller.UserID, sessionID)
	if err != nil {
		c.JSON(404, apperrors.NewNotFoundError("session not found"))
		return
	}
	if strings.EqualFold(c.Query("format"), "markdown") {
		filename := fmt.Sprintf("session-%s.md", sessionID)
		c.Header("Content-Disposition", `attachment; filename="`+filename+`"`)
		c.Data(200, "text/markdown; charset=utf-8", []byte(export.Markdown()))
		return
	}
	c.JSON(200, gin.H{"success": true, "export": export})
}
