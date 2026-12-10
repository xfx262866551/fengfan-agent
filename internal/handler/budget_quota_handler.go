package handler

import (
	"errors"
	"net/http"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/i18n"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// BudgetQuotaHandler 暴露 FinOps 月度预算配额与「我的本月配额」接口（任务155/A81）。
type BudgetQuotaHandler struct {
	svc *service.BudgetQuotaService
}

// NewBudgetQuotaHandler constructs the FinOps budget handler.
func NewBudgetQuotaHandler(svc *service.BudgetQuotaService) *BudgetQuotaHandler {
	return &BudgetQuotaHandler{svc: svc}
}

func writeBudgetQuotaError(c *gin.Context, appErr *apperrors.AppError) {
	c.JSON(appErr.HTTPCode, gin.H{
		"success": false,
		"error": gin.H{
			"code":    appErr.Code,
			"message": i18n.Localize(c.Request.Context(), appErr.Message),
			"details": appErr.Details,
		},
	})
}

func mapBudgetQuotaError(c *gin.Context, err error) bool {
	if err == nil {
		return false
	}
	var appErr *apperrors.AppError
	if errors.As(err, &appErr) {
		writeBudgetQuotaError(c, appErr)
		return true
	}
	writeBudgetQuotaError(c, apperrors.NewInternalServerError("服务内部错误"))
	return true
}

// List godoc
// @Summary      列出预算配额
// @Description  返回管理员可见的公司/部门/个人三层配额、本月用量与操作权限。
// @Tags         预算配额
// @Produce      json
// @Param        id path string true "空间ID" extensions(x-agent=workspace_id)
// @Success      200 {object} handler.DataResponse{data=handler.BudgetQuotaListEnvelope}
// @Security     Bearer
// @x-agent      {"id":"budget.quota_list","role":"admin","risk":"read","max_items":100}
// @x-agent-hint "Monthly token budgets per company, department and person, with this month's usage. Company admins see the whole tree."
// @Router       /tenants/{id}/budget-quotas [get]
func (h *BudgetQuotaHandler) List(c *gin.Context) {
	caller := types.CallerFromContext(c.Request.Context())
	res, err := h.svc.List(c.Request.Context(), caller)
	if mapBudgetQuotaError(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

// GetMyStatus godoc
// @Summary      我的本月配额
// @Description  返回调用者本人本月的用量与是否触及预警线。不含模型名、额度上限或预算金额。
// @Tags         预算配额
// @Produce      json
// @Param        id path string true "空间ID" extensions(x-agent=workspace_id)
// @Success      200 {object} handler.DataResponse{data=service.MyBudgetStatusResult}
// @Security     Bearer
// @x-agent      {"id":"budget.my_status","risk":"read"}
// @x-agent-hint "The caller's own monthly usage and whether they crossed a warning line. Deliberately hides the model, the quota ceiling and the money budget."
// @Router       /tenants/{id}/budget-quotas/my [get]
func (h *BudgetQuotaHandler) GetMyStatus(c *gin.Context) {
	caller := types.CallerFromContext(c.Request.Context())
	res, err := h.svc.GetMyStatus(c.Request.Context(), caller)
	if mapBudgetQuotaError(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

// ListDowngradePools godoc
// @Summary      可用降级备池
// @Description  列出超限后可降级到的模型池选项。
// @Tags         预算配额
// @Produce      json
// @Param        id path string true "空间ID" extensions(x-agent=workspace_id)
// @Success      200 {object} handler.DataResponse{data=[]service.BudgetDowngradePoolOption}
// @Security     Bearer
// @x-agent      {"id":"budget.downgrade_pools","risk":"read","max_items":50}
// @x-agent-hint "Model pools a budget can fall back to when it is exceeded."
// @Router       /tenants/{id}/budget-quotas/downgrade-pools [get]
func (h *BudgetQuotaHandler) ListDowngradePools(c *gin.Context) {
	caller := types.CallerFromContext(c.Request.Context())
	rows, err := h.svc.ListDowngradePools(c.Request.Context(), caller)
	if mapBudgetQuotaError(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows})
}

// Create godoc
// @Summary      新建预算配额
// @Tags         预算配额
// @Accept       json
// @Produce      json
// @Param        id path string true "空间ID" extensions(x-agent=workspace_id)
// @Param        request body service.BudgetQuotaCreateInput true "配额"
// @Success      201 {object} handler.DataResponse{data=handler.BudgetQuotaRowEnvelope}
// @Security     Bearer
// @x-agent      {"id":"budget.quota_create","role":"admin","risk":"write","label_param":"scope_type","always_confirm":true}
// @x-agent-hint "Creates a monthly token budget. Budget changes gate who can use the assistant, so this always asks first."
// @Router       /tenants/{id}/budget-quotas [post]
func (h *BudgetQuotaHandler) Create(c *gin.Context) {
	var in service.BudgetQuotaCreateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeBudgetQuotaError(c, apperrors.NewBadRequestError("请求参数格式错误"))
		return
	}
	caller := types.CallerFromContext(c.Request.Context())
	row, err := h.svc.Create(c.Request.Context(), caller, in)
	if mapBudgetQuotaError(c, err) {
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": row})
}

// Update godoc
// @Summary      更新预算配额
// @Tags         预算配额
// @Accept       json
// @Produce      json
// @Param        id path string true "空间ID" extensions(x-agent=workspace_id)
// @Param        quota_id path string true "配额ID" extensions(x-agent=quota_id)
// @Param        request body service.BudgetQuotaUpdateInput true "要改的字段"
// @Success      200 {object} handler.DataResponse{data=handler.BudgetQuotaRowEnvelope}
// @Security     Bearer
// @x-agent      {"id":"budget.quota_update","role":"admin","risk":"destructive","label_param":"quota_id"}
// @x-agent-hint "Changes a monthly token budget. Downgrading an existing quota cuts off people mid-month, so it is destructive and always asks first."
// @Router       /tenants/{id}/budget-quotas/{quota_id} [put]
func (h *BudgetQuotaHandler) Update(c *gin.Context) {
	id := c.Param("quota_id")
	if id == "" {
		writeBudgetQuotaError(c, apperrors.NewBadRequestError("缺少配额 ID"))
		return
	}
	var in service.BudgetQuotaUpdateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeBudgetQuotaError(c, apperrors.NewBadRequestError("请求参数格式错误"))
		return
	}
	caller := types.CallerFromContext(c.Request.Context())
	row, err := h.svc.Update(c.Request.Context(), caller, id, in)
	if mapBudgetQuotaError(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": row})
}

// Delete godoc
// @Summary      删除预算配额
// @Tags         预算配额
// @Produce      json
// @Param        id path string true "空间ID" extensions(x-agent=workspace_id)
// @Param        quota_id path string true "配额ID" extensions(x-agent=quota_id)
// @Success      200 {object} handler.SuccessResponse
// @Security     Bearer
// @x-agent      {"id":"budget.quota_delete","role":"admin","risk":"destructive","label_param":"quota_id"}
// @x-agent-hint "Soft-deletes a monthly token budget, restoring the inherited limit. Always asks first."
// @Router       /tenants/{id}/budget-quotas/{quota_id} [delete]
func (h *BudgetQuotaHandler) Delete(c *gin.Context) {
	id := c.Param("quota_id")
	if id == "" {
		writeBudgetQuotaError(c, apperrors.NewBadRequestError("缺少配额 ID"))
		return
	}
	caller := types.CallerFromContext(c.Request.Context())
	if err := h.svc.Delete(c.Request.Context(), caller, id); mapBudgetQuotaError(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}
