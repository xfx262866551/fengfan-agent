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
	CreateAIDirective(ctx context.Context, in types.DirectiveCreateInput) (*types.SupervisorDirective, error)
	ConfirmAIDirective(ctx context.Context, directiveID string) (*types.SupervisorDirective, error)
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
	case errors.Is(err, types.ErrDirectiveConfirmForbidden):
		c.Error(apperrors.NewForbiddenError(types.ErrDirectiveConfirmForbidden.Error()))
	case errors.Is(err, types.ErrDirectiveSenderOffline):
		// 发起人离线：用 409 Conflict 而非 403（身份正确但条件不满足）。
		c.Error(apperrors.NewConflictError(types.ErrDirectiveSenderOffline.Error()))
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
//
// 任务192/A103：x-agent 暴露「发给谁、说什么」。target_user_id 与
// broadcast 二选一由 service 校验；related_entity_* 是内部关联，不暴露
// （助手不该伪造与某条业务记录的关联）。
type directiveCreateRequest struct {
	TargetUserID       string `json:"target_user_id" extensions:"x-agent"`                                       // 收件人用户ID（单发）
	TargetDeptTenantID uint64 `json:"target_dept_tenant_id"`                                                     // 目标部门（服务端推导）
	Broadcast          bool   `json:"broadcast" extensions:"x-agent"`                                            // 本部门群发
	DirectiveType      string `json:"directive_type" extensions:"x-agent" enums:"instruct,urge,assign,feedback"` // 指令类型
	Title              string `json:"title" binding:"required" extensions:"x-agent"`                             // 标题
	Content            string `json:"content" binding:"required" extensions:"x-agent"`                           // 正文
	RelatedEntityType  string `json:"related_entity_type"`
	RelatedEntityID    string `json:"related_entity_id"`
}

