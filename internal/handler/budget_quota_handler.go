package handler

import (
	"errors"
	"net/http"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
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
			"message": appErr.Message,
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

// List GET /tenants/:id/budget-quotas 返回管理员可见三层配额、本月用量及操作权限。
func (h *BudgetQuotaHandler) List(c *gin.Context) {
	caller := types.CallerFromContext(c.Request.Context())
	res, err := h.svc.List(c.Request.Context(), caller)
	if mapBudgetQuotaError(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

// GetMyStatus GET /tenants/:id/budget-quotas/my 返回当前员工「我的本月配额」只读状态。
func (h *BudgetQuotaHandler) GetMyStatus(c *gin.Context) {
	caller := types.CallerFromContext(c.Request.Context())
	res, err := h.svc.GetMyStatus(c.Request.Context(), caller)
	if mapBudgetQuotaError(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

// ListDowngradePools GET /tenants/:id/budget-quotas/downgrade-pools 返回可用的降级备池。
func (h *BudgetQuotaHandler) ListDowngradePools(c *gin.Context) {
	caller := types.CallerFromContext(c.Request.Context())
	rows, err := h.svc.ListDowngradePools(c.Request.Context(), caller)
	if mapBudgetQuotaError(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows})
}

// Create POST /tenants/:id/budget-quotas 新建预算配额。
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

// Update PUT /tenants/:id/budget-quotas/:quota_id 更新预算配额（参数名用 quota_id 防撞父组 :id）。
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

// Delete DELETE /tenants/:id/budget-quotas/:quota_id 软删预算配额。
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
