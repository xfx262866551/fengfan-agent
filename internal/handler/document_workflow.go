package handler

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// 文档工作流 API（阶段2）：起草 / 提交 / 人审 / 下发。
//
// 权限在 service 层判定（作者/管理员），这里只做参数与错误映射。
// 关键端点：POST :wf_id/publish 与 GET :wf_id/export 在未审批时返回 409，
// 这是「未审不得下发」的对外表现。

// DocumentWorkflowHandler 文档工作流。
type DocumentWorkflowHandler struct {
	svc service.DocumentWorkflowService
}

// NewDocumentWorkflowHandler constructs the handler.
func NewDocumentWorkflowHandler(svc service.DocumentWorkflowService) *DocumentWorkflowHandler {
	return &DocumentWorkflowHandler{svc: svc}
}

// Create godoc
// @Summary 新建文档工作流
// @Tags 企业平台-文档工作流
// @Router /tenants/{id}/document-workflows [post]
func (h *DocumentWorkflowHandler) Create(c *gin.Context) {
	var in types.DocumentWorkflowDraftInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	detail, err := h.svc.Create(c.Request.Context(), in)
	if err != nil {
		writeDocumentWorkflowError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": detail})
}

// List godoc
// @Summary 列出文档工作流（支持审批部门视角）
// @Tags 企业平台-文档工作流
// @Router /tenants/{id}/document-workflows [get]
func (h *DocumentWorkflowHandler) List(c *gin.Context) {
	limit := 0
	if raw := c.Query("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			limit = n
		}
	}
	// 任务127 返工：路径里的租户 ID 就是页面上的「审批部门视角」。
	// 没有路径 ID 时按 0 处理（= 调用者本租户）；?scope=all 是总公司
	// 管理员的聚合视图。越权判定在 service 层（reviewScopes + 403）。
	var targetTenantID uint64
	if raw := c.Param("id"); raw != "" {
		if n, err := strconv.ParseUint(raw, 10, 64); err == nil {
			targetTenantID = n
		}
	}
	scopeAll := c.Query("scope") == "all"
	rows, err := h.svc.ListForScope(c.Request.Context(), targetTenantID, scopeAll, limit)
	if err != nil {
		writeDocumentWorkflowError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows})
}

// Get godoc
// @Summary 取文档详情（含版本历史）
// @Tags 企业平台-文档工作流
// @Router /tenants/{id}/document-workflows/{wf_id} [get]
func (h *DocumentWorkflowHandler) Get(c *gin.Context) {
	detail, err := h.svc.Get(c.Request.Context(), c.Param("wf_id"))
	if err != nil {
		writeDocumentWorkflowError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": detail})
}

// SaveDraft godoc
// @Summary 保存一版手写草稿（新版本）
// @Tags 企业平台-文档工作流
// @Router /tenants/{id}/document-workflows/{wf_id}/draft [put]
func (h *DocumentWorkflowHandler) SaveDraft(c *gin.Context) {
	var in types.DocumentWorkflowDraftInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	detail, err := h.svc.SaveDraft(c.Request.Context(), c.Param("wf_id"), in)
	if err != nil {
		writeDocumentWorkflowError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": detail})
}

// Generate godoc
// @Summary 用模型生成一版草稿（新版本）
// @Tags 企业平台-文档工作流
// @Router /tenants/{id}/document-workflows/{wf_id}/generate [post]
func (h *DocumentWorkflowHandler) Generate(c *gin.Context) {
	var in types.DocumentWorkflowDraftInput
	// 允许空 body：全部沿用创建时的要求与模型。
	_ = c.ShouldBindJSON(&in)
	detail, err := h.svc.Generate(c.Request.Context(), c.Param("wf_id"), in)
	if err != nil {
		writeDocumentWorkflowError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": detail})
}

// Submit godoc
// @Summary 提交最新草稿进入审核
// @Tags 企业平台-文档工作流
// @Router /tenants/{id}/document-workflows/{wf_id}/submit [post]
func (h *DocumentWorkflowHandler) Submit(c *gin.Context) {
	detail, err := h.svc.Submit(c.Request.Context(), c.Param("wf_id"))
	if err != nil {
		writeDocumentWorkflowError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": detail})
}

type documentReviewRequest struct {
	Comment string `json:"comment"`
}

// Approve godoc
// @Summary 通过最新版本的审核
// @Tags 企业平台-文档工作流
// @Router /tenants/{id}/document-workflows/{wf_id}/approve [post]
func (h *DocumentWorkflowHandler) Approve(c *gin.Context) {
	var body documentReviewRequest
	_ = c.ShouldBindJSON(&body)
	detail, err := h.svc.Review(c.Request.Context(), c.Param("wf_id"), true, body.Comment)
	if err != nil {
		writeDocumentWorkflowError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": detail})
}

// Reject godoc
// @Summary 驳回最新版本
// @Tags 企业平台-文档工作流
// @Router /tenants/{id}/document-workflows/{wf_id}/reject [post]
func (h *DocumentWorkflowHandler) Reject(c *gin.Context) {
	var body documentReviewRequest
	_ = c.ShouldBindJSON(&body)
	detail, err := h.svc.Review(c.Request.Context(), c.Param("wf_id"), false, body.Comment)
	if err != nil {
		writeDocumentWorkflowError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": detail})
}

// Publish godoc
// @Summary 下发（要求最新版本已审批）
// @Tags 企业平台-文档工作流
// @Router /tenants/{id}/document-workflows/{wf_id}/publish [post]
func (h *DocumentWorkflowHandler) Publish(c *gin.Context) {
	detail, err := h.svc.Publish(c.Request.Context(), c.Param("wf_id"))
	if err != nil {
		writeDocumentWorkflowError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": detail})
}

// Export godoc
// @Summary 取已审批正文（未审返回 409）
// @Tags 企业平台-文档工作流
// @Router /tenants/{id}/document-workflows/{wf_id}/export [get]
func (h *DocumentWorkflowHandler) Export(c *gin.Context) {
	version, err := h.svc.Export(c.Request.Context(), c.Param("wf_id"))
	if err != nil {
		writeDocumentWorkflowError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": version})
}

// writeDocumentWorkflowError maps service errors to status codes.
func writeDocumentWorkflowError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrDocNotFound):
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": "document not found"})
	case errors.Is(err, service.ErrDocForbidden):
		c.JSON(http.StatusForbidden, gin.H{"success": false, "error": err.Error()})
	case errors.Is(err, service.ErrDocNotApproved):
		c.JSON(http.StatusConflict, gin.H{"success": false, "error": err.Error()})
	case errors.Is(err, service.ErrDocInvalid):
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": "internal error"})
	}
}
