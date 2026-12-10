package handler

import (
	goerrors "errors"
	"strconv"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/i18n"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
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
		// Reason 仅点踩时有意义（outdated/missing_citation/wrong_scope/
		// irrelevant/other）。缺省空串 = 未分类，旧客户端不受影响。
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(400, apperrors.NewBadRequestError(err.Error()))
		return
	}
	caller := callerFromContext(c)
	fb, err := h.svc.Submit(c.Request.Context(), caller.TenantID, caller.UserID,
		body.SessionID, body.MessageID, body.Question, body.Rating, body.Comment, body.Reason)
	if err != nil {
		if err == service.ErrInvalidFeedback || err == service.ErrInvalidFeedbackReason {
			c.JSON(400, apperrors.NewBadRequestError(err.Error()))
			return
		}
		c.JSON(500, apperrors.NewInternalServerError("failed to record feedback"))
		return
	}
	c.JSON(200, gin.H{"success": true, "id": fb.ID, "reason": fb.Reason})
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

// Pending godoc
// @Summary      待处理点踩队列
// @Description  运营治理页的待处理队列：按原因筛选、分页、倒序；reason_counts 给出全部原因桶
// @Tags         运营统计
// @Produce      json
// @Param        id      path  string true  "空间ID"
// @Param        reason  query string false "outdated/missing_citation/wrong_scope/irrelevant/other"
// @Param        limit   query int    false "条数（默认 50，上限 200）"
// @Param        offset  query int    false "偏移（默认 0）"
// @Success      200 {object} map[string]any
// @Router       /tenants/{id}/feedback/pending [get]
func (h *FeedbackHandler) Pending(c *gin.Context) {
	limit := 50
	if raw := c.Query("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed <= 200 {
			limit = parsed
		}
	}
	offset := 0
	if raw := c.Query("offset"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 0 {
			offset = parsed
		}
	}
	caller := types.CallerFromContext(c.Request.Context())
	queue, err := h.svc.PendingDown(c.Request.Context(), caller, c.Query("reason"), limit, offset)
	if err != nil {
		if err == service.ErrInvalidFeedbackReason {
			c.JSON(400, apperrors.NewBadRequestError(err.Error()))
			return
		}
		writeAppErrorOrInternal(c, err, "failed to list pending feedback")
		return
	}
	c.JSON(200, gin.H{"success": true, "data": queue})
}

// promoteFAQRequest 是 POST /tenants/:id/feedback/:feedback_id/promote-faq 的请求体。
//
// 三个字段都必填：kb_id 决定写进哪个库，question/answer 是 FAQ 条目的正文。
// 抽成具名类型让 swag 生成 definition，操作目录才能读到并让模型填。
//
// 任务192/A103：反馈提交、黄金集候选与待处理队列**刻意不纳入目录**——三者
// 都带用户提问原文，属隐私白名单之外的正文，助手不应读取。只有"转 FAQ"这个
// 写动作进入目录。
type promoteFAQRequest struct {
	// KBID 目标知识库 ID（需要该库的写权限）。
	KBID string `json:"kb_id" binding:"required" extensions:"x-agent,x-agent-required"`
	// Question 标准问（用户提问原文由管理员确认后填入）。
	Question string `json:"question" binding:"required" extensions:"x-agent,x-agent-required"`
	// Answer 标准答。
	Answer string `json:"answer" binding:"required" extensions:"x-agent,x-agent-required"`
}

// PromoteFAQ godoc
// @Summary      点踩一键转 FAQ
// @Description  把一条待处理点踩写成目标库的 FAQ 条目；目标库无写权限返回 403
// @Tags         运营统计
// @Accept       json
// @Produce      json
// @Param        id           path string true "空间ID" extensions(x-agent=workspace_id)
// @Param        feedback_id  path string true "反馈ID" extensions(x-agent=feedback_id)
// @Param        body         body   promoteFAQRequest true "FAQ 内容"
// @Success      200 {object} handler.SuccessResponse
// @Security     Bearer
// @x-agent      {"id":"feedback.promote_faq","role":"admin","risk":"write","label_param":"feedback_id","always_confirm":true}
// @x-agent-hint "Turns one down-rated question into a FAQ entry in the target knowledge base. Company admins only; needs write access to that base."
// @Router       /tenants/{id}/feedback/{feedback_id}/promote-faq [post]
func (h *FeedbackHandler) PromoteFAQ(c *gin.Context) {
	feedbackID := c.Param("feedback_id")
	if feedbackID == "" {
		c.JSON(400, apperrors.NewBadRequestError("feedback_id is required"))
		return
	}
	var body promoteFAQRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(400, apperrors.NewBadRequestError(err.Error()))
		return
	}
	caller := types.CallerFromContext(c.Request.Context())
	result, err := h.svc.PromoteToFAQ(c.Request.Context(), caller, feedbackID,
		service.PromoteFAQInput{KBID: body.KBID, Question: body.Question, Answer: body.Answer})
	if err != nil {
		writeAppErrorOrInternal(c, err, "failed to promote feedback to FAQ")
		return
	}
	c.JSON(200, gin.H{"success": true, "data": result})
}

// writeAppErrorOrInternal 把 *AppError 按其 HTTPCode 输出，其余落到 500。
// 抽出来是为了让 Pending / PromoteFAQ 两个端点共用同一套错误映射：
// 403（只读库、非公司管理员）与 404（反馈不存在）必须原样透出，
// 不能被统一压成 500。
func writeAppErrorOrInternal(c *gin.Context, err error, fallback string) {
	var appErr *apperrors.AppError
	if goerrors.As(err, &appErr) {
		c.JSON(appErr.HTTPCode, gin.H{"success": false, "error": gin.H{
			"code": appErr.Code, "message": i18n.Localize(c.Request.Context(), appErr.Message), "details": appErr.Details,
		}})
		return
	}
	// 非 AppError（底层存储/索引错误）在响应里保持通用文案，但必须把真实
	// 原因写进日志——否则 500 只剩一句"失败"，排障时无从下手。
	logger.ErrorWithFields(c.Request.Context(), err, map[string]interface{}{
		"handler": fallback,
	})
	c.JSON(500, apperrors.NewInternalServerError(fallback))
}
