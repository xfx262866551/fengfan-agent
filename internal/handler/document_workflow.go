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
// @Param id path string true "部门租户ID" extensions(x-agent=dept_tenant_id)
// @Param request body types.DocumentWorkflowDraftInput true "标题与要求"
// @Success 201 {object} handler.DataResponse{data=types.DocumentWorkflowDetail}
// @Security Bearer
// @x-agent {"id":"document_workflow.create","risk":"write","label_param":"title"}
// @x-agent-hint "Creates a document (gongwen, weekly, report, contract or general) the user will draft, review and publish. title and doc_type are required; requirements is the writing brief."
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
// @Param id path string true "审批部门视角的租户ID" extensions(x-agent=dept_tenant_id)
// @Param limit query int false "条数上限" extensions(x-agent,x-agent-maximum=100)
// @Param scope query string false "填 all 时为公司管理员的聚合视角" extensions(x-agent)
// @Success 200 {object} handler.DataResponse{data=[]types.DocumentWorkflow}
// @Security Bearer
// @x-agent {"id":"document_workflow.list","risk":"read","max_items":100}
// @x-agent-hint "Lists documents in review and published, newest first. scope=all aggregates the whole company for an admin; the department view needs the department's workspace id."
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
// @Param id path string true "部门租户ID" extensions(x-agent=dept_tenant_id)
// @Param wf_id path string true "文档ID" extensions(x-agent=document_id)
// @Success 200 {object} handler.DataResponse{data=types.DocumentWorkflowDetail}
// @Security Bearer
// @x-agent {"id":"document_workflow.get","risk":"read"}
// @x-agent-hint "One document with its version history and review state."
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
// @Param id path string true "部门租户ID" extensions(x-agent=dept_tenant_id)
// @Param wf_id path string true "文档ID" extensions(x-agent=document_id)
// @Param request body types.DocumentWorkflowDraftInput true "草稿正文与说明"
// @Success 200 {object} handler.DataResponse{data=types.DocumentWorkflowDetail}
// @Security Bearer
// @x-agent {"id":"document_workflow.save_draft","risk":"write","target":"document_workflow.get","label":"title"}
// @x-agent-hint "Writes a new version of the document body by hand. Previously approved or published versions are never modified; each save appends."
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
// @Param id path string true "部门租户ID" extensions(x-agent=dept_tenant_id)
// @Param wf_id path string true "文档ID" extensions(x-agent=document_id)
// @Param request body types.DocumentWorkflowDraftInput false "可省略，全部沿用创建时的要求"
// @Success 200 {object} handler.DataResponse{data=types.DocumentWorkflowDetail}
// @Security Bearer
// @x-agent {"id":"document_workflow.generate","risk":"write","target":"document_workflow.get","label":"title"}
// @x-agent-hint "Generates a new draft version with the model from the brief stored at creation. Every call appends a version and costs tokens; do not retry in a loop."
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
// @Param id path string true "部门租户ID" extensions(x-agent=dept_tenant_id)
// @Param wf_id path string true "文档ID" extensions(x-agent=document_id)
// @Success 200 {object} handler.DataResponse{data=types.DocumentWorkflowDetail}
// @Security Bearer
// @x-agent {"id":"document_workflow.submit","risk":"write","target":"document_workflow.get","label":"title"}
// @x-agent-hint "Sends the latest draft into review. Only a draft can be submitted; an approved or published version cannot be resubmitted."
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
	// 任务192/A103：审批意见让对话可以带上一句人话。
	Comment string `json:"comment" extensions:"x-agent"`
}

// Approve godoc
// @Summary 通过最新版本的审核
// @Tags 企业平台-文档工作流
// @Param id path string true "部门租户ID" extensions(x-agent=dept_tenant_id)
// @Param wf_id path string true "文档ID" extensions(x-agent=document_id)
// @Param request body documentReviewRequest false "审批意见"
// @Success 200 {object} handler.DataResponse{data=types.DocumentWorkflowDetail}
// @Security Bearer
// @x-agent {"id":"document_workflow.approve","role":"admin","risk":"write","target":"document_workflow.get","label":"title"}
// @x-agent-hint "Approves the latest version. Separation of duties: the author cannot approve their own document (403), and the caller must be an admin of the document's department."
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
// @Param id path string true "部门租户ID" extensions(x-agent=dept_tenant_id)
// @Param wf_id path string true "文档ID" extensions(x-agent=document_id)
// @Param request body documentReviewRequest false "驳回原因"
// @Success 200 {object} handler.DataResponse{data=types.DocumentWorkflowDetail}
// @Security Bearer
// @x-agent {"id":"document_workflow.reject","role":"admin","risk":"write","target":"document_workflow.get","label":"title"}
// @x-agent-hint "Rejects the latest version with an optional reason. The author cannot reject their own document."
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
// @Param id path string true "部门租户ID" extensions(x-agent=dept_tenant_id)
// @Param wf_id path string true "文档ID" extensions(x-agent=document_id)
// @Success 200 {object} handler.DataResponse{data=types.DocumentWorkflowDetail}
// @Security Bearer
// @x-agent {"id":"document_workflow.publish","risk":"write","target":"document_workflow.get","label":"title"}
// @x-agent-hint "Publishes an approved document. Fails with 409 when the latest version was never approved — approve it first instead of publishing again."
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
// @Param id path string true "部门租户ID" extensions(x-agent=dept_tenant_id)
// @Param wf_id path string true "文档ID" extensions(x-agent=document_id)
// @Success 200 {object} handler.DataResponse{data=types.DocumentWorkflowVersion}
// @Security Bearer
// @x-agent {"id":"document_workflow.export","risk":"read"}
// @x-agent-hint "Returns the approved document text. A document that was never approved answers 409."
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
