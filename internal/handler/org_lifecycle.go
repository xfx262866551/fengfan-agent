package handler

import (
	"net/http"
	"strings"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

// OrgLifecycleHandler 公司管理员专属人员离职冻结与跨部门调岗 HTTP 层（任务157/A83）。
type OrgLifecycleHandler struct {
	lifecycleService interfaces.OrgLifecycleService
}

// NewOrgLifecycleHandler 构造 OrgLifecycleHandler。
func NewOrgLifecycleHandler(lifecycleService interfaces.OrgLifecycleService) *OrgLifecycleHandler {
	return &OrgLifecycleHandler{lifecycleService: lifecycleService}
}

// OffboardMember 离职冻结与一键交接（仅公司管理员，非公司管理员返回 403）。
// @Router /company/members/{user_id}/offboard [post]
func (h *OrgLifecycleHandler) OffboardMember(c *gin.Context) {
	ctx := c.Request.Context()
	targetUserID := strings.TrimSpace(c.Param("user_id"))
	if targetUserID == "" {
		c.Error(apperrors.NewValidationError("用户 ID 不能为空"))
		return
	}
	var req types.OffboardMemberRequest
	if !bindJSON(c, &req) {
		return
	}
	res, err := h.lifecycleService.OffboardMember(ctx, types.CallerFromContext(ctx), targetUserID, &req)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{"target_user_id": targetUserID})
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

// TransferDepartment 跨部门调岗（仅公司管理员，非公司管理员返回 403）。
// @Router /company/members/{user_id}/transfer-department [post]
func (h *OrgLifecycleHandler) TransferDepartment(c *gin.Context) {
	ctx := c.Request.Context()
	targetUserID := strings.TrimSpace(c.Param("user_id"))
	if targetUserID == "" {
		c.Error(apperrors.NewValidationError("用户 ID 不能为空"))
		return
	}
	var req types.TransferDepartmentRequest
	if !bindJSON(c, &req) {
		return
	}
	res, err := h.lifecycleService.TransferDepartment(ctx, types.CallerFromContext(ctx), targetUserID, &req)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{"target_user_id": targetUserID})
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}
