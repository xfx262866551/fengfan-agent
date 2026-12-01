package handler

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// 任务181/A92：上级交互指令的 HTTP 面。
//
// **没有 PUT/PATCH 正文的路由，也没有 DELETE 指令的路由**——不可篡改性的
// 一半就在这里：连入口都不存在。状态推进用语义明确的 POST 子路径
// （/read /reply /complete），每个只动 status 与时间戳。
type SupervisorDirectiveServicePort interface {
	CreateDirective(ctx context.Context, in types.DirectiveCreateInput) ([]*types.SupervisorDirective, error)
	MarkRead(ctx context.Context, directiveID string) (*types.SupervisorDirective, error)
	Reply(ctx context.Context, directiveID, summary string) (*types.SupervisorDirective, error)
	Complete(ctx context.Context, directiveID string) (*types.SupervisorDirective, error)
	ListDirectives(ctx context.Context, q types.DirectiveListQuery) ([]*types.SupervisorDirective, int64, error)
	Inbox(ctx context.Context, limit int) ([]*types.SupervisorDirective, error)
	PendingCount(ctx context.Context) (int, error)
	ExportDirectives(ctx context.Context, q types.DirectiveListQuery, sanitizeForCSV bool) ([]*service.DirectiveExportRow, error)
	ListEvents(ctx context.Context, directiveID string) ([]*types.DirectiveEvent, error)
}

// SupervisorDirectiveHandler 暴露发令、流转、台账与导出。
type SupervisorDirectiveHandler struct {
	service SupervisorDirectiveServicePort
}

// NewSupervisorDirectiveHandler 构造处理器。
func NewSupervisorDirectiveHandler(svc SupervisorDirectiveServicePort) *SupervisorDirectiveHandler {
	return &SupervisorDirectiveHandler{service: svc}
}

// writeDirectiveError 把服务层 sentinel 映射成 HTTP 状态。
func (h *SupervisorDirectiveHandler) writeDirectiveError(c *gin.Context, err error) {
	ctx := c.Request.Context()
	switch {
	case errors.Is(err, types.ErrDirectiveForbidden):
		c.Error(apperrors.NewForbiddenError(types.ErrDirectiveForbidden.Error()))
	case errors.Is(err, types.ErrDirectiveTargetInvalid):
		// 收件人不可用用 400：这是请求本身的问题（离职/停用/无部门），
		// 不是权限问题——发令者通常有权，只是目标不合格。
		c.Error(apperrors.NewBadRequestError(types.ErrDirectiveTargetInvalid.Error()))
	case errors.Is(err, types.ErrDirectiveInvalid):
		c.Error(apperrors.NewBadRequestError(types.ErrDirectiveInvalid.Error()))
	case errors.Is(err, types.ErrDirectiveNotFound):
		c.Error(apperrors.NewNotFoundError(types.ErrDirectiveNotFound.Error()))
	case errors.Is(err, types.ErrDirectiveStateConflict):
		c.Error(apperrors.NewConflictError(types.ErrDirectiveStateConflict.Error()))
	default:
		if appErr, ok := err.(*apperrors.AppError); ok {
			c.Error(appErr)
			return
		}
		logger.ErrorWithFields(ctx, err, nil)
		_ = c.Error(apperrors.NewInternalServerError("Failed to handle supervisor directive"))
	}
}

// directiveCreateRequest 是发令请求体。
type directiveCreateRequest struct {
	TargetUserID       string `json:"target_user_id"`
	TargetDeptTenantID uint64 `json:"target_dept_tenant_id"`
	Broadcast          bool   `json:"broadcast"`
	DirectiveType      string `json:"directive_type"`
	Title              string `json:"title" binding:"required"`
	Content            string `json:"content" binding:"required"`
	RelatedEntityType  string `json:"related_entity_type"`
	RelatedEntityID    string `json:"related_entity_id"`
}

// CreateDirective godoc
// @Summary      下发上级指令（单发 / 本部门群发）
// @Tags         SupervisorDirectives
// @Accept       json
// @Produce      json
// @Router       /tenants/{id}/directives [post]
func (h *SupervisorDirectiveHandler) CreateDirective(c *gin.Context) {
	var req directiveCreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewBadRequestError("invalid request body"))
		return
	}
	rows, err := h.service.CreateDirective(c.Request.Context(), types.DirectiveCreateInput{
		TargetUserID:       req.TargetUserID,
		TargetDeptTenantID: req.TargetDeptTenantID,
		Broadcast:          req.Broadcast,
		DirectiveType:      types.DirectiveType(req.DirectiveType),
		Title:              req.Title,
		Content:            req.Content,
		RelatedEntityType:  req.RelatedEntityType,
		RelatedEntityID:    req.RelatedEntityID,
	})
	if err != nil {
		h.writeDirectiveError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": rows})
}

