package session

import (
	stderrors "errors"
	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"net/http"
)

func reportSessionArchiveError(c *gin.Context, err error) {
	var app *errors.AppError
	switch {
	case stderrors.Is(err, errors.ErrSessionNotFound):
		_ = c.Error(errors.NewNotFoundError("Session not found"))
	case stderrors.As(err, &app):
		_ = c.Error(app)
	default:
		_ = c.Error(errors.NewInternalServerError(err.Error()))
	}
}

// ArchiveSession archives the owner-scoped session without deleting resources.
func (h *Handler) ArchiveSession(c *gin.Context) { h.setSessionArchived(c, true) }

// UnarchiveSession restores list visibility, never a soft-deleted session.
func (h *Handler) UnarchiveSession(c *gin.Context) { h.setSessionArchived(c, false) }

func (h *Handler) setSessionArchived(c *gin.Context, archived bool) {
	id := c.Param("session_id")
	if id == "" {
		_ = c.Error(errors.NewBadRequestError(errors.ErrInvalidSessionID.Error()))
		return
	}
	svc, ok := h.sessionService.(interfaces.SessionArchiveService)
	if !ok {
		_ = c.Error(errors.NewInternalServerError("session archive service unavailable"))
		return
	}
	row, err := svc.SetSessionArchived(c.Request.Context(), id, archived)
	if err != nil {
		reportSessionArchiveError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"id": row.ID, "archived_at": row.ArchivedAt}})
}
