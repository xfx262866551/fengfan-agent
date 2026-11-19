package handler

import (
	"strconv"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/gin-gonic/gin"
)

// FeedbackHandler 答案反馈 API（tasks.md 任务27）：
// 点踩的问题进入黄金集候选，由 eval-runner 导出跑批。
type FeedbackHandler struct {
	svc *service.FeedbackService
}

// NewFeedbackHandler constructs the handler.
func NewFeedbackHandler(svc *service.FeedbackService) *FeedbackHandler {
	return &FeedbackHandler{svc: svc}
}

// Submit godoc
// @Summary      提交答案反馈
// @Description  rating=down 且带 question 的反馈进入黄金集候选
// @Tags         运营统计
// @Accept       json
// @Produce      json
// @Param        id    path string true "空间ID"
// @Param        body  body   object true "{question, rating: up|down, session_id?, message_id?, comment?}"
// @Success      200 {object} map[string]any
// @Router       /tenants/{id}/feedback [post]
func (h *FeedbackHandler) Submit(c *gin.Context) {
	var body struct {
		Question  string `json:"question" binding:"required"`
		Rating    string `json:"rating" binding:"required"`
		SessionID string `json:"session_id"`
		MessageID string `json:"message_id"`
		Comment   string `json:"comment"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(400, apperrors.NewBadRequestError(err.Error()))
		return
	}
	caller := callerFromContext(c)
	fb, err := h.svc.Submit(c.Request.Context(), caller.TenantID, caller.UserID,
		body.SessionID, body.MessageID, body.Question, body.Rating, body.Comment)
	if err != nil {
		if err == service.ErrInvalidFeedback {
			c.JSON(400, apperrors.NewBadRequestError(err.Error()))
			return
		}
		c.JSON(500, apperrors.NewInternalServerError("failed to record feedback"))
		return
	}
	c.JSON(200, gin.H{"success": true, "id": fb.ID})
}

// GoldenCandidates godoc
// @Summary      黄金集候选（点踩问题）
// @Description  返回未导出过的点踩问题，供评测跑批追加用例
// @Tags         运营统计
// @Produce      json
// @Param        id     path  string true "空间ID"
// @Param        limit  query int    false "条数（默认 100）"
// @Success      200 {object} map[string]any
// @Router       /tenants/{id}/feedback/golden-candidates [get]
func (h *FeedbackHandler) GoldenCandidates(c *gin.Context) {
	limit := 100
	if raw := c.Query("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed <= 500 {
			limit = parsed
		}
	}
	caller := callerFromContext(c)
	rows, err := h.svc.GoldenCandidates(c.Request.Context(), caller.TenantID, limit)
	if err != nil {
		c.JSON(500, apperrors.NewInternalServerError("failed to list golden candidates"))
		return
	}
	items := make([]gin.H, 0, len(rows))
	for _, row := range rows {
		items = append(items, gin.H{
			"id": row.ID, "question": row.Question,
			"session_id": row.SessionID, "message_id": row.MessageID,
			"created_at": row.CreatedAt,
		})
	}
	c.JSON(200, gin.H{"success": true, "candidates": items})
}