// CreateDirective godoc
// @Summary      下发上级指令（单发 / 本部门群发）
// @Tags         SupervisorDirectives
// @Accept       json
// @Produce      json
// @Param        id path string true "部门租户ID" extensions(x-agent=dept_tenant_id)
// @Param        request body directiveCreateRequest true "指令内容"
// @Success      201 {object} handler.DataResponse{data=[]types.SupervisorDirective}
// @Security     Bearer
// @x-agent      {"id":"directive.create","role":"admin","risk":"write","label_param":"title"}
// @x-agent-hint "Sends a supervisor directive to one colleague (target_user_id) or broadcasts to the caller's department (broadcast=true). Owner/admin only for broadcast; the sender cannot target themselves. The directive is immutable once sent."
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
// @Param        id path string true "部门租户ID" extensions(x-agent=dept_tenant_id)
// @Param        status query string false "按状态筛选" extensions(x-agent)
// @Param        directive_type query string false "按类型筛选" extensions(x-agent)
// @Param        target_user_id query string false "按收件人筛选" extensions(x-agent)
// @Param        target_kind query string false "按目标类型筛选（human/ai_agent/ai_automation）" extensions(x-agent)
// @Param        target_entity_id query string false "按AI实体ID筛选" extensions(x-agent)
// @Param        limit query int false "条数上限" extensions(x-agent,x-agent-maximum=100)
// @Param        offset query int false "偏移" extensions(x-agent)
// @Success      200 {object} directiveListResponse
// @Security     Bearer
// @x-agent      {"id":"directive.list","risk":"read","max_items":100}
// @x-agent-hint "Searches the directive ledger. An employee sees only directives addressed to them; a department admin sees their department; a company admin sees the whole company."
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
		TargetUserID:   c.Query("target_user_id"),
		SenderUserID:   c.Query("sender_user_id"),
		TargetKind:     types.DirectiveTargetKind(c.Query("target_kind")),
		TargetEntityID: c.Query("target_entity_id"),
		Status:         types.DirectiveStatus(c.Query("status")),
		DirectiveType:  types.DirectiveType(c.Query("directive_type")),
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
// @Param        id path string true "部门租户ID" extensions(x-agent=dept_tenant_id)
// @Param        limit query int false "条数上限" extensions(x-agent,x-agent-maximum=100)
// @Success      200 {object} directiveInboxResponse
// @Security     Bearer
// @x-agent      {"id":"directive.inbox","risk":"read","max_items":100}
// @x-agent-hint "The caller's own pending directives, newest first, with a pending count."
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
// @Param        id path string true "部门租户ID" extensions(x-agent=dept_tenant_id)
// @Param        directive_id path string true "指令ID" extensions(x-agent=directive_id)
// @Success      200 {object} handler.DataResponse{data=types.SupervisorDirective}
// @Security     Bearer
// @x-agent      {"id":"directive.mark_read","role":"viewer","risk":"write","label_param":"directive_id"}
// @x-agent-hint "Marks a directive addressed to the caller as read. Only the recipient may do this."
// @Router       /tenants/{id}/directives/{directive_id}/read [post]
func (h *SupervisorDirectiveHandler) MarkRead(c *gin.Context) {
	row, err := h.service.MarkRead(c.Request.Context(), c.Param("directive_id"))
	if err != nil {
		h.writeDirectiveError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": row})
}

// directiveReplyRequest 是回复请求体（任务192/A103：summary 暴露给对话）。
type directiveReplyRequest struct {
	Summary string `json:"summary" binding:"required" extensions:"x-agent"` // 工作进展摘要
}

// 任务192/A103：操作目录需要真实的响应类型才能做字段投影。下面两个包装
// 类型只用于 Swagger 声明（handler 仍按 gin.H 组装），字段与实现一致。
//
// directiveListResponse 是追溯台账的列表响应。
type directiveListResponse struct {
	Success bool              `json:"success"`
	Data    directiveListData `json:"data"`
}

type directiveListData struct {
	Items []*types.SupervisorDirective `json:"items" extensions:"x-agent"`
	Total int                          `json:"total" extensions:"x-agent"`
}

// directiveInboxResponse 是我的待办指令响应。
type directiveInboxResponse struct {
	Success bool               `json:"success"`
	Data    directiveInboxData `json:"data"`
}

type directiveInboxData struct {
	Items        []*types.SupervisorDirective `json:"items" extensions:"x-agent"`
	PendingCount int                          `json:"pending_count" extensions:"x-agent"`
}

// ReplyDirective godoc
// @Summary      回复指令（仅收件人）
// @Tags         SupervisorDirectives
// @Accept       json
// @Produce      json
// @Param        id path string true "部门租户ID" extensions(x-agent=dept_tenant_id)
// @Param        directive_id path string true "指令ID" extensions(x-agent=directive_id)
// @Param        request body directiveReplyRequest true "{summary}"
// @Success      200 {object} handler.DataResponse{data=types.SupervisorDirective}
// @Security     Bearer
// @x-agent      {"id":"directive.reply","role":"viewer","risk":"write","label_param":"directive_id"}
// @x-agent-hint "Replies to a directive with a work summary. Only the recipient may reply; the directive body and its replies are append-only."
// @Router       /tenants/{id}/directives/{directive_id}/reply [post]
func (h *SupervisorDirectiveHandler) ReplyDirective(c *gin.Context) {
	var req directiveReplyRequest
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
// @Param        id path string true "部门租户ID" extensions(x-agent=dept_tenant_id)
// @Param        directive_id path string true "指令ID" extensions(x-agent=directive_id)
// @Success      200 {object} handler.DataResponse{data=types.SupervisorDirective}
// @Security     Bearer
// @x-agent      {"id":"directive.complete","role":"admin","risk":"write","label_param":"directive_id"}
// @x-agent-hint "Closes a directive. Only the sender may complete it; the state machine only moves forward."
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
// @Param        id path string true "部门租户ID" extensions(x-agent=dept_tenant_id)
// @Param        directive_id path string true "指令ID" extensions(x-agent=directive_id)
// @Success      200 {object} handler.DataResponse{data=[]types.DirectiveEvent}
// @Security     Bearer
// @x-agent      {"id":"directive.events","risk":"read","max_items":100}
// @x-agent-hint "Append-only event timeline of one directive: created, read, replied, completed."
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
//
// 任务192/A103：**刻意不纳入操作目录**。CSV/JSONL 是流式下载，模型拿不到
// 有意义的投影字段；导出动作由用户在台账页自行完成。
const maxDirectiveExportRows = 5000

func (h *SupervisorDirectiveHandler) ExportDirectives(c *gin.Context) {
	q := directiveQueryFromRequest(c)
	if q.Limit <= 0 || q.Limit > maxDirectiveExportRows {
		q.Limit = maxDirectiveExportRows
	}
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

// 任务194/A105：AI 指令请求体与确认端点。

// directiveCreateAIRequest 是向 AI 工位发令的请求体。
type directiveCreateAIRequest struct {
	TargetKind     string `json:"target_kind" binding:"required" extensions:"x-agent" enums:"ai_agent,ai_automation"` // AI 目标类型
	TargetEntityID string `json:"target_entity_id" binding:"required" extensions:"x-agent"`                           // AI 实体ID
	DirectiveType  string `json:"directive_type" extensions:"x-agent" enums:"instruct,urge,assign,feedback"`          // 指令类型
	Title          string `json:"title" binding:"required" extensions:"x-agent"`                                      // 标题
	Content        string `json:"content" binding:"required" extensions:"x-agent"`                                    // 正文
}

// CreateAIDirective godoc
// @Summary      向 AI 数字员工工位下发指令（本部门成员/公司管理员可向有权调用的共享 AI 发令）
// @Tags         SupervisorDirectives
// @Accept       json
// @Produce      json
// @Param        id path string true "部门租户ID" extensions(x-agent=dept_tenant_id)
// @Param        request body directiveCreateAIRequest true "AI 指令内容"
// @Success      201 {object} handler.DataResponse{data=types.SupervisorDirective}
// @Security     Bearer
// @x-agent      {"id":"directive.create_ai","role":"viewer","risk":"write","label_param":"title","always_confirm":true}
// @x-agent-hint "Sends a directive to an AI office seat (shared agent or automation in the caller's department, or any company department for company admins). The directive enters pending_confirmation state; the sender must confirm online before execution starts."
// @Router       /tenants/{id}/directives/ai [post]
func (h *SupervisorDirectiveHandler) CreateAIDirective(c *gin.Context) {
	var req directiveCreateAIRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewBadRequestError("invalid request body"))
		return
	}
	row, err := h.service.CreateAIDirective(c.Request.Context(), types.DirectiveCreateInput{
		TargetKind:     types.DirectiveTargetKind(req.TargetKind),
		TargetEntityID: req.TargetEntityID,
		DirectiveType:  types.DirectiveType(req.DirectiveType),
		Title:          req.Title,
		Content:        req.Content,
	})
	if err != nil {
		h.writeDirectiveError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": row})
}

// ConfirmAIDirective godoc
// @Summary      发起人在线确认执行 AI 指令（仅发起人本人 + 在线）
// @Tags         SupervisorDirectives
// @Produce      json
// @Param        id path string true "部门租户ID" extensions(x-agent=dept_tenant_id)
// @Param        directive_id path string true "指令ID" extensions(x-agent=directive_id)
// @Success      200 {object} handler.DataResponse{data=types.SupervisorDirective}
// @Security     Bearer
// @x-agent      {"id":"directive.confirm_ai","role":"viewer","risk":"write","label_param":"directive_id","always_confirm":true}
// @x-agent-hint "Confirms execution of a pending AI directive. Only the original sender may confirm, and they must be online. Offline senders are rejected; the directive stays pending."
// @Router       /tenants/{id}/directives/{directive_id}/confirm [post]
func (h *SupervisorDirectiveHandler) ConfirmAIDirective(c *gin.Context) {
	row, err := h.service.ConfirmAIDirective(c.Request.Context(), c.Param("directive_id"))
	if err != nil {
		h.writeDirectiveError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": row})
}