// ListDirectives godoc
// @Summary      追溯台账检索（公司管理员全公司 / 部门管理员本部门 / 员工仅本人）
// @Tags         SupervisorDirectives
// @Produce      json
// @Router       /tenants/{id}/directives [get]
func (h *SupervisorDirectiveHandler) ListDirectives(c *gin.Context) {
	q := directiveQueryFromRequest(c)
	rows, total, err := h.service.ListDirectives(c.Request.Context(), q)
	if err != nil {
		h.writeDirectiveError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": rows, "total": total}})
}

// directiveQueryFromRequest 从 query 读检索条件。
func directiveQueryFromRequest(c *gin.Context) types.DirectiveListQuery {
	q := types.DirectiveListQuery{
		TargetUserID:  c.Query("target_user_id"),
		SenderUserID:  c.Query("sender_user_id"),
		Status:        types.DirectiveStatus(c.Query("status")),
		DirectiveType: types.DirectiveType(c.Query("directive_type")),
	}
	if raw := c.Query("target_dept_tenant_id"); raw != "" {
		if parsed, err := strconv.ParseUint(raw, 10, 64); err == nil {
			q.TargetDeptTenantID = parsed
		}
	}
	if raw := c.Query("since"); raw != "" {
		if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
			q.Since = parsed
		}
	}
	if raw := c.Query("until"); raw != "" {
		if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
			q.Until = parsed
		}
	}
	if raw := c.Query("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			q.Limit = parsed
		}
	}
	if raw := c.Query("offset"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			q.Offset = parsed
		}
	}
	return q
}

// Inbox godoc
// @Summary      我的待办指令
// @Tags         SupervisorDirectives
// @Produce      json
// @Router       /tenants/{id}/directives/inbox [get]
func (h *SupervisorDirectiveHandler) Inbox(c *gin.Context) {
	limit := 0
	if raw := c.Query("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			limit = parsed
		}
	}
	rows, err := h.service.Inbox(c.Request.Context(), limit)
	if err != nil {
		h.writeDirectiveError(c, err)
		return
	}
	pending, _ := h.service.PendingCount(c.Request.Context())
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    gin.H{"items": rows, "pending_count": pending},
	})
}

// MarkRead godoc
// @Summary      标记指令已读（仅收件人）
// @Tags         SupervisorDirectives
// @Produce      json
// @Router       /tenants/{id}/directives/{directive_id}/read [post]
func (h *SupervisorDirectiveHandler) MarkRead(c *gin.Context) {
	row, err := h.service.MarkRead(c.Request.Context(), c.Param("directive_id"))
	if err != nil {
		h.writeDirectiveError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": row})
}

// ReplyDirective godoc
// @Summary      回复指令（仅收件人）
// @Tags         SupervisorDirectives
// @Accept       json
// @Produce      json
// @Router       /tenants/{id}/directives/{directive_id}/reply [post]
func (h *SupervisorDirectiveHandler) ReplyDirective(c *gin.Context) {
	var req struct {
		Summary string `json:"summary" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewBadRequestError("summary is required"))
		return
	}
	row, err := h.service.Reply(c.Request.Context(), c.Param("directive_id"), req.Summary)
	if err != nil {
		h.writeDirectiveError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": row})
}

// CompleteDirective godoc
// @Summary      完结指令（仅发令人）
// @Tags         SupervisorDirectives
// @Produce      json
// @Router       /tenants/{id}/directives/{directive_id}/complete [post]
func (h *SupervisorDirectiveHandler) CompleteDirective(c *gin.Context) {
	row, err := h.service.Complete(c.Request.Context(), c.Param("directive_id"))
	if err != nil {
		h.writeDirectiveError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": row})
}

// ListDirectiveEvents godoc
// @Summary      指令事件流水（发令人/收件人/目标部门管理员/公司根管理员可读）
// @Tags         SupervisorDirectives
// @Produce      json
// @Router       /tenants/{id}/directives/{directive_id}/events [get]
func (h *SupervisorDirectiveHandler) ListDirectiveEvents(c *gin.Context) {
	events, err := h.service.ListEvents(c.Request.Context(), c.Param("directive_id"))
	if err != nil {
		h.writeDirectiveError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": events})
}

// ExportDirectives godoc
// @Summary      追溯台账导出（CSV / JSONL，CSV 经公式注入中和）
// @Tags         SupervisorDirectives
// @Produce      text/csv
// @Router       /tenants/{id}/directives/export [get]
func (h *SupervisorDirectiveHandler) ExportDirectives(c *gin.Context) {
	q := directiveQueryFromRequest(c)
	format := c.Query("format")
	// 任务181/A92 返工 P2：CSV 中和下沉到服务层（第二个导出入口也不会漏），
	// JSONL 保留原文——公式注入只对表格软件成立。
	rows, err := h.service.ExportDirectives(c.Request.Context(), q, format != "jsonl")
	if err != nil {
		h.writeDirectiveError(c, err)
		return
	}
	if format == "jsonl" {
		c.Header("Content-Type", "application/x-ndjson; charset=utf-8")
		c.Header("Content-Disposition", `attachment; filename="directives.jsonl"`)
		enc := json.NewEncoder(c.Writer)
		for _, row := range rows {
			// JSONL 不经过 CSV 转义（无公式注入面），直接按行编码。
			_ = enc.Encode(row)
		}
		return
	}

	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="directives.csv"`)
	// 带 BOM：Excel 打开中文 CSV 才不会乱码。
	_, _ = c.Writer.WriteString("\uFEFF")
	writer := csv.NewWriter(c.Writer)
	defer writer.Flush()
	_ = writer.Write([]string{
		"id", "sent_at", "sender", "target", "dept_tenant_id",
		"type", "status", "title", "content", "reply_summary",
	})
	for _, row := range rows {
		// 每个用户可控字段都过 SanitizeCSVCell：`=CMD()` / `+1` / `@SUM`
		// 会被加前导单引号，防止在表格软件里被当公式执行。
		// 中和已在服务层完成（ExportDirectives(sanitizeForCSV=true)），
		// 这里只负责编码。
		_ = writer.Write([]string{
			row.ID, row.SentAt, row.Sender, row.Target,
			strconv.FormatUint(row.DeptTenant, 10),
			row.Type, row.Status, row.Title, row.Content, row.Reply,
		})
	}
}
